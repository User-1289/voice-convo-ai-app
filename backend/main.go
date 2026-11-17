package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/websocket"

	"github.com/yourname/backend/internal/agent"
	"github.com/yourname/backend/internal/auth"
	"github.com/yourname/backend/internal/config"
	"github.com/yourname/backend/internal/memory"
	"github.com/yourname/backend/internal/session"
	"github.com/yourname/backend/internal/worker"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  16 * 1024,
	WriteBufferSize: 16 * 1024,
	// Native mobile apps don't send a browser Origin. Tighten this if a web client is added.
	CheckOrigin: func(r *http.Request) bool { return true },
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool := worker.New(4, 1000)
	deps := session.Deps{
		Cfg:   cfg,
		Agent: agent.New(cfg.OpenAIModel, cfg.OpenAIReasoningEffort),
		Pool:  pool,
	}
	if cfg.SupermemoryKey != "" {
		deps.Memory = memory.New(cfg.SupermemoryKey)
	}

	var verifier *auth.Verifier
	if cfg.FirebaseProjectID != "" {
		if verifier, err = auth.NewVerifier(ctx, cfg.FirebaseProjectID); err != nil {
			log.Fatal(err)
		}
	} else {
		log.Println("WARNING: FIREBASE_PROJECT_ID is not set; trusting ?user_id= from clients (dev only)")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	// GET /ws?token=<Firebase ID token> opens a voice conversation. The token's
	// uid is the user ID for memory and tools, so it's the same in every conversation.
	mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		userID, err := userIDFor(r, verifier)
		if err != nil {
			log.Println("ws auth:", err)
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			log.Println("upgrade:", err)
			return
		}
		session.New(conn, userID, newID(), deps).Run(ctx)
	})

	srv := &http.Server{Addr: ":" + cfg.Port, Handler: mux}
	go func() {
		log.Printf("voice server listening on :%s (model %s)", cfg.Port, cfg.OpenAIModel)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	pool.Close(10 * time.Second) // let pending memory writes finish
}

// userIDFor reads the caller's user ID from a verified Firebase ID token
// (?token= or "Authorization: Bearer"). Without a verifier it falls back to
// an unverified ?user_id= for local development.
func userIDFor(r *http.Request, v *auth.Verifier) (string, error) {
	if v == nil {
		if id := r.URL.Query().Get("user_id"); id != "" {
			return id, nil
		}
		return "", errors.New("user_id query parameter is required (or set FIREBASE_PROJECT_ID)")
	}
	token := r.URL.Query().Get("token")
	if token == "" {
		token = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	if token == "" {
		return "", errors.New("missing auth token")
	}
	uid, err := v.UserID(r.Context(), token)
	if err != nil {
		return "", errors.New("invalid or expired auth token")
	}
	return uid, nil
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
