package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
)

func TestStoreGuestAuthAndAtomicTransitions(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")

	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	// Verify WAL mode is active.
	var mode string
	if err = st.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("expected wal journal_mode, got %q", mode)
	}

	// Guest creation and token auth (plaintext token never stored).
	guest, err := st.CreateGuest(ctx, "Alice")
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	var storedHash string
	if err = st.db.QueryRowContext(ctx, "SELECT token_hash FROM users WHERE id = ?", guest.ID).Scan(&storedHash); err != nil {
		t.Fatalf("query token_hash: %v", err)
	}
	if storedHash == guest.Token {
		t.Fatal("token_hash must not equal plaintext token")
	}

	user, err := st.AuthToken(ctx, guest.Token)
	if err != nil {
		t.Fatalf("auth token: %v", err)
	}
	if user.ID != guest.ID || user.Nickname != "Alice" {
		t.Fatalf("unexpected user: %+v", user)
	}
	if _, err = st.AuthToken(ctx, "invalid-token"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}

	// Match creation and atomic transition.
	err = st.CreateMatch(ctx, MatchRecord{
		ID:          "R-1001",
		GameID:      "chess",
		ConfigJSON:  json.RawMessage(`{}`),
		Seed:        []byte("secret-seed-bytes"),
		PlayersJSON: json.RawMessage(`[{"seatId":"s0"}]`),
		ControlJSON: json.RawMessage(`{"hostId":"u1"}`),
		ClockJSON:   json.RawMessage(`{}`),
		Version:     1,
		Status:      "playing",
		CreatedAt:   1000,
	}, json.RawMessage(`{"moves":[]}`))
	if err != nil {
		t.Fatalf("create match: %v", err)
	}

	// Playing match must refuse replay.
	if _, err = st.LoadReplay(ctx, "R-1001"); !errors.Is(err, ErrMatchInProgress) {
		t.Fatalf("expected ErrMatchInProgress, got %v", err)
	}

	tr := TransitionRecord{
		MatchID:     "R-1001",
		Version:     2,
		Status:      "playing",
		PlayersJSON: json.RawMessage(`[{"seatId":"s0"}]`),
		ControlJSON: json.RawMessage(`{"hostId":"u1"}`),
		ClockJSON:   json.RawMessage(`{}`),
		Event: &EventRecord{
			MatchID:    "R-1001",
			Version:    2,
			SeatID:     "s0",
			ActionID:   "act-1",
			ActionJSON: json.RawMessage(`{"uci":"e2e4"}`),
			EventJSON:  json.RawMessage(`{"type":"move","uci":"e2e4"}`),
			CreatedAt:  1001,
		},
		SnapshotJSON: json.RawMessage(`{"moves":["e2e4"]}`),
	}
	if err = st.CommitTransition(ctx, tr); err != nil {
		t.Fatalf("commit transition: %v", err)
	}

	// Duplicate (match_id, seat_id, action_id) fails atomically without advancing version.
	dupTr := tr
	dupTr.Version = 3
	dupEv := *tr.Event
	dupEv.Version = 3
	dupTr.Event = &dupEv
	if err = st.CommitTransition(ctx, dupTr); !errors.Is(err, ErrDuplicateAction) {
		t.Fatalf("expected ErrDuplicateAction, got %v", err)
	}

	active, err := st.LoadActiveMatches(ctx)
	if err != nil {
		t.Fatalf("load active: %v", err)
	}
	if len(active) != 1 || active[0].Match.Version != 2 || len(active[0].Events) != 1 {
		t.Fatalf("unexpected active matches: %+v", active)
	}

	// Finish match atomically and verify replay succeeds without exposing seed.
	fin := int64(2000)
	if err = st.CommitTransition(ctx, TransitionRecord{
		MatchID:     "R-1001",
		Version:     3,
		Status:      "finished",
		PlayersJSON: json.RawMessage(`[{"seatId":"s0"}]`),
		ControlJSON: json.RawMessage(`{"hostId":"u1"}`),
		ClockJSON:   json.RawMessage(`{}`),
		ResultJSON:  json.RawMessage(`{"finished":true,"winners":["s0"],"reason":"checkmate"}`),
		FinishedAt:  &fin,
	}); err != nil {
		t.Fatalf("finish match: %v", err)
	}

	replay, err := st.LoadReplay(ctx, "R-1001")
	if err != nil {
		t.Fatalf("load replay: %v", err)
	}
	if replay.Match.Version != 3 || len(replay.Events) != 1 || string(replay.InitialSnapshotJSON) != `{"moves":[]}` {
		t.Fatalf("unexpected replay: %+v", replay)
	}
}

func TestCreateGuestPoeticNickname(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	// Empty nickname must fall back to a curated poetic nickname, not the old "Guest".
	guest, err := st.CreateGuest(ctx, "")
	if err != nil {
		t.Fatalf("create guest with empty nickname: %v", err)
	}
	if guest.Nickname == "" || guest.Nickname == "Guest" {
		t.Fatalf("expected a poetic nickname, got %q", guest.Nickname)
	}
	if !hasHanRunes(guest.Nickname) {
		t.Fatalf("expected a Chinese poetic nickname, got %q", guest.Nickname)
	}

	// Custom nicknames are preserved verbatim.
	named, err := st.CreateGuest(ctx, "Alice")
	if err != nil {
		t.Fatalf("create guest with nickname: %v", err)
	}
	if named.Nickname != "Alice" {
		t.Fatalf("expected nickname to be preserved, got %q", named.Nickname)
	}
}

// hasHanRunes reports whether s contains at least one CJK ideograph.
func hasHanRunes(s string) bool {
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}
