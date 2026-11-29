// Package protocol defines HTTP and WebSocket payload contracts shared across server modules.
package protocol

import "encoding/json"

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
