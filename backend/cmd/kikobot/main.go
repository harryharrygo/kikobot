package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/unrealm-ai/kikobot/backend/internal/acp"
	"github.com/unrealm-ai/kikobot/backend/internal/channels"
	"github.com/unrealm-ai/kikobot/backend/internal/config"
	"github.com/unrealm-ai/kikobot/backend/internal/connectors"
	"github.com/unrealm-ai/kikobot/backend/internal/runtime"
	"github.com/unrealm-ai/kikobot/backend/internal/server"
	"github.com/unrealm-ai/kikobot/backend/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("kikobot config error: %v", err)
	}

	st, err := store.Open(cfg.DBPath(), cfg.DataDir)
	if err != nil {
		log.Fatalf("kikobot store error: %v", err)
	}
	defer func() { _ = st.Close() }()

	connSvc := connectors.NewService(st, cfg.ListenAddr)
	acpMgr := acp.NewManager(st, cfg.DataDir, cfg.NodeBin, cfg.ListenAddr, cfg.IdleTimeout)
	defer acpMgr.Shutdown()

	rt := runtime.NewManager(cfg, st, connSvc, acpMgr)
	defer rt.Shutdown()

	chMgr := channels.NewManager(st)
	chMgr.SetHooks(
		rt.ExecuteChannelTurn,
		func(channelID string) {
			rt.Bus().PublishGlobal(runtime.Event{
				Type:    "channels.changed",
				Payload: map[string]any{"channel_id": channelID},
			})
		},
	)
	defer chMgr.Shutdown()
	chMgr.StartAll()

	srv := server.New(cfg, st, rt, connSvc, acpMgr, chMgr)
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("KikoBot listening on http://%s (data: %s)", cfg.ListenAddr, cfg.DataDir)
		if !cfg.NodeOK {
			log.Printf("[WARN] %s", cfg.NodeNote)
		}
		if !cfg.PiOK {
			log.Printf("[WARN] %s", cfg.PiNote)
		}
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	log.Printf("received %s, shutting down KikoBot gracefully...", sig)

	chMgr.Shutdown()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
