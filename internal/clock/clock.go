// Package clock implements a monotonic per-seat chess clock for a match.
//
// A MatchClock is not safe for concurrent use: the Room Actor owns it and
// calls every method from its single goroutine. Time is injected so tests
// are deterministic, and elapsed time is only ever consumed by Tick, OnMove,
// Pause and Snapshot, which keeps the remaining-time arithmetic in one place.
package clock

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

// Config describes the time control of a match. A clock with Enabled false or
// InitialMs <= 0 is untimed and never deducts time.
type Config struct {
	Enabled     bool  `json:"enabled"`
	InitialMs   int64 `json:"initialMs"`
	IncrementMs int64 `json:"incrementMs"`
}

// Snapshot is the clock view serialised to clients. Enabled reports whether
// the clock actually charges time, so an untimed Config (Enabled false or
// InitialMs <= 0) always serialises as Enabled false. RemainingMs is computed
// against ServerNowMs so the frontend can run its own countdown between
// server updates; the clock itself never mutates on Snapshot.
type Snapshot struct {
	Enabled       bool                    `json:"enabled"`
	Paused        bool                    `json:"paused"`
	ActivePlayers []engine.SeatID         `json:"activePlayers"`
	RemainingMs   map[engine.SeatID]int64 `json:"remainingMs"`
	ServerNowMs   int64                   `json:"serverNowMs"`
}

// persistedState is the on-disk shape written by MarshalJSON and read by
// Restore. lastTick is deliberately not persisted: downtime must not be
// charged to any seat, so Restore restarts the clock from the restore time.
type persistedState struct {
	Config        Config                  `json:"config"`
	Paused        bool                    `json:"paused"`
	ActivePlayers []engine.SeatID         `json:"activePlayers"`
	RemainingMs   map[engine.SeatID]int64 `json:"remainingMs"`
}

// MatchClock tracks remaining time per seat on a monotonic timeline.
type MatchClock struct {
	cfg      Config
	seats    []engine.SeatID
	paused   bool
	active   []engine.SeatID
	remain   map[engine.SeatID]int64
	lastTick time.Time
}

// New creates a clock for seats. Players listed in active start losing time
// on the first Tick; a nil or empty active list means nobody is on the clock
// yet. Unknown seats in active are ignored.
func New(cfg Config, seats []engine.SeatID, active []engine.SeatID) *MatchClock {
	c := &MatchClock{
		cfg:    cfg,
		seats:  cloneSeats(seats),
		active: normalizeActive(active, seats),
		remain: make(map[engine.SeatID]int64, len(seats)),
	}
	for _, s := range seats {
		c.remain[s] = cfg.InitialMs
	}
	return c
}

// Restore rebuilds a clock from persisted state. The clock resumes from now,
// so time the server spent down is not charged to any seat.
func Restore(data json.RawMessage, now time.Time) (*MatchClock, error) {
	var ps persistedState
	if err := json.Unmarshal(data, &ps); err != nil {
		return nil, fmt.Errorf("decode clock state: %w", err)
	}
	c := New(ps.Config, seatKeys(ps.RemainingMs), ps.ActivePlayers)
	c.paused = ps.Paused
	c.remain = cloneRemain(ps.RemainingMs)
	c.lastTick = now
	return c, nil
}

// MarshalJSON writes the persisted state: Config, Paused, ActivePlayers and
// RemainingMs.
func (c *MatchClock) MarshalJSON() ([]byte, error) {
	return json.Marshal(persistedState{
		Config:        c.cfg,
		Paused:        c.paused,
		ActivePlayers: cloneSeats(c.active),
		RemainingMs:   cloneRemain(c.remain),
	})
}

// Tick deducts elapsed monotonic time from every active seat and advances
// lastTick to now. It returns the first active seat, in ActivePlayers order,
// that has run out of time. It is a no-op when the clock is disabled or
// paused; in those cases lastTick still moves to now so no time accumulates.
func (c *MatchClock) Tick(now time.Time) (timedOutSeat engine.SeatID, timedOut bool) {
	elapsed := c.advance(now)
	if elapsed <= 0 {
		return "", false
	}
	c.deduct(elapsed)
	return c.firstTimedOut()
}

