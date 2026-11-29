package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/nerdneilsfield/boardgame-hub/internal/protocol"
	"github.com/nerdneilsfield/boardgame-hub/internal/store"
)

type serveOptions struct {
	addr          string
	dbPath        string
	stockfishPath string
	pikafishPath  string
	pikafishNNUE  string
}

func newServeCmd() *cobra.Command {
	opts := serveOptions{
		addr:   ":8080",
		dbPath: "./boardgame-hub.db",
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
	return cmd
}

func runServe(ctx context.Context, logger *zap.Logger, opts serveOptions) error {
	st, err := store.Open(ctx, opts.dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	mux := newHTTPMux(st, logger)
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

func newHTTPMux(st *store.Store, logger *zap.Logger) *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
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
