package bot

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"time"
)

// Scheduler limits concurrent decisions. Configure it before serving requests.
type Scheduler struct {
	sem       chan struct{}
	Pacing    time.Duration
	MaxPacing time.Duration
	Timeout   time.Duration
}

// NewScheduler permits four concurrent decisions. A nonpositive timeout uses five seconds.
func NewScheduler(pacing, timeout time.Duration) *Scheduler {
	return &Scheduler{sem: make(chan struct{}, 4), Pacing: pacing, Timeout: timeout}
}

// Decide budgets pacing, admission, and computation together. A nil fallback uses FallbackBot.
func (s *Scheduler) Decide(ctx context.Context, b Bot, req DecideRequest, fallback func(context.Context, DecideRequest) (json.RawMessage, error)) (json.RawMessage, error) {
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	budget, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if action, ok := s.decide(budget, b, req); ok && budget.Err() == nil {
		return action, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if fallback == nil {
		fallback = FallbackBot{}.Decide
	}
	action, err := fallback(ctx, req)
	if cancelErr := ctx.Err(); cancelErr != nil {
		return nil, cancelErr
	}
	return action, err
}

func (s *Scheduler) decide(ctx context.Context, b Bot, req DecideRequest) (json.RawMessage, bool) {
	if delay := s.pacingDelay(req.TimeLeftMs); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, false
		case <-timer.C:
		}
	}

	select {
	case <-ctx.Done():
		return nil, false
	case s.sem <- struct{}{}:
	}
	type result struct {
		action json.RawMessage
		err    error
	}
	results := make(chan result, 1)
	go func() {
		// A timed-out bot still owns its slot until it returns.
		defer func() { <-s.sem }()
		if err := ctx.Err(); err != nil {
			results <- result{err: err}
			return
		}
		action, err := b.Decide(ctx, req)
		results <- result{action: action, err: err}
	}()
	select {
	case <-ctx.Done():
		return nil, false
	case r := <-results:
		return r.action, r.err == nil
	}
}

func (s *Scheduler) pacingDelay(timeLeftMs int64) time.Duration {
	delay := max(s.Pacing, 0)
	if s.MaxPacing > delay {
		delay += time.Duration(rand.Uint64N(uint64(s.MaxPacing-delay) + 1))
	}
	if limitMs := timeLeftMs / 4; timeLeftMs > 0 && limitMs <= delay.Milliseconds() {
		delay = min(delay, time.Duration(limitMs)*time.Millisecond)
	}
	return delay
}
