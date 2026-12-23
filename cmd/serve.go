package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/bot/doudizhu_ai"
	"github.com/nerdneilsfield/boardgame-hub/internal/bot/guandan_ai"
	"github.com/nerdneilsfield/boardgame-hub/internal/bot/holdem_ai"
	"github.com/nerdneilsfield/boardgame-hub/internal/bot/mahjong_ai"
	"github.com/nerdneilsfield/boardgame-hub/internal/bot/uci"
	"github.com/nerdneilsfield/boardgame-hub/internal/bot/xiangqi_ai"
	"github.com/nerdneilsfield/boardgame-hub/internal/buildinfo"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/chess"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/doudizhu"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/duel"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/gomoku"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/guandan"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/holdem"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/mahjong"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/xiangqi"
	"github.com/nerdneilsfield/boardgame-hub/internal/protocol"
	"github.com/nerdneilsfield/boardgame-hub/internal/room"
	"github.com/nerdneilsfield/boardgame-hub/internal/store"
	"github.com/nerdneilsfield/boardgame-hub/internal/web"
)

type serveOptions struct {
	addr          string
	dbPath        string
	stockfishPath string
	pikafishPath  string
	pikafishNNUE  string
	botDelay      time.Duration
}

func newServeCmd() *cobra.Command {
	opts := serveOptions{
		addr:     ":8080",
		dbPath:   "./boardgame-hub.db",
		botDelay: 900 * time.Millisecond,
	}

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the boardgame-hub HTTP and WebSocket server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runServe(cmd.Context(), loggerFrom(cmd), opts)
		},
	}

	cmd.Flags().StringVar(&opts.addr, "addr", opts.addr, "HTTP listen address")
	cmd.Flags().StringVar(&opts.dbPath, "db", opts.dbPath, "SQLite database path")
	cmd.Flags().StringVar(&opts.stockfishPath, "stockfish", "", "path to Stockfish UCI binary")
	cmd.Flags().StringVar(&opts.pikafishPath, "pikafish", "", "path to Pikafish UCI binary")
	cmd.Flags().StringVar(&opts.pikafishNNUE, "pikafish-nnue", "", "path to Pikafish NNUE evaluation file")
	cmd.Flags().DurationVar(&opts.botDelay, "bot-delay", opts.botDelay, "minimum bot thinking delay (0 disables artificial delay)")
	return cmd
}

func newGameRegistry() *engine.Registry {
	var registry engine.Registry
	registry.Register(chess.New())
	registry.Register(gomoku.New())
	registry.Register(duel.NewReversi())
	registry.Register(duel.NewJungle())
	registry.Register(guandan.New())
	registry.Register(xiangqi.New())
	registry.Register(doudizhu.New())
	registry.Register(holdem.New())
	registry.Register(mahjong.New())
	return &registry
}

func runServe(ctx context.Context, logger *zap.Logger, opts serveOptions) error {
	st, err := store.Open(ctx, opts.dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	registry := newGameRegistry()
	var bots bot.Registry
	bots.Register("gomoku", bot.Gomoku{})
	bots.Register(duel.Reversi, bot.Duel{})
	bots.Register(duel.Jungle, bot.Duel{})
	bots.Register("guandan", guandan_ai.New())
	bots.Register("doudizhu", doudizhu_ai.New())
	bots.Register("texas_holdem", holdem_ai.New())
	bots.Register("mahjong", mahjong_ai.New())
	if pool := registerUCI(logger, &bots, "chess", "stockfish", opts.stockfishPath, ""); pool != nil {
		defer func() { _ = pool.Close() }()
	}
	if pool := registerUCI(logger, &bots, "xiangqi", "pikafish", opts.pikafishPath, opts.pikafishNNUE); pool != nil {
		defer func() { _ = pool.Close() }()
	} else {
		bots.Register("xiangqi", xiangqi_ai.New())
	}
	scheduler := bot.NewScheduler(opts.botDelay, 8*time.Second)
	if opts.botDelay > 0 {
		scheduler.MaxPacing = opts.botDelay * 2
	}
	rooms := room.NewManager(ctx, st, registry, logger, scheduler, &bots)
	defer rooms.Close()
	if err = rooms.RestoreActive(ctx); err != nil {
		return err
	}

	mux := newHTTPMux(st, rooms, registry, logger)
	srv := &http.Server{
		Addr:              opts.addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting server", zap.String("addr", opts.addr), zap.String("db", opts.dbPath))
		if listenErr := srv.ListenAndServe(); listenErr != nil && !errors.Is(listenErr, http.ErrServerClosed) {
			errCh <- listenErr
			return
		}
		errCh <- nil
	}()

	select {
	case err = <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err = srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown server: %w", err)
		}
		return <-errCh
	}
}

