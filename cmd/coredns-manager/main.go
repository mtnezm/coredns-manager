// coredns-manager: web UI to manage CoreDNS instances (git/CI, Kubernetes ConfigMap, or local files).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/mtnezm/coredns-manager/internal/api"
	"github.com/mtnezm/coredns-manager/internal/auth"
	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/corefile"
	"github.com/mtnezm/coredns-manager/internal/instance"
	"github.com/mtnezm/coredns-manager/internal/source"
	"github.com/mtnezm/coredns-manager/internal/store"
	"github.com/mtnezm/coredns-manager/web"
)

var version = "dev"

func main() {
	cfgPath := flag.String("config", envOr("CDM_CONFIG", "/etc/coredns-manager/config.yaml"), "config file")
	showVersion := flag.Bool("version", false, "print version")
	resetAdmin := flag.String("reset-password", "", "set a new password for this local user and exit (reads it from CDM_NEW_PASSWORD)")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(*cfgPath, *resetAdmin, log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func run(cfgPath, resetUser string, log *slog.Logger) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	corefile.SetExtraDirectives(cfg.ExtraPlugins)
	auth.SetMinPasswordLength(cfg.Auth.Local.MinPasswordLength)
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "coredns-manager.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if resetUser != "" {
		return resetPassword(ctx, st, resetUser)
	}

	am, err := auth.New(ctx, cfg.Auth, cfg.PublicURL, st)
	if err != nil {
		return err
	}
	if pw, err := am.Bootstrap(ctx, os.Getenv("ADMIN_PASSWORD")); err != nil {
		return err
	} else if pw != "" {
		log.Warn("created the first account: user 'admin', change this password after signing in", "password", pw)
	}

	var srcs []source.Source
	for _, sc := range cfg.Sources {
		s, err := source.New(sc, st)
		if err != nil {
			return fmt.Errorf("source %s: %w", sc.ID, err)
		}
		srcs = append(srcs, s)
	}
	poller := instance.NewPoller(cfg.Instances, cfg.PollInterval)
	go poller.Run(ctx)
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				st.PurgeSessions(ctx)
			}
		}
	}()

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           api.New(cfg, st, am, poller, srcs, web.FS(), log).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("listening", "addr", cfg.Listen, "version", version, "sources", len(srcs), "instances", len(cfg.Instances))
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func resetPassword(ctx context.Context, st *store.Store, username string) error {
	pw := os.Getenv("CDM_NEW_PASSWORD")
	if err := auth.ValidatePassword(pw); err != nil {
		return fmt.Errorf("CDM_NEW_PASSWORD: %w", err)
	}
	u, err := st.UserByName(ctx, username)
	if err != nil {
		return fmt.Errorf("user %s: %w", username, err)
	}
	if u.Provider != "local" {
		return fmt.Errorf("user %s is an SSO account", username)
	}
	u.PwHash, _ = auth.HashPassword(pw)
	u.Disabled = false
	if err := st.UpdateUser(ctx, u); err != nil {
		return err
	}
	_ = st.DeleteUserSessions(ctx, u.ID)
	fmt.Println("password updated for", username)
	return nil
}
