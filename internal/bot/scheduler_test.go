package bot

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type testBot func(context.Context, DecideRequest) (json.RawMessage, error)

func (testBot) Name() string { return "test" }

func (b testBot) Decide(ctx context.Context, req DecideRequest) (json.RawMessage, error) {
	return b(ctx, req)
}

func TestSchedulerCancellationSkipsFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan struct{})
	player := testBot(func(ctx context.Context, _ DecideRequest) (json.RawMessage, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	fallbackCalled := make(chan struct{}, 1)
	fallback := func(context.Context, DecideRequest) (json.RawMessage, error) {
		fallbackCalled <- struct{}{}
		return nil, nil
	}
	s := NewScheduler(0, time.Second)
	errc := make(chan error, 1)
	go func() {
		_, err := s.Decide(ctx, player, DecideRequest{}, fallback)
		errc <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("bot did not start")
	}
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) || len(fallbackCalled) != 0 {
		t.Fatalf("cancellation error %v, fallback calls %d", err, len(fallbackCalled))
	}
}

func TestSchedulerSharesBudgetWithQueuePacingAndCompute(t *testing.T) {
	req := DecideRequest{GameID: "chess", LegalActions: json.RawMessage(`["e2e4"]`)}
	s := NewScheduler(time.Second, 20*time.Millisecond)
	player := testBot(func(context.Context, DecideRequest) (json.RawMessage, error) {
		panic("expired pacing must not start the bot")
	})
	move, err := s.Decide(t.Context(), player, req, nil)
	if err != nil || string(move) != `{"uci":"e2e4"}` {
		t.Fatalf("pacing timeout returned %s (%v)", move, err)
	}

	s = NewScheduler(0, 80*time.Millisecond)
	release := make(chan struct{})
	defer close(release)
	started := make(chan struct{}, 9)
	player = testBot(func(context.Context, DecideRequest) (json.RawMessage, error) {
		started <- struct{}{}
		<-release
		return nil, nil
	})
	for i := range 5 {
		if raw, decideErr := s.Decide(t.Context(), player, req, nil); decideErr != nil || string(raw) != `{"uci":"e2e4"}` {
			t.Fatalf("request %d did not fall back: %s (%v)", i, raw, decideErr)
		}
	}
	if len(started) != 4 {
		t.Fatalf("timed-out workers still in flight: %d, want 4", len(started))
	}
}

func TestSchedulerPacingRangeAndClockCap(t *testing.T) {
	s := NewScheduler(900*time.Millisecond, time.Second)
	if got := s.pacingDelay(0); got != s.Pacing {
		t.Fatalf("pacing without max: %v", got)
	}
	s.MaxPacing = 1800 * time.Millisecond
	for range 20 {
		if got := s.pacingDelay(0); got < s.Pacing || got > s.MaxPacing {
			t.Fatalf("pacing %v outside [%v, %v]", got, s.Pacing, s.MaxPacing)
		}
	}
	if got := s.pacingDelay(3); got != 0 {
		t.Fatalf("pacing on a 3ms clock: %v", got)
	}
	if got := s.pacingDelay(100); got != 25*time.Millisecond {
		t.Fatalf("pacing on a 100ms clock: %v", got)
	}

	s.Pacing, s.MaxPacing = 5*time.Second, 10*time.Second
	player := testBot(func(context.Context, DecideRequest) (json.RawMessage, error) {
		return json.RawMessage(`{"uci":"e2e4"}`), nil
	})
	fallback := func(context.Context, DecideRequest) (json.RawMessage, error) {
		return nil, errors.New("unexpected fallback")
	}
	if move, err := s.Decide(t.Context(), player, DecideRequest{TimeLeftMs: 100}, fallback); err != nil || string(move) != `{"uci":"e2e4"}` {
		t.Fatalf("short-clock decision: %s (%v)", move, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Decide(ctx, player, DecideRequest{}, fallback); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled pacing returned %v", err)
	}
}

func TestFallbackUsesGuandanHints(t *testing.T) {
	req := DecideRequest{
		GameID: "guandan",
		View:   json.RawMessage(`{"levelRank":2,"hand":[{"id":13,"rank":2,"suit":"H"},{"id":7,"rank":9,"suit":"S"},{"id":5,"rank":7,"suit":"S"}]}`),
	}
	for _, tc := range []struct{ hints, want string }{
		{`{"phase":"playing","mustLead":true}`, `{"type":"play","cards":[5]}`},
		{`{"phase":"playing","canPass":true}`, `{"type":"pass"}`},
		{`{"phase":"tribute","eligibleCards":[7]}`, `{"type":"tribute","card":7}`},
		{`{"phase":"return_tribute","eligibleCards":[7,5]}`, `{"type":"return_tribute","card":5}`},
	} {
		req.LegalActions = json.RawMessage(tc.hints)
		move, err := (FallbackBot{}).Decide(t.Context(), req)
		if err != nil || string(move) != tc.want {
			t.Fatalf("%s: move %s (%v), want %s", tc.hints, move, err, tc.want)
		}
	}
}