// Engine discovery order, shared by every UCI engine: an explicit flag, the
// BOARDGAME_HUB_<NAME> environment variable, a bundled ./engines/<name>, the
// container mount /engines/<name>, and finally $PATH.
const (
	enginesDirEnvPrefix = "BOARDGAME_HUB_"
	localEnginesDir     = "./engines"
	systemEnginesDir    = "/engines"
	pikafishNNUEName    = "pikafish.nnue"
)

// engineEnvVar maps an engine name to its BOARDGAME_HUB_* variable.
func engineEnvVar(name string) string {
	return enginesDirEnvPrefix + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

// resolveEnginePath applies the discovery order for a UCI engine. A non-empty
// flag path is returned untouched so the pool can report a precise error.
func resolveEnginePath(flagPath, name string) string {
	if flagPath != "" {
		return flagPath
	}
	if env := strings.TrimSpace(os.Getenv(engineEnvVar(name))); env != "" {
		return env
	}
	for _, dir := range []string{localEnginesDir, systemEnginesDir} {
		candidate := filepath.Join(dir, name)
		if path, err := exec.LookPath(candidate); err == nil {
			return path
		}
	}
	return name
}

// resolveNNUE locates the Pikafish evaluation file when neither the flag nor
// BOARDGAME_HUB_PIKAFISH_NNUE names one: next to the pikafish binary first,
// then the bundled and container engine directories. It returns "" when no
// file exists so the engine keeps its embedded or default network.
func resolveNNUE(flagNNUE, pikafishPath string) string {
	if flagNNUE != "" {
		return flagNNUE
	}
	if env := strings.TrimSpace(os.Getenv(engineEnvVar(pikafishNNUEName))); env != "" {
		return env
	}
	candidates := []string{filepath.Join(localEnginesDir, pikafishNNUEName), filepath.Join(systemEnginesDir, pikafishNNUEName)}
	// Next to the resolved binary (e.g. /engines/pikafish -> /engines/pikafish.nnue);
	// a bare name on $PATH yields ./pikafish.nnue, which simply will not exist.
	candidates = append([]string{filepath.Join(filepath.Dir(pikafishPath), pikafishNNUEName)}, candidates...)
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func registerUCI(logger *zap.Logger, bots *bot.Registry, gameID, name, flagPath, evalFile string) *uci.Pool {
	path := resolveEnginePath(flagPath, name)
	if name == "pikafish" {
		evalFile = resolveNNUE(evalFile, path)
	}
	pool, err := uci.NewPool(uci.Config{BinaryPath: path, EvalFile: evalFile})
	if err != nil {
		message := "using fallback bot"
		if gameID == "xiangqi" {
			message = "using built-in Xiangqi Alpha-Beta AI"
		}
		logger.Info(message, zap.String("game", gameID), zap.String("engine", path), zap.Error(err))
		return nil
	}
	bots.Register(gameID, pool)
	return pool
}

func newHTTPMux(st *store.Store, rooms *room.Manager, registry *engine.Registry, logger *zap.Logger) *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, protocol.VersionResponse{
			Version: buildinfo.Version, Commit: buildinfo.Commit, BuiltAt: buildinfo.Date, GoVersion: runtime.Version(),
		})
	})

	mux.HandleFunc("POST /api/guest", func(w http.ResponseWriter, r *http.Request) {
		var req protocol.GuestRequest
		if r.Body != nil && r.ContentLength != 0 {
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
				writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{
					Code:    "invalid_json",
					Message: "invalid request body",
				})
				return
			}
		}
		guest, err := st.CreateGuest(r.Context(), req.Nickname)
		if err != nil {
			logger.Error("create guest failed", zap.Error(err))
			writeJSON(w, http.StatusInternalServerError, protocol.ErrorResponse{
				Code:    "internal_error",
				Message: "failed to create guest",
			})
			return
		}
		writeJSON(w, http.StatusCreated, protocol.GuestResponse{
			UserID:   guest.ID,
			Nickname: guest.Nickname,
			Token:    guest.Token,
		})
	})

	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		user, err := authenticateRequest(r, st)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, protocol.ErrorResponse{
				Code:    "unauthorized",
				Message: "invalid or missing bearer token",
			})
			return
		}
		writeJSON(w, http.StatusOK, protocol.UserResponse{
			UserID:   user.ID,
			Nickname: user.Nickname,
		})
	})

	mux.HandleFunc("GET /api/rooms", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, struct {
			Rooms []protocol.RoomSummary `json:"rooms"`
		}{Rooms: rooms.List(r.Context())})
	})
	mux.HandleFunc("GET /api/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		summary, ok := rooms.Get(r.Context(), r.PathValue("id"))
		if !ok {
			writeJSON(w, http.StatusNotFound, protocol.ErrorResponse{Code: "room_not_found", Message: "room not found"})
			return
		}
		writeJSON(w, http.StatusOK, summary)
	})
	mux.HandleFunc("DELETE /api/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
		user, err := authenticateRequest(r, st)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, protocol.ErrorResponse{Code: "unauthorized", Message: "invalid or missing bearer token"})
			return
		}
		err = rooms.CloseRoom(r.Context(), r.PathValue("id"), user.ID)
		switch {
		case errors.Is(err, room.ErrRoomNotFound):
			writeJSON(w, http.StatusNotFound, protocol.ErrorResponse{Code: "room_not_found", Message: "room not found"})
		case errors.Is(err, room.ErrForbidden):
			writeJSON(w, http.StatusForbidden, protocol.ErrorResponse{Code: "forbidden", Message: "only the host can close the room"})
		case err != nil:
			logger.Error("close room failed", zap.Error(err))
			writeJSON(w, http.StatusInternalServerError, protocol.ErrorResponse{Code: "internal_error", Message: "failed to close room"})
		default:
			writeJSON(w, http.StatusOK, map[string]string{"status": "closed"})
		}
	})
	mux.HandleFunc("POST /api/rooms", func(w http.ResponseWriter, r *http.Request) {
		host, err := authenticateRequest(r, st)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, protocol.ErrorResponse{Code: "unauthorized", Message: "invalid or missing bearer token"})
			return
		}
		var req protocol.CreateRoomRequest
		if err = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Code: "invalid_json", Message: "invalid request body"})
			return
		}
		summary, err := rooms.Create(host, req)
		switch {
		case errors.Is(err, room.ErrUnknownGame):
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Code: "unknown_game", Message: err.Error()})
		case errors.Is(err, room.ErrInvalidConfig):
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Code: "invalid_config", Message: err.Error()})
		case err != nil:
			logger.Error("create room failed", zap.Error(err))
			writeJSON(w, http.StatusInternalServerError, protocol.ErrorResponse{Code: "internal_error", Message: "failed to create room"})
		default:
			writeJSON(w, http.StatusCreated, summary)
		}
	})
	mux.HandleFunc("GET /ws", rooms.ServeWS)
	mux.HandleFunc("GET /api/matches", listMatches(st))
	mux.HandleFunc("GET /api/matches/{id}/replay", matchReplay(st, registry))
	// "/" has the lowest ServeMux precedence, so /healthz, /api/... and /ws win.
	mux.Handle("/", web.Handler())

	return mux
}

