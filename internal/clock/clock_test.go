package clock

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

var (
	east   = engine.SeatID("east")
	south  = engine.SeatID("south")
	north  = engine.SeatID("north")
	west   = engine.SeatID("west")
	baseT0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
)

func at(ms int64) time.Time { return baseT0.Add(time.Duration(ms) * time.Millisecond) }

func timedConfig(initial, increment int64) Config {
	return Config{Enabled: true, InitialMs: initial, IncrementMs: increment}
}

// TestNewUntitledClockNeverDeducts covers both untimed configurations:
// Enabled false and InitialMs <= 0.
func TestNewUntitledClockNeverDeducts(t *testing.T) {
	for _, cfg := range []Config{
		{Enabled: false, InitialMs: 60_000, IncrementMs: 1_000},
		{Enabled: true, InitialMs: 0, IncrementMs: 1_000},
		{Enabled: true, InitialMs: -5, IncrementMs: 1_000},
	} {
		c := New(cfg, []engine.SeatID{east, south}, []engine.SeatID{east})
		if seat, ok := c.Tick(at(10_000)); ok {
			t.Fatalf("cfg %+v: untimed clock reported timeout for %q", cfg, seat)
		}
		if _, ok := c.OnMove(at(20_000), east, []engine.SeatID{south}); ok {
			t.Fatalf("cfg %+v: untimed OnMove reported timeout", cfg)
		}
		// No increment is granted on an untimed clock either.
		wantRemaining := cfg.InitialMs
		if cfg.Enabled && cfg.InitialMs > 0 {
			wantRemaining += cfg.IncrementMs
		}
		if got := c.Snapshot(at(20_000)).RemainingMs[east]; got != wantRemaining {
			t.Fatalf("cfg %+v: mover remaining = %d, want %d (increment only on a timed clock)", cfg, got, wantRemaining)
		}
		if snap := c.Snapshot(at(30_000)); snap.Enabled {
			t.Fatalf("cfg %+v: Snapshot.Enabled = true, want false", cfg)
		}
	}
}

func TestTickDeductsMonotonicallyAndClampsAtZero(t *testing.T) {
	c := New(timedConfig(5_000, 0), []engine.SeatID{east, south}, []engine.SeatID{east})
	c.lastTick = baseT0

	if seat, ok := c.Tick(at(1_500)); ok || seat != "" {
		t.Fatalf("Tick at 1.5s: got timeout %q %v, want none", seat, ok)
	}
	if got := c.remain[east]; got != 3_500 {
		t.Fatalf("east remaining after 1.5s = %d, want 3500", got)
	}
	if got := c.remain[south]; got != 5_000 {
		t.Fatalf("inactive south remaining = %d, want 5000 untouched", got)
	}

	// A non-monotonic or equal now charges nothing and does not go negative.
	if seat, ok := c.Tick(at(1_500)); ok || seat != "" {
		t.Fatalf("repeated Tick at same instant: got timeout %q %v, want none", seat, ok)
	}
	if seat, ok := c.Tick(at(500)); ok || seat != "" {
		t.Fatalf("Tick going backwards: got timeout %q %v, want none", seat, ok)
	}
	if got := c.remain[east]; got != 3_500 {
		t.Fatalf("east remaining after backwards Tick = %d, want 3500", got)
	}

	// Exceeding the budget clamps at zero and reports the seat exactly once.
	seat, ok := c.Tick(at(10_000))
	if !ok || seat != east {
		t.Fatalf("Tick past budget: got %q %v, want east true", seat, ok)
	}
	if got := c.remain[east]; got != 0 {
		t.Fatalf("east remaining past budget = %d, want 0 (clamped, not negative)", got)
	}
	if seat2, ok2 := c.Tick(at(20_000)); !ok2 || seat2 != east {
		t.Fatalf("Tick after timeout: got %q %v, want east true again", seat2, ok2)
	}
}

func TestTickDeductsAllActivePlayersInParallel(t *testing.T) {
	c := New(timedConfig(10_000, 0), []engine.SeatID{east, south, north, west}, []engine.SeatID{south, west})
	c.lastTick = baseT0

	if seat, ok := c.Tick(at(2_500)); ok || seat != "" {
		t.Fatalf("Tick: unexpected timeout %q %v", seat, ok)
	}
	for seat, want := range map[engine.SeatID]int64{south: 7_500, west: 7_500, east: 10_000, north: 10_000} {
		if got := c.remain[seat]; got != want {
			t.Fatalf("%s remaining = %d, want %d", seat, got, want)
		}
	}
}

