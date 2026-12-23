// Command URL-Shortner runs the tiny-url web server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/samiaabid06/URL-Shortner/internal/config"
	"github.com/samiaabid06/URL-Shortner/internal/mail"
	"github.com/samiaabid06/URL-Shortner/internal/server"
	"github.com/samiaabid06/URL-Shortner/internal/store"
	"github.com/samiaabid06/URL-Shortner/web"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	if err := config.LoadDotEnv(".env"); err != nil {
		return err
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	openCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	st, err := store.Open(openCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	var sender mail.Sender
	switch {
	case cfg.SMTP.Configured():
		sender = mail.SMTP{Config: cfg.SMTP}
	case !cfg.Production:
		sender = mail.Console{Log: log}
		log.Warn("SMTP is not configured: sign-in codes are printed here instead of being emailed")
	default:
		log.Warn("SMTP is not configured: email sign-in is disabled")
	}

	handler, err := server.New(cfg, st, sender, web.Files, log)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Info("tiny-url is running", "url", cfg.BaseURL.String())

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