func authenticateRequest(r *http.Request, st *store.Store) (store.User, error) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(auth, "Bearer ") {
		return store.User{}, store.ErrUnauthorized
	}
	token := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	return st.AuthToken(r.Context(), token)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// ReplayFrame is one step of a replay: the committed version, the acting
// seat, the raw action and event, the public view after the step, and the
// result if the match ended here. Version 1 is the initial position.
type ReplayFrame struct {
	Version int64             `json:"version"`
	SeatID  engine.SeatID     `json:"seatId,omitempty"`
	Action  json.RawMessage   `json:"action,omitempty"`
	Event   json.RawMessage   `json:"event,omitempty"`
	View    json.RawMessage   `json:"view"`
	Result  engine.GameResult `json:"result"`
}

// listMatches serves GET /api/matches. MatchSummary never carries the seed.
func listMatches(st *store.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		matches, err := st.ListMatches(r.Context(), 50)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, protocol.ErrorResponse{Code: "internal_error", Message: "failed to list matches"})
			return
		}
		if matches == nil {
			matches = []store.MatchSummary{}
		}
		writeJSON(w, http.StatusOK, struct {
			Matches []store.MatchSummary `json:"matches"`
		}{Matches: matches})
	}
}

// matchReplay serves GET /api/matches/{id}/replay. A playing match is 403 so
// hidden information (hands, the seed) cannot be read mid-game; a finished
// match is replayed from its initial snapshot through every committed event.
func matchReplay(st *store.Store, registry *engine.Registry) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		replay, err := st.LoadReplay(r.Context(), id)
		switch {
		case errors.Is(err, store.ErrMatchInProgress):
			writeJSON(w, http.StatusForbidden, protocol.ErrorResponse{Code: "match_in_progress", Message: "match is still in progress"})
		case errors.Is(err, store.ErrNotFound):
			writeJSON(w, http.StatusNotFound, protocol.ErrorResponse{Code: "match_not_found", Message: "match not found"})
		case err != nil:
			writeJSON(w, http.StatusInternalServerError, protocol.ErrorResponse{Code: "internal_error", Message: "failed to load replay"})
		default:
			rules := registry.Lookup(replay.Match.GameID)
			if rules == nil {
				writeJSON(w, http.StatusNotFound, protocol.ErrorResponse{Code: "unknown_game", Message: "match game is not registered"})
				return
			}
			frames, err := replayFrames(rules, replay)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, protocol.ErrorResponse{Code: "replay_failed", Message: "could not replay match"})
				return
			}
			writeJSON(w, http.StatusOK, struct {
				Match  store.MatchSummary `json:"match"`
				Frames []ReplayFrame      `json:"frames"`
			}{Match: replay.Match, Frames: frames})
		}
	}
}

