package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// An upstream that echoes the request path must not leak the hook token
// into the response sent to Alertmanager or into the logs.
func TestUpstreamErrorNeverLeaksHookToken(t *testing.T) {
	const token = "SYNTHETICTOKEN123"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no hook at "+r.URL.Path, http.StatusNotFound)
	}))
	defer upstream.Close()

	var logs strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug - 4})))
	defer slog.SetDefault(prev)

	body, err := os.ReadFile("samples/disk_full_minimal.json")
	if err != nil {
		body, err = os.ReadFile("samples/disk_full_minimal.json")
	}
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(newHandler(upstream.URL+"/hooks/"+token, upstream.Client()))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/alert?channel=x", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", resp.StatusCode)
	}
	if strings.Contains(string(got), token) {
		t.Fatalf("response leaks token: %q", got)
	}
	if strings.Contains(logs.String(), token) {
		t.Fatalf("logs leak token: %q", logs.String())
	}
}

func TestRoundingSkipsURLs(t *testing.T) {
	in := "see https://x/?v=1.23456 value: 19.102269"
	want := "see https://x/?v=1.23456 value: 19.10"
	if got := roundNumbersInText(in); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
