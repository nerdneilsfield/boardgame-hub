// Package store provides SQLite WAL persistence for users, matches, events, and snapshots.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	_ "modernc.org/sqlite" // Pure-Go SQLite driver.
)

//go:embed schema.sql
var schemaSQL string

// Sentinel store errors.
var (
	ErrUnauthorized    = errors.New("unauthorized")
	ErrNotFound        = errors.New("not found")
	ErrMatchInProgress = errors.New("match is still in progress")
	ErrDuplicateAction = errors.New("duplicate action")
)

// User represents an authenticated guest user.
type User struct {
	ID        string `json:"userId"`
	Nickname  string `json:"nickname"`
	CreatedAt int64  `json:"createdAt"`
}

// GuestAuth is returned when a new guest account is created.
type GuestAuth struct {
	User
	Token string `json:"token"`
}

// MatchRecord stores persistent metadata for a match.
type MatchRecord struct {
	ID          string
	GameID      string
	ConfigJSON  json.RawMessage
	Seed        []byte
	PlayersJSON json.RawMessage
	ControlJSON json.RawMessage
	ClockJSON   json.RawMessage
	Version     int64
	Status      string
	ResultJSON  json.RawMessage
	CreatedAt   int64
	FinishedAt  *int64
}

// EventRecord represents one committed action and resulting persisted event.
type EventRecord struct {
	MatchID    string          `json:"matchId"`
	Version    int64           `json:"version"`
	SeatID     string          `json:"seatId"`
	ActionID   string          `json:"actionId"`
	ActionJSON json.RawMessage `json:"action"`
	EventJSON  json.RawMessage `json:"event"`
	CreatedAt  int64           `json:"createdAt"`
}

// TransitionRecord captures an atomic state transition to commit in one SQLite transaction.
type TransitionRecord struct {
	MatchID      string
	Version      int64
	Status       string
	PlayersJSON  json.RawMessage
	ControlJSON  json.RawMessage
	ClockJSON    json.RawMessage
	ResultJSON   json.RawMessage
	FinishedAt   *int64
	Event        *EventRecord
	SnapshotJSON json.RawMessage
}

// ActiveMatchData holds everything needed to restore a playing match after restart.
type ActiveMatchData struct {
	Match           MatchRecord
	SnapshotVersion int64
	SnapshotJSON    json.RawMessage
	Events          []EventRecord
}

// MatchSummary is a public summary safe to expose over HTTP (never includes Seed).
type MatchSummary struct {
	ID          string          `json:"id"`
	GameID      string          `json:"gameId"`
	ConfigJSON  json.RawMessage `json:"config"`
	PlayersJSON json.RawMessage `json:"players"`
	Version     int64           `json:"version"`
	Status      string          `json:"status"`
	ResultJSON  json.RawMessage `json:"result,omitempty"`
	CreatedAt   int64           `json:"createdAt"`
	FinishedAt  *int64          `json:"finishedAt,omitempty"`
}

// ReplayData holds a finished match's replay data without exposing raw Seed.
type ReplayData struct {
	Match               MatchSummary    `json:"match"`
	InitialSnapshotJSON json.RawMessage `json:"initialSnapshot"`
	Events              []EventRecord   `json:"events"`
}