// replayFrames rebuilds a finished match step by step. The initial frame is
// version 1 with the public projection of the initial snapshot; every event
// produces version+1. Views use the public Project(state, "") so hidden
// information stays hidden throughout, and every event is passed through
// ProjectEvent(..., "") so engine-declared private payloads (Mahjong's
// swap_submit / void_submit / claim_submit) never reach a public response;
// only the final frame of a game whose public view hides hands (detected by a
// handCounts field) also carries every seat's hand so a post-mortem review can
// see all cards.
func replayFrames(rules engine.GameEngine, replay store.ReplayData) ([]ReplayFrame, error) {
	state, err := rules.UnmarshalState(replay.InitialSnapshotJSON)
	if err != nil {
		return nil, err
	}
	view, err := rules.Project(state, "")
	if err != nil {
		return nil, err
	}
	// The persisted result is authoritative: it covers both engine-decided and
	// server-decided (resign, timeout) endings without re-deriving winners.
	var persisted engine.GameResult
	if len(replay.Match.ResultJSON) > 0 {
		if unmarshalErr := json.Unmarshal(replay.Match.ResultJSON, &persisted); unmarshalErr != nil {
			return nil, fmt.Errorf("replay result: %w", unmarshalErr)
		}
	}
	persisted = publicResult(&persisted)
	frames := []ReplayFrame{{Version: 1, View: view, Result: engine.GameResult{Winners: []engine.SeatID{}}}}
	for _, ev := range replay.Events {
		// Server events end the match on the current position.
		if !strings.HasPrefix(ev.ActionID, "server:") {
			state, _, err = rules.Apply(state, engine.SeatID(ev.SeatID), ev.ActionJSON)
			if err != nil {
				return nil, fmt.Errorf("replay version %d: %w", ev.Version, err)
			}
		}
		view, err = rules.Project(state, "")
		if err != nil {
			return nil, err
		}
		view, err = withFinalHands(rules, state, view, replay.Match.GameID, ev.Version == replay.Match.Version)
		if err != nil {
			return nil, err
		}
		result := engine.GameResult{Winners: []engine.SeatID{}}
		if ev.Version == replay.Match.Version {
			result = persisted
		}
		event, private, err := publicEvent(rules, ev.EventJSON)
		if err != nil {
			return nil, fmt.Errorf("replay version %d: %w", ev.Version, err)
		}
		frames = append(frames, ReplayFrame{
			Version: ev.Version, SeatID: engine.SeatID(ev.SeatID), Action: publicAction(ev.ActionJSON, private), Event: event,
			View: view, Result: result,
		})
	}
	return frames, nil
}