func TestTickReturnsFirstTimedOutInActiveOrder(t *testing.T) {
	// west has less time but is listed second; the first *active* seat in
	// ActivePlayers order wins even though both run out in the same tick.
	c := New(timedConfig(10_000, 0), []engine.SeatID{east, south, west}, []engine.SeatID{south, west})
	c.remain[south] = 3_000
	c.remain[west] = 1_000
	c.lastTick = baseT0

	seat, ok := c.Tick(at(5_000))
	if !ok || seat != south {
		t.Fatalf("Tick: got %q %v, want south true (first in active order)", seat, ok)
	}
	if c.remain[west] != 0 {
		t.Fatalf("west remaining = %d, want 0 (also charged in the same tick)", c.remain[west])
	}
}

func TestOnMoveGrantsIncrementAndSwitchesActive(t *testing.T) {
	c := New(timedConfig(10_000, 2_000), []engine.SeatID{east, south}, []engine.SeatID{east})
	c.lastTick = baseT0

	seat, ok := c.OnMove(at(3_000), east, []engine.SeatID{south})
	if ok || seat != "" {
		t.Fatalf("OnMove: got timeout %q %v, want none", seat, ok)
	}
	if got := c.remain[east]; got != 10_000-3_000+2_000 {
		t.Fatalf("east remaining = %d, want %d (10s - 3s + 2s increment)", got, 10_000-3_000+2_000)
	}
	if got := c.remain[south]; got != 10_000 {
		t.Fatalf("south remaining = %d, want 10000 (not charged, no increment)", got)
	}
	if len(c.active) != 1 || c.active[0] != south {
		t.Fatalf("active after OnMove = %v, want [south]", c.active)
	}

	// Only the new active seat is charged on the following Tick.
	if _, ok := c.Tick(at(4_000)); ok {
		t.Fatal("Tick after OnMove: unexpected timeout")
	}
	if c.remain[south] != 9_000 || c.remain[east] != 9_000 {
		t.Fatalf("after tick: east=%d south=%d, want east=9000 south=9000", c.remain[east], c.remain[south])
	}
}

func TestOnMoveTimeoutSkipsIncrement(t *testing.T) {
	// east has 1s left; the move arrives 500ms late. east must be reported
	// and must NOT receive the 5s increment.
	c := New(timedConfig(1_000, 5_000), []engine.SeatID{east, south}, []engine.SeatID{east})
	c.lastTick = baseT0

	seat, ok := c.OnMove(at(1_500), east, []engine.SeatID{south})
	if !ok || seat != east {
		t.Fatalf("OnMove: got %q %v, want east true", seat, ok)
	}
	if got := c.remain[east]; got != 0 {
		t.Fatalf("timed-out mover remaining = %d, want 0 (no increment after timeout)", got)
	}
	if len(c.active) != 1 || c.active[0] != east {
		t.Fatalf("active after timed-out OnMove = %v, want unchanged [east]", c.active)
	}
}

func TestPauseFreezesAndResumeRestarts(t *testing.T) {
	c := New(timedConfig(10_000, 0), []engine.SeatID{east, south}, []engine.SeatID{east})
	c.lastTick = baseT0

	if seat, ok := c.Pause(at(2_000)); ok || seat != "" {
		t.Fatalf("Pause: unexpected timeout %q %v", seat, ok)
	}
	if !c.paused {
		t.Fatal("Pause did not set paused")
	}
	if got := c.remain[east]; got != 8_000 {
		t.Fatalf("east after Pause = %d, want 8000 (elapsed before pause charged)", got)
	}

	// While paused neither Tick, OnMove, nor Snapshot charge time.
	if seat, ok := c.Tick(at(50_000)); ok || seat != "" {
		t.Fatalf("paused Tick: got timeout %q %v, want none", seat, ok)
	}
	if seat, ok := c.OnMove(at(60_000), east, []engine.SeatID{south}); ok || seat != "" {
		t.Fatalf("paused OnMove: got timeout %q %v, want none", seat, ok)
	}
	if got := c.Snapshot(at(70_000)).RemainingMs[south]; got != 10_000 {
		t.Fatalf("paused Snapshot south = %d, want 10000", got)
	}
	if !c.Snapshot(at(70_000)).Paused {
		t.Fatal("Snapshot.Paused = false while paused")
	}

	// Resume: the pause interval is not charged, but the clock runs again.
	c.Resume(at(80_000))
	if c.paused {
		t.Fatal("Resume did not clear paused")
	}
	if got := c.Snapshot(at(80_000)).RemainingMs[south]; got != 10_000 {
		t.Fatalf("south right after Resume = %d, want 10000", got)
	}
	if got := c.Snapshot(at(85_000)).RemainingMs[south]; got != 5_000 {
		t.Fatalf("south 5s after Resume (live view) = %d, want 5000", got)
	}
	// The live Snapshot must not have consumed the interval: Tick still sees it.
	if seat, ok := c.Tick(at(85_000)); ok || seat != "" {
		t.Fatalf("Tick after Resume: got timeout %q %v, want none", seat, ok)
	}
	if got := c.remain[south]; got != 5_000 {
		t.Fatalf("south after Resume+5s = %d, want 5000 (only post-resume time charged)", got)
	}
}