// Store manages SQLite persistence using a single serialized connection in WAL mode.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) a SQLite database at path, configures WAL PRAGMAs, and applies schema.
func Open(ctx context.Context, path string) (*Store, error) {
	dsn := buildDSN(path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err = db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if _, err = db.ExecContext(ctx, schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &Store{db: db}, nil
}

func buildDSN(path string) string {
	params := url.Values{}
	params.Add("_pragma", "journal_mode(WAL)")
	params.Add("_pragma", "synchronous(NORMAL)")
	params.Add("_pragma", "busy_timeout(5000)")
	params.Add("_pragma", "foreign_keys(ON)")
	if strings.Contains(path, "?") {
		return path + "&" + params.Encode()
	}
	return path + "?" + params.Encode()
}

// Close closes the underlying database handle.
func (s *Store) Close() error {
	return s.db.Close()
}

// CreateGuest creates an anonymous guest user and persists only the SHA-256 hash of its token.
func (s *Store) CreateGuest(ctx context.Context, nickname string) (GuestAuth, error) {
	nick := strings.TrimSpace(nickname)
	if nick == "" {
		nick = randomPoeticNickname()
	}
	if len([]rune(nick)) > 24 {
		nick = string([]rune(nick)[:24])
	}

	idBytes := make([]byte, 8)
	if _, err := rand.Read(idBytes); err != nil {
		return GuestAuth{}, fmt.Errorf("generate user id: %w", err)
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return GuestAuth{}, fmt.Errorf("generate token: %w", err)
	}

	userID := "u_" + hex.EncodeToString(idBytes)
	token := hex.EncodeToString(tokenBytes)
	tokenHash := hashToken(token)
	now := time.Now().UnixMilli()

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO users (id, nickname, token_hash, created_at) VALUES (?, ?, ?, ?)`,
		userID, nick, tokenHash, now,
	)
	if err != nil {
		return GuestAuth{}, fmt.Errorf("insert guest: %w", err)
	}
	return GuestAuth{
		User: User{
			ID:        userID,
			Nickname:  nick,
			CreatedAt: now,
		},
		Token: token,
	}, nil
}

// AuthToken resolves a bearer token to its User or returns ErrUnauthorized.
func (s *Store) AuthToken(ctx context.Context, token string) (User, error) {
	if strings.TrimSpace(token) == "" {
		return User{}, ErrUnauthorized
	}
	var u User
	err := s.db.QueryRowContext(ctx,
		`SELECT id, nickname, created_at FROM users WHERE token_hash = ?`,
		hashToken(token),
	).Scan(&u.ID, &u.Nickname, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrUnauthorized
	}
	if err != nil {
		return User{}, fmt.Errorf("query user by token: %w", err)
	}
	return u, nil
}

// CreateMatch inserts a match record and its initial state snapshot in one atomic transaction.
func (s *Store) CreateMatch(ctx context.Context, rec MatchRecord, initialSnapshot json.RawMessage) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin create match tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var resultVal any
	if len(rec.ResultJSON) > 0 {
		resultVal = string(rec.ResultJSON)
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO matches (id, game_id, config_json, seed, players_json, control_json, clock_json, version, status, result_json, created_at, finished_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID,
		rec.GameID,
		jsonOrDefault(rec.ConfigJSON, "{}"),
		rec.Seed,
		jsonOrDefault(rec.PlayersJSON, "[]"),
		jsonOrDefault(rec.ControlJSON, "{}"),
		jsonOrDefault(rec.ClockJSON, "{}"),
		rec.Version,
		rec.Status,
		resultVal,
		rec.CreatedAt,
		rec.FinishedAt,
	)
	if err != nil {
		return fmt.Errorf("insert match: %w", err)
	}
	if len(initialSnapshot) > 0 {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO match_snapshots (match_id, version, state_json, updated_at) VALUES (?, ?, ?, ?)`,
			rec.ID, rec.Version, string(initialSnapshot), rec.CreatedAt,
		)
		if err != nil {
			return fmt.Errorf("insert initial snapshot: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit create match: %w", err)
	}
	return nil
}

// CommitTransition atomically persists an event (optional), snapshot (optional), and updated match metadata.
func (s *Store) CommitTransition(ctx context.Context, tr TransitionRecord) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transition tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UnixMilli()
	if tr.Event != nil {
		createdAt := tr.Event.CreatedAt
		if createdAt == 0 {
			createdAt = now
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO match_events (match_id, version, seat_id, action_id, action_json, event_json, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			tr.MatchID,
			tr.Event.Version,
			tr.Event.SeatID,
			tr.Event.ActionID,
			jsonOrDefault(tr.Event.ActionJSON, "{}"),
			jsonOrDefault(tr.Event.EventJSON, "{}"),
			createdAt,
		)
		if err != nil {
			if isUniqueConstraintError(err) {
				return ErrDuplicateAction
			}
			return fmt.Errorf("insert match event: %w", err)
		}
	}

	if len(tr.SnapshotJSON) > 0 {
		_, err = tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO match_snapshots (match_id, version, state_json, updated_at)
			 VALUES (?, ?, ?, ?)`,
			tr.MatchID, tr.Version, string(tr.SnapshotJSON), now,
		)
		if err != nil {
			return fmt.Errorf("upsert snapshot: %w", err)
		}
	}

	var resultVal any
	if len(tr.ResultJSON) > 0 {
		resultVal = string(tr.ResultJSON)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE matches
		 SET version = ?, status = ?, players_json = ?, control_json = ?, clock_json = ?, result_json = ?, finished_at = ?
		 WHERE id = ?`,
		tr.Version,
		tr.Status,
		jsonOrDefault(tr.PlayersJSON, "[]"),
		jsonOrDefault(tr.ControlJSON, "{}"),
		jsonOrDefault(tr.ClockJSON, "{}"),
		resultVal,
		tr.FinishedAt,
		tr.MatchID,
	)
	if err != nil {
		return fmt.Errorf("update match: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit transition: %w", err)
	}
	return nil
}

// LoadActiveMatches returns all playing matches with their latest snapshot and full event list.
func (s *Store) LoadActiveMatches(ctx context.Context) ([]ActiveMatchData, error) {
	matches, err := s.queryMatchesByStatus(ctx, "playing")
	if err != nil {
		return nil, err
	}
	out := make([]ActiveMatchData, 0, len(matches))
	for _, m := range matches {
		snapVer, snapJSON, snapErr := s.loadLatestSnapshot(ctx, m.ID)
		if snapErr != nil {
			return nil, snapErr
		}
		events, evErr := s.loadEvents(ctx, m.ID)
		if evErr != nil {
			return nil, evErr
		}
		out = append(out, ActiveMatchData{
			Match:           m,
			SnapshotVersion: snapVer,
			SnapshotJSON:    snapJSON,
			Events:          events,
		})
	}
	return out, nil
}

// ListMatches returns recent matches ordered by creation time descending without exposing Seed.
func (s *Store) ListMatches(ctx context.Context, limit int) ([]MatchSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, game_id, config_json, players_json, version, status, result_json, created_at, finished_at
		 FROM matches ORDER BY created_at DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list matches: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var list []MatchSummary
	for rows.Next() {
		var (
			ms         MatchSummary
			cfg, pl    string
			resultNull sql.NullString
			finNull    sql.NullInt64
		)
		if err = rows.Scan(&ms.ID, &ms.GameID, &cfg, &pl, &ms.Version, &ms.Status, &resultNull, &ms.CreatedAt, &finNull); err != nil {
			return nil, fmt.Errorf("scan match summary: %w", err)
		}
		ms.ConfigJSON = json.RawMessage(cfg)
		ms.PlayersJSON = json.RawMessage(pl)
		if resultNull.Valid {
			ms.ResultJSON = json.RawMessage(resultNull.String)
		}
		if finNull.Valid {
			v := finNull.Int64
			ms.FinishedAt = &v
		}
		list = append(list, ms)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate match summaries: %w", err)
	}
	return list, nil
}

// LoadReplay returns replay data for a finished/aborted match. Active matches return ErrMatchInProgress.
func (s *Store) LoadReplay(ctx context.Context, matchID string) (ReplayData, error) {
	var (
		ms         MatchSummary
		cfg, pl    string
		resultNull sql.NullString
		finNull    sql.NullInt64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, game_id, config_json, players_json, version, status, result_json, created_at, finished_at
		 FROM matches WHERE id = ?`,
		matchID,
	).Scan(&ms.ID, &ms.GameID, &cfg, &pl, &ms.Version, &ms.Status, &resultNull, &ms.CreatedAt, &finNull)
	if errors.Is(err, sql.ErrNoRows) {
		return ReplayData{}, ErrNotFound
	}
	if err != nil {
		return ReplayData{}, fmt.Errorf("query replay match: %w", err)
	}
	if ms.Status == "playing" {
		return ReplayData{}, ErrMatchInProgress
	}
	ms.ConfigJSON = json.RawMessage(cfg)
	ms.PlayersJSON = json.RawMessage(pl)
	if resultNull.Valid {
		ms.ResultJSON = json.RawMessage(resultNull.String)
	}
	if finNull.Valid {
		v := finNull.Int64
		ms.FinishedAt = &v
	}

	initSnap, err := s.loadInitialSnapshot(ctx, matchID)
	if err != nil {
		return ReplayData{}, err
	}
	events, err := s.loadEvents(ctx, matchID)
	if err != nil {
		return ReplayData{}, err
	}
	return ReplayData{
		Match:               ms,
		InitialSnapshotJSON: initSnap,
		Events:              events,
	}, nil
}

func (s *Store) queryMatchesByStatus(ctx context.Context, status string) ([]MatchRecord, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, game_id, config_json, seed, players_json, control_json, clock_json, version, status, result_json, created_at, finished_at
		 FROM matches WHERE status = ? ORDER BY created_at ASC`,
		status,
	)
	if err != nil {
		return nil, fmt.Errorf("query active matches: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var list []MatchRecord
	for rows.Next() {
		var (
			m                MatchRecord
			cfg, pl, ctrl, c string
			resultNull       sql.NullString
			finNull          sql.NullInt64
		)
		if err = rows.Scan(&m.ID, &m.GameID, &cfg, &m.Seed, &pl, &ctrl, &c, &m.Version, &m.Status, &resultNull, &m.CreatedAt, &finNull); err != nil {
			return nil, fmt.Errorf("scan match: %w", err)
		}
		m.ConfigJSON = json.RawMessage(cfg)
		m.PlayersJSON = json.RawMessage(pl)
		m.ControlJSON = json.RawMessage(ctrl)
		m.ClockJSON = json.RawMessage(c)
		if resultNull.Valid {
			m.ResultJSON = json.RawMessage(resultNull.String)
		}
		if finNull.Valid {
			v := finNull.Int64
			m.FinishedAt = &v
		}
		list = append(list, m)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate matches: %w", err)
	}
	return list, nil
}

func (s *Store) loadLatestSnapshot(ctx context.Context, matchID string) (int64, json.RawMessage, error) {
	var (
		ver  int64
		data string
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT version, state_json FROM match_snapshots WHERE match_id = ? ORDER BY version DESC LIMIT 1`,
		matchID,
	).Scan(&ver, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, fmt.Errorf("load latest snapshot: %w", err)
	}
	return ver, json.RawMessage(data), nil
}

func (s *Store) loadInitialSnapshot(ctx context.Context, matchID string) (json.RawMessage, error) {
	var data string
	err := s.db.QueryRowContext(ctx,
		`SELECT state_json FROM match_snapshots WHERE match_id = ? ORDER BY version ASC LIMIT 1`,
		matchID,
	).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load initial snapshot: %w", err)
	}
	return json.RawMessage(data), nil
}

func (s *Store) loadEvents(ctx context.Context, matchID string) ([]EventRecord, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT match_id, version, seat_id, action_id, action_json, event_json, created_at
		 FROM match_events WHERE match_id = ? ORDER BY version ASC`,
		matchID,
	)
	if err != nil {
		return nil, fmt.Errorf("load events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var events []EventRecord
	for rows.Next() {
		var (
			ev       EventRecord
			act, evJ string
		)
		if err = rows.Scan(&ev.MatchID, &ev.Version, &ev.SeatID, &ev.ActionID, &act, &evJ, &ev.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		ev.ActionJSON = json.RawMessage(act)
		ev.EventJSON = json.RawMessage(evJ)
		events = append(events, ev)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate events: %w", err)
	}
	return events, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func jsonOrDefault(raw json.RawMessage, fallback string) string {
	if len(raw) == 0 {
		return fallback
	}
	return string(raw)
}

func isUniqueConstraintError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
