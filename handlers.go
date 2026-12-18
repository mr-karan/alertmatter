package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

func newHandler(webhookURL string, client *http.Client) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("POST /alert", func(w http.ResponseWriter, r *http.Request) {
		channel := r.URL.Query().Get("channel")
		if channel == "" {
			http.Error(w, "channel query parameter is required", http.StatusBadRequest)
			return
		}

		var payload AlertmanagerPayload
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&payload); err != nil {
			slog.Warn("bad alertmanager payload", "channel", channel, "err", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		log := slog.With(
			"channel", channel,
			"receiver", payload.Receiver,
			"status", payload.Status,
			"alerts", len(payload.Alerts),
			"truncated_alerts", payload.TruncatedAlerts,
			"group_key", payload.GroupKey,
		)
		start := time.Now()
		if err := postMessage(r.Context(), client, webhookURL, buildMessage(payload, channel, start.UTC())); err != nil {
			log.Error("forward to mattermost failed", "err", err, "duration", time.Since(start))
			// Fixed text: upstream errors can echo the webhook path, which carries the hook token.
			http.Error(w, "forward to mattermost failed", http.StatusInternalServerError)
			return
		}
		log.Info("forwarded to mattermost", "duration", time.Since(start))
	})
	return mux
}

// postMessage never returns the webhook URL in its error: the URL carries the hook token.
func postMessage(ctx context.Context, client *http.Client, webhookURL string, msg MattermostMessage) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	slog.Debug("mattermost payload", "channel", msg.Channel, "body", string(body))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return errors.New("build mattermost request")
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return fmt.Errorf("post to mattermost: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// The response body is never surfaced: Mattermost can echo the request path, which carries the hook token.
		return fmt.Errorf("mattermost returned status %d", resp.StatusCode)
	}
	return nil
}
