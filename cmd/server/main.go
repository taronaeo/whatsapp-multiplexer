// Command server runs the WhatsApp multiplexer: one shared WhatsApp account,
// operated by many staff members who sign in with the organisation's OIDC provider.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/api"
	"github.com/taronaeo/whatsapp-multiplexer/internal/audit"
	"github.com/taronaeo/whatsapp-multiplexer/internal/auth"
	"github.com/taronaeo/whatsapp-multiplexer/internal/config"
	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/hooks"
	"github.com/taronaeo/whatsapp-multiplexer/internal/push"
	"github.com/taronaeo/whatsapp-multiplexer/internal/scheduler"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
	"github.com/taronaeo/whatsapp-multiplexer/internal/wa"
	"github.com/taronaeo/whatsapp-multiplexer/web"
)

func main() {
	defaultCfg := os.Getenv("WAM_CONFIG")
	if defaultCfg == "" {
		defaultCfg = "config.json"
	}
	cfgPath := flag.String("config", defaultCfg, "path to config.json")
	flag.Parse()

	if err := wamRun(*cfgPath); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func wamNewLogger(level string) *slog.Logger {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
}

func wamRun(cfgPath string) error {
	cfg, err := config.WamLoadConfig(cfgPath)
	if err != nil {
		return err
	}
	log := wamNewLogger(cfg.Server.LogLevel)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.WamOpen(ctx, cfg.Server.DBPath)
	if err != nil {
		return err
	}
	defer st.WamClose()

	auditor := audit.WamNewAuditor(st.DB, log)
	hub := api.WamNewHub(log)

	wa.WamSetDeviceInfo(cfg.WhatsApp.DeviceName, cfg.WhatsApp.Platform)
	storedKey, err := st.WamPushKey(ctx, push.WamNewKey)
	if err != nil {
		return err
	}
	pushKey, err := push.WamParseKey(storedKey)
	if err != nil {
		return err
	}
	// Push services want a contact for the sender; the site's address does.
	notifier := &push.WamNotifier{Next: hub, Store: st, Key: pushKey, Subject: cfg.Server.PublicURL, Log: log.With("component", "push"),
		Allowed: func(ctx context.Context, email string) bool {
			if auth.WamIsAllowed(cfg.Authz, email) {
				return true
			}
			ok, err := st.WamIsEmailAllowed(ctx, auth.WamNormEmail(email))
			return err == nil && ok
		},
	}
	waClient, err := wa.WamNew(ctx, st.DB, st, auditor, notifier, log)
	if err != nil {
		return err
	}
	notifier.NameChats = waClient.WamNameChats
	notifier.WamStart(ctx)

	dispatcher := hooks.WamNewDispatcher(waClient, auditor, hub, log,
		cfg.Hooks.Workers, cfg.Hooks.QueueSize, time.Duration(cfg.Hooks.TimeoutMS)*time.Millisecond)
	hookEnv := hooks.WamHookEnv{Config: cfg, Store: st, Log: log}
	saved, err := st.WamHookSwitches(ctx)
	if err != nil {
		return err
	}
	if err := dispatcher.WamLoad(ctx, hookEnv, saved); err != nil {
		return err
	}
	waClient.WamSetIncomingHandler(dispatcher.WamDispatch)
	waClient.WamSetCallHandler(dispatcher.WamDispatchCall)

	authn := auth.WamNewAuth(cfg, st, auditor, log)
	srv := api.WamNewServer(cfg, st, auditor, authn, waClient, hub, web.WamDist(), log)
	srv.WamLoadIcon(ctx)
	srv.WamSetPushKey(pushKey.Public)
	srv.WamSetHooks(dispatcher, hookEnv)
	httpSrv := &http.Server{
		Addr:              cfg.Server.Listen,
		Handler:           srv.WamHandler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	_ = auditor.WamWrite(ctx, core.WamSystemActor, "server.started", "", map[string]any{"listen": cfg.Server.Listen})
	if err := waClient.WamStart(ctx); err != nil {
		log.Error("whatsapp connect failed; will retry when an admin re-pairs or on restart", "err", err)
	}

	go wamSessionJanitor(ctx, st, log)
	go (&scheduler.WamScheduler{Store: st, Sender: waClient, Auditor: auditor, Sink: hub, Log: log.With("component", "scheduler")}).WamRun(ctx)

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Server.Listen, "public_url", cfg.Server.PublicURL)
		errCh <- httpSrv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	waClient.WamStop()
	dispatcher.WamClose()
	_ = auditor.WamWrite(shutdownCtx, core.WamSystemActor, "server.stopped", "", nil)
	return nil
}

func wamSessionJanitor(ctx context.Context, st *store.WamStore, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := st.WamPurgeExpiredSessions(ctx); err != nil {
				log.Warn("purge sessions", "err", err)
			}
		}
	}
}