// OnMove applies a move: it first settles the clock with Tick, and if the
// mover or any other active seat has already timed out it reports that
// without granting the increment. Otherwise the mover gains IncrementMs and
// the active set becomes nextActive. An untimed clock grants nothing.
func (c *MatchClock) OnMove(now time.Time, mover engine.SeatID, nextActive []engine.SeatID) (timedOutSeat engine.SeatID, timedOut bool) {
	if seat, ok := c.Tick(now); ok {
		return seat, true
	}
	if c.timed() {
		c.remain[mover] += c.cfg.IncrementMs
	}
	c.active = normalizeActive(nextActive, c.seats)
	return "", false
}

// Pause settles elapsed time with Tick and then freezes the clock. A seat
// that timed out exactly at the pause is reported to the caller.
func (c *MatchClock) Pause(now time.Time) (timedOutSeat engine.SeatID, timedOut bool) {
	seat, ok := c.Tick(now)
	c.paused = true
	return seat, ok
}

// Resume unfreezes the clock; the active seats start losing time again from
// now rather than from the moment of pause.
func (c *MatchClock) Resume(now time.Time) {
	c.paused = false
	c.lastTick = now
}

// Snapshot returns the view for clients at now. It never changes lastTick or
// any remaining time, so calling it repeatedly is side-effect free.
func (c *MatchClock) Snapshot(now time.Time) Snapshot {
	active := cloneSeats(c.active)
	remaining := cloneRemain(c.remain)
	if elapsed := c.elapsedSince(now); elapsed > 0 {
		ms := elapsed.Milliseconds()
		for _, s := range active {
			remaining[s] = max(remaining[s]-ms, 0)
		}
	}
	return Snapshot{
		Enabled:       c.timed(),
		Paused:        c.paused,
		ActivePlayers: active,
		RemainingMs:   remaining,
		ServerNowMs:   now.UnixMilli(),
	}
}

// advance returns the elapsed time to charge and moves lastTick to now.
func (c *MatchClock) advance(now time.Time) time.Duration {
	elapsed := c.elapsedSince(now)
	c.lastTick = now
	return elapsed
}

// timed reports whether the clock charges time at all.
func (c *MatchClock) timed() bool {
	return c.cfg.Enabled && c.cfg.InitialMs > 0
}

// elapsedSince is how much to charge for the interval ending at now: nothing
// when the clock is untimed or paused, nothing for a non-monotonic now.
func (c *MatchClock) elapsedSince(now time.Time) time.Duration {
	if !c.timed() || c.paused {
		return 0
	}
	if !now.After(c.lastTick) {
		return 0
	}
	return now.Sub(c.lastTick)
}

// deduct charges elapsed to every active seat, clamped at zero.
func (c *MatchClock) deduct(d time.Duration) {
	ms := d.Milliseconds()
	if ms == 0 {
		return
	}
	for _, s := range c.active {
		c.remain[s] = max(c.remain[s]-ms, 0)
	}
}

// firstTimedOut returns the first active seat, in ActivePlayers order, with
// no time left.
func (c *MatchClock) firstTimedOut() (engine.SeatID, bool) {
	for _, s := range c.active {
		if c.remain[s] <= 0 {
			return s, true
		}
	}
	return "", false
}

func normalizeActive(active, seats []engine.SeatID) []engine.SeatID {
	if len(active) == 0 {
		return nil
	}
	known := make(map[engine.SeatID]struct{}, len(seats))
	for _, s := range seats {
		known[s] = struct{}{}
	}
	out := make([]engine.SeatID, 0, len(active))
	for _, s := range active {
		if _, ok := known[s]; ok && !containsSeat(out, s) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func containsSeat(list []engine.SeatID, s engine.SeatID) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func seatKeys(m map[engine.SeatID]int64) []engine.SeatID {
	out := make([]engine.SeatID, 0, len(m))
	for s := range m {
		out = append(out, s)
	}
	return out
}

func cloneSeats(s []engine.SeatID) []engine.SeatID {
	if s == nil {
		return nil
	}
	return append([]engine.SeatID(nil), s...)
}

func cloneRemain(m map[engine.SeatID]int64) map[engine.SeatID]int64 {
	out := make(map[engine.SeatID]int64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