// publicEvent projects a persisted event through the engine's public view. The
// second result reports that the engine marked the event private, which is what
// Mahjong does for the submissions whose payload is secret (the three tiles a
// seat swaps away, the chosen void suit, a claim intent). A projection failure
// is returned rather than swallowed: guessing would risk publishing the very
// payload the projection exists to remove.
func publicEvent(rules engine.GameEngine, raw json.RawMessage) (json.RawMessage, bool, error) {
	if len(raw) == 0 {
		return raw, false, nil
	}
	projected, err := rules.ProjectEvent(raw, "")
	if err != nil {
		return nil, false, err
	}
	if len(projected) == 0 {
		return raw, false, nil
	}
	var probe struct {
		Private bool `json:"private"`
	}
	if json.Unmarshal(projected, &probe) != nil {
		return projected, false, nil
	}
	return projected, probe.Private, nil
}

// publicAction drops everything a private event would have revealed about the
// action itself, keeping only its type so the replay still shows that the seat
// submitted something without disclosing the hidden tiles or suit.
func publicAction(raw json.RawMessage, private bool) json.RawMessage {
	if !private || len(raw) == 0 {
		return raw
	}
	var probe struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &probe) != nil || probe.Type == "" {
		return mustJSON(struct{}{})
	}
	return mustJSON(struct {
		Type string `json:"type"`
	}{Type: probe.Type})
}

// publicResult guarantees winners serialises as [] rather than null.
func publicResult(result *engine.GameResult) engine.GameResult {
	if result == nil {
		return engine.GameResult{Winners: []engine.SeatID{}}
	}
	if result.Winners == nil {
		result.Winners = []engine.SeatID{}
	}
	return *result
}

// withFinalHands merges a hands map (every seat's hand) into a view when the
// game hides hands behind handCounts and the frame is the last one of a
// finished match. The seat list is read from the view so this stays
// engine-agnostic.
func withFinalHands(rules engine.GameEngine, state engine.GameState, view json.RawMessage, gameID string, final bool) (json.RawMessage, error) {
	if !final {
		return view, nil
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(view, &probe); err != nil {
		return nil, err
	}
	if _, ok := probe["handCounts"]; !ok {
		return view, nil
	}
	var seats struct {
		Seats []engine.SeatID `json:"seats"`
	}
	if err := json.Unmarshal(view, &seats); err != nil || len(seats.Seats) == 0 {
		return nil, fmt.Errorf("replay %s: view has handCounts but no seats", gameID)
	}
	hands := make(map[engine.SeatID]json.RawMessage, len(seats.Seats))
	for _, seat := range seats.Seats {
		personal, err := rules.Project(state, seat)
		if err != nil {
			return nil, err
		}
		var pv struct {
			Hand json.RawMessage `json:"hand"`
		}
		if err := json.Unmarshal(personal, &pv); err != nil || len(pv.Hand) == 0 {
			return nil, fmt.Errorf("replay %s: seat %s view lacks hand", gameID, seat)
		}
		hands[seat] = pv.Hand
	}
	probe["hands"] = mustJSON(hands)
	return json.Marshal(probe)
}

func mustJSON(v any) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return data
}