func TestPauseReportsSeatThatTimesOutAtPause(t *testing.T) {
	c := New(timedConfig(1_000, 0), []engine.SeatID{east, south}, []engine.SeatID{east})
	c.lastTick = baseT0

	seat, ok := c.Pause(at(2_000))
	if !ok || seat != east {
		t.Fatalf("Pause: got %q %v, want east true", seat, ok)
	}
	if !c.paused {
		t.Fatal("clock should still be paused after a timeout at pause")
	}
}

func TestSnapshotIsSideEffectFree(t *testing.T) {
	c := New(timedConfig(10_000, 0), []engine.SeatID{east, south}, []engine.SeatID{east})
	c.lastTick = baseT0

	s1 := c.Snapshot(at(4_000))
	if s1.RemainingMs[east] != 6_000 || s1.RemainingMs[south] != 10_000 {
		t.Fatalf("Snapshot at 4s: east=%d south=%d, want 6000/10000", s1.RemainingMs[east], s1.RemainingMs[south])
	}
	if !s1.Enabled || s1.Paused || s1.ServerNowMs != at(4_000).UnixMilli() {
		t.Fatalf("Snapshot flags wrong: %+v", s1)
	}
	if len(s1.ActivePlayers) != 1 || s1.ActivePlayers[0] != east {
		t.Fatalf("Snapshot.ActivePlayers = %v, want [east]", s1.ActivePlayers)
	}

	// Neither lastTick nor remaining moved.
	if !c.lastTick.Equal(baseT0) {
		t.Fatalf("Snapshot moved lastTick to %v, want %v", c.lastTick, baseT0)
	}
	if c.remain[east] != 10_000 {
		t.Fatalf("Snapshot mutated remaining: east=%d, want 10000", c.remain[east])
	}
	// A second Snapshot further ahead still sees the full interval.
	s2 := c.Snapshot(at(7_000))
	if s2.RemainingMs[east] != 3_000 {
		t.Fatalf("second Snapshot east = %d, want 3000", s2.RemainingMs[east])
	}
	// Returned maps are copies: mutating them must not leak into the clock.
	s2.RemainingMs[east] = 42
	s2.ActivePlayers[0] = north
	if c.remain[east] != 10_000 || c.active[0] != east {
		t.Fatal("Snapshot leaked internal state to caller")
	}
}

func TestSnapshotClampsAndJSONShape(t *testing.T) {
	c := New(timedConfig(1_000, 0), []engine.SeatID{east, south}, []engine.SeatID{east})
	c.lastTick = baseT0
	s := c.Snapshot(at(9_999))
	if s.RemainingMs[east] != 0 {
		t.Fatalf("Snapshot past budget east = %d, want 0", s.RemainingMs[east])
	}

	data, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `{"enabled":true,"paused":false,"activePlayers":["east"],"remainingMs":{"east":0,"south":1000},"serverNowMs":` +
		jsonInt(at(9_999).UnixMilli()) + `}`
	if string(data) != want {
		t.Fatalf("Snapshot JSON\n got %s\nwant %s", data, want)
	}
}

