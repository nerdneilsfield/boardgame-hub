// Package protocol defines HTTP and WebSocket payload contracts shared across server modules.
package protocol

import (
	"encoding/json"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/clock"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

// GuestRequest is the payload for POST /api/guest.
type GuestRequest struct {
	Nickname string `json:"nickname"`
}

// GuestResponse is returned by POST /api/guest.
type GuestResponse struct {
	UserID   string `json:"userId"`
	Nickname string `json:"nickname"`
	Token    string `json:"token"`
}

// UserResponse is returned by GET /api/me.
type UserResponse struct {
	UserID   string `json:"userId"`
	Nickname string `json:"nickname"`
}

// VersionResponse is returned by GET /api/version. Values come from
// -ldflags at build time; goVersion is the toolchain that built the binary.
type VersionResponse struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuiltAt   string `json:"builtAt"`
	GoVersion string `json:"goVersion"`
}

// ErrorResponse is a standard JSON error body for HTTP endpoints.
type ErrorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WSEnvelope is the common envelope for WebSocket client and server frames.
type WSEnvelope struct {
	Type            string          `json:"type"`
	RoomID          string          `json:"roomId,omitempty"`
	Token           string          `json:"token,omitempty"`
	Role            string          `json:"role,omitempty"`
	ActionID        string          `json:"actionId,omitempty"`
	ExpectedVersion *int64          `json:"expectedVersion,omitempty"`
	CurrentVersion  *int64          `json:"currentVersion,omitempty"`
	Payload         json.RawMessage `json:"payload,omitempty"`
	Code            string          `json:"code,omitempty"`
	Message         string          `json:"message,omitempty"`
}

// CreateRoomRequest carries the game and its room configuration.
type CreateRoomRequest struct {
	GameID      string          `json:"gameId"`
	Config      json.RawMessage `json:"config"`
	TimeControl json.RawMessage `json:"timeControl"`
}

// RoomSummary is the public lobby listing for a room.
type RoomSummary struct {
	ID             string `json:"id"`
	GameID         string `json:"gameId"`
	Status         string `json:"status"`
	HostID         string `json:"hostId"`
	SeatCount      int    `json:"seatCount"`
	HumanCount     int    `json:"humanCount"`
	BotCount       int    `json:"botCount"`
	SpectatorCount int    `json:"spectatorCount"`
	CreatedAt      int64  `json:"createdAt"`
	StartedAt      int64  `json:"startedAt,omitempty"`
}

// Seat describes public seat assignment and presence.
type Seat struct {
	SeatID   engine.SeatID `json:"seatId"`
	Index    int           `json:"index"`
	Type     string        `json:"type"`
	UserID   string        `json:"userId"`
	Nickname string        `json:"nickname"`
	BotLevel int           `json:"botLevel"`
	Online   bool          `json:"online"`
	Ready    bool          `json:"ready"`
}

// RoomState is the room roster projected for the connected client.
type RoomState struct {
	CreatedAt      int64         `json:"createdAt"`
	StartedAt      int64         `json:"startedAt,omitempty"`
	ID             string        `json:"id"`
	MatchID        string        `json:"matchId,omitempty"`
	GameID         string        `json:"gameId"`
	Status         string        `json:"status"`
	HostID         string        `json:"hostId"`
	Paused         bool          `json:"paused"`
	MySeatID       engine.SeatID `json:"mySeatId"`
	MyRole         string        `json:"myRole"`
	Seats          []Seat        `json:"seats"`
	SpectatorCount int           `json:"spectatorCount"`
	SpectatorView  string        `json:"spectatorView,omitempty"`
	MinPlayers     int           `json:"minPlayers,omitempty"`
	MaxPlayers     int           `json:"maxPlayers,omitempty"`
}

// GameHint is a private analysis result for one committed position.
type GameHint struct {
	Version int64          `json:"version"`
	Engine  string         `json:"engine"`
	Depth   int            `json:"depth,omitempty"`
	Lines   []bot.HintLine `json:"lines"`
}

// GameState pairs a per-seat game view with the committed match version.
// Clock is always populated, even for untimed matches (enabled false).
type GameState struct {
	Version       int64             `json:"version"`
	LastActionID  string            `json:"lastActionId"`
	ActivePlayers []engine.SeatID   `json:"activePlayers"`
	View          json.RawMessage   `json:"view"`
	LegalActions  json.RawMessage   `json:"legalActions"`
	Event         json.RawMessage   `json:"event"`
	Clock         clock.Snapshot    `json:"clock"`
	Result        engine.GameResult `json:"result"`
}

// StateFrame wraps a room or game snapshot.
type StateFrame struct {
	Type    string `json:"type"`
	RoomID  string `json:"roomId"`
	Payload any    `json:"payload"`
}

// ActionResponse acknowledges an action or reports a WebSocket error.
type ActionResponse struct {
	Type           string `json:"type"`
	RoomID         string `json:"roomId"`
	ActionID       string `json:"actionId"`
	CurrentVersion int64  `json:"currentVersion"`
	Code           string `json:"code,omitempty"`
	Message        string `json:"message,omitempty"`
}
