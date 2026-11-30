package room

import (
	"context"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/protocol"
	"github.com/nerdneilsfield/boardgame-hub/internal/store"
)

// ClientConn carries a server-authenticated connection and its outgoing queue.
type ClientConn struct {
	user          store.User
	role          string
	send          chan any
	seatID        engine.SeatID
	spectatorView string
	closeCode     websocket.StatusCode
	closeReason   string
}

func (c *ClientConn) close(code websocket.StatusCode, reason string) {
	c.closeCode, c.closeReason = code, reason
	close(c.send)
}

func (c *ClientConn) write(ctx context.Context, ws *websocket.Conn) {
	defer func() { _ = ws.CloseNow() }()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case frame, ok := <-c.send:
			if !ok {
				// Closing the queue publishes the actor's chosen close status.
				_ = ws.Close(c.closeCode, c.closeReason)
				return
			}
			writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			err := wsjson.Write(writeCtx, ws, frame)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

// ServeWS authenticates the first frame and binds the connection to a room.
func (m *Manager) ServeWS(w http.ResponseWriter, req *http.Request) {
	ws, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(16 << 10)
	ctx, cancel := context.WithCancel(m.ctx)
	defer cancel()

	joinCtx, stopJoin := context.WithTimeout(ctx, 5*time.Second)
	defer stopJoin()
	var first protocol.WSEnvelope
	if err = wsjson.Read(joinCtx, ws, &first); err != nil {
		_ = ws.CloseNow()
		return
	}
	if first.Type != "room.join" || first.RoomID == "" || (first.Role != player && first.Role != spectator) {
		rejectJoin(joinCtx, ws, first.RoomID, "invalid_join", "first message must be room.join with a valid role")
		return
	}
	user, err := m.store.AuthToken(joinCtx, first.Token)
	if err != nil {
		rejectJoin(joinCtx, ws, first.RoomID, "unauthorized", "invalid player token")
		return
	}
	r := m.lookup(first.RoomID)
	if r == nil {
		rejectJoin(joinCtx, ws, first.RoomID, "room_not_found", "room not found")
		return
	}
	c := &ClientConn{user: user, role: first.Role, send: make(chan any, 32)}
	if !r.submit(joinCtx, roomCommand{kind: "join", conn: c}) {
		rejectJoin(joinCtx, ws, first.RoomID, "room_not_found", "room unavailable")
		return
	}
	stopJoin()
	go c.write(ctx, ws)
	defer func() {
		cancel()
		r.submit(m.ctx, roomCommand{kind: "leave", conn: c})
	}()

	for {
		var frame protocol.WSEnvelope
		if err = wsjson.Read(ctx, ws, &frame); err != nil {
			return
		}
		if !r.submit(ctx, roomCommand{kind: "frame", conn: c, frame: frame}) {
			return
		}
	}
}

func rejectJoin(ctx context.Context, ws *websocket.Conn, roomID, code, message string) {
	_ = wsjson.Write(ctx, ws, protocol.ActionResponse{
		Type: "error", RoomID: roomID, Code: code, Message: message,
	})
	_ = ws.Close(websocket.StatusPolicyViolation, message)
}