func TestMarshalRestoreDoesNotChargeDowntime(t *testing.T) {
	c := New(timedConfig(10_000, 3_000), []engine.SeatID{east, south}, []engine.SeatID{east})
	c.lastTick = baseT0
	if _, ok := c.OnMove(at(2_500), east, []engine.SeatID{south}); ok {
		t.Fatal("OnMove: unexpected timeout")
	}
	// south thinks until 7s, then we persist at 7s.
	if _, ok := c.Tick(at(7_000)); ok {
		t.Fatal("Tick: unexpected timeout")
	}
	wantEast, wantSouth := int64(10_500), int64(5_500)

	data, err := c.MarshalJSON()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var raw map[string]json.RawMessage
	if uerr := json.Unmarshal(data, &raw); uerr != nil {
		t.Fatalf("unmarshal: %v", uerr)
	}
	for _, key := range []string{"config", "paused", "activePlayers", "remainingMs"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("persisted state lacks key %q: %s", key, data)
		}
	}
	if _, ok := raw["lastTick"]; ok {
		t.Fatalf("persisted state must not contain lastTick: %s", data)
	}
	if string(raw["activePlayers"]) != `["south"]` {
		t.Fatalf("activePlayers = %s, want [\"south\"]", raw["activePlayers"])
	}

	// Server is down for an hour; restore must not bill that hour.
	restored, err := Restore(data, at(3_600_000))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.remain[east] != wantEast || restored.remain[south] != wantSouth {
		t.Fatalf("restored remaining east=%d south=%d, want %d/%d", restored.remain[east], restored.remain[south], wantEast, wantSouth)
	}
	if len(restored.active) != 1 || restored.active[0] != south {
		t.Fatalf("restored active = %v, want [south]", restored.active)
	}
	if restored.cfg != c.cfg {
		t.Fatalf("restored cfg = %+v, want %+v", restored.cfg, c.cfg)
	}
	// After restore, only post-restore time is charged to the active seat.
	if seat, ok := restored.Tick(at(3_601_000)); ok || seat != "" {
		t.Fatalf("Tick after restore: got %q %v, want none", seat, ok)
	}
	if restored.remain[south] != wantSouth-1_000 {
		t.Fatalf("south after restore+1s = %d, want %d", restored.remain[south], wantSouth-1_000)
	}
	if restored.remain[east] != wantEast {
		t.Fatalf("inactive east changed after restore: %d, want %d", restored.remain[east], wantEast)
	}
}

func TestRestorePausedKeepsPauseAndRoundTrips(t *testing.T) {
	c := New(timedConfig(10_000, 0), []engine.SeatID{east, south}, []engine.SeatID{east})
	c.lastTick = baseT0
	if _, ok := c.Pause(at(1_000)); ok {
		t.Fatal("Pause: unexpected timeout")
	}
	data, err := c.MarshalJSON()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	restored, err := Restore(data, at(10_000))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !restored.paused {
		t.Fatal("restored clock should still be paused")
	}
	if seat, ok := restored.Tick(at(20_000)); ok || seat != "" {
		t.Fatalf("restored paused Tick: got %q %v, want none", seat, ok)
	}
	if restored.remain[east] != 9_000 {
		t.Fatalf("paused east remaining = %d, want 9000", restored.remain[east])
	}
	again, err := restored.MarshalJSON()
	if err != nil {
		t.Fatalf("second marshal: %v", err)
	}
	if string(again) != string(data) {
		t.Fatalf("round trip changed state:\n first %s\nsecond %s", data, again)
	}
}

func TestRestoreRejectsGarbage(t *testing.T) {
	if _, err := Restore(json.RawMessage(`{not json`), baseT0); err == nil {
		t.Fatal("Restore accepted invalid JSON")
	}
}

func TestNewNormalizesActive(t *testing.T) {
	c := New(timedConfig(10_000, 0), []engine.SeatID{east, south}, []engine.SeatID{north, south, south})
	if len(c.active) != 1 || c.active[0] != south {
		t.Fatalf("active = %v, want [south] (unknown north dropped, duplicate south deduped)", c.active)
	}
	empty := New(timedConfig(10_000, 0), []engine.SeatID{east}, []engine.SeatID{north})
	if len(empty.active) != 0 {
		t.Fatalf("active = %v, want empty when no seat is known", empty.active)
	}
	if _, ok := empty.remain[north]; ok {
		t.Fatal("unknown seat must not get a remaining-time entry")
	}
}

func jsonInt(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
