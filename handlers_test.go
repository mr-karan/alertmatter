package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	type capture struct {
		contentType string
		msg         MattermostMessage
	}
	captured := make(chan capture, 1)
	mattermost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c capture
		c.contentType = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&c.msg); err != nil {
			t.Errorf("decode webhook body: %v", err)
		}
		captured <- c
		_, _ = io.WriteString(w, "ok")
	}))
	defer mattermost.Close()

	fixture, err := os.ReadFile("samples/disk_full_firing.json")
	if err != nil {
		t.Fatal(err)
	}
	h := newHandler(mattermost.URL+"/hooks/s3cr3t", mattermost.Client())

	serve := func(method, target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, target, strings.NewReader(body)))
		return rec
	}

	t.Run("POST forwards the card to the requested channel", func(t *testing.T) {
		rec := serve(http.MethodPost, "/alert?channel=infra-alerts", string(fixture))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
		}
		got := <-captured
		if got.contentType != "application/json" {
			t.Errorf("content type = %q", got.contentType)
		}
		if got.msg.Channel != "infra-alerts" || len(got.msg.Attachments) != 1 {
			t.Errorf("forwarded %+v", got.msg)
		}
	})

	for _, tc := range []struct {
		name, method, target, body string
		want                       int
	}{
		{"missing channel", http.MethodPost, "/alert", string(fixture), http.StatusBadRequest},
		{"malformed JSON", http.MethodPost, "/alert?channel=x", "{", http.StatusBadRequest},
		{"GET on /alert", http.MethodGet, "/alert?channel=x", "", http.StatusMethodNotAllowed},
		{"healthz", http.MethodGet, "/healthz", "", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rec := serve(tc.method, tc.target, tc.body); rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
	if len(captured) != 0 {
		t.Error("a rejected request reached Mattermost")
	}
}

func TestHandlerMattermostFailure(t *testing.T) {
	rejecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"id":"web.incoming_webhook.disabled.app_error"}`, http.StatusUnauthorized)
	}))
	defer rejecting.Close()

	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()

	for _, tc := range []struct {
		name, url, wantBody string
	}{
		{"non-2xx returns a fixed error", rejecting.URL + "/hooks/s3cr3t", "forward to mattermost failed"},
		{"transport error returns a fixed error", down.URL + "/hooks/s3cr3t", "forward to mattermost failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			newHandler(tc.url, http.DefaultClient).ServeHTTP(rec,
				httptest.NewRequest(http.MethodPost, "/alert?channel=x", strings.NewReader(`{"alerts":[]}`)))
			if rec.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500", rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, tc.wantBody) {
				t.Errorf("body %q lacks %q", body, tc.wantBody)
			}
			if strings.Contains(body, "s3cr3t") {
				t.Errorf("body leaks the webhook token: %q", body)
			}
		})
	}
}
