package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"
)

var buildString = "unknown"

func main() {
	addr := flag.String("addr", ":8080", "Address to run the HTTP server on")
	webhookURL := flag.String("webhook-url", "", "Mattermost incoming webhook URL")
	verbose := flag.Bool("verbose", false, "Log each Mattermost payload at debug level")
	flag.Parse()

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	if u, err := url.Parse(*webhookURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		slog.Error("-webhook-url must be an http(s) URL")
		os.Exit(2)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           newHandler(*webhookURL, &http.Client{Timeout: 10 * time.Second}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info("starting server", "addr", *addr, "version", buildString)

	select {
	case err := <-errc:
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("shutdown", "err", err)
		os.Exit(1)
	}
}
