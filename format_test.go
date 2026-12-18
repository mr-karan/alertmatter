package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden.json")

func loadSample(t *testing.T, path string) AlertmanagerPayload {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var payload AlertmanagerPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

// Each sample's Mattermost payload, as sent on the wire, is pinned byte for byte.
func TestGoldenPayloads(t *testing.T) {
	now := time.Date(2026, 12, 18, 8, 21, 0, 0, time.UTC)
	samples, err := filepath.Glob("samples/*.json")
	if err != nil || len(samples) == 0 {
		t.Fatalf("no samples: %v", err)
	}
	for _, path := range samples {
		name := strings.TrimSuffix(filepath.Base(path), ".json")
		t.Run(name, func(t *testing.T) {
			got, err := json.Marshal(buildMessage(loadSample(t, path), "infra-alerts", now))
			if err != nil {
				t.Fatal(err)
			}
			golden := filepath.Join("testdata", name+".golden.json")
			if *update {
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("payload differs from %s\ngot:  %s\nwant: %s", golden, got, want)
			}
		})
	}
}

func TestRoundNumbersInText(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"disk percent value", "Disk is almost full (< 20% left)\nCurrent Value: 19.102269717778", "Disk is almost full (< 20% left)\nCurrent Value: 19.10"},
		{"small value keeps significant figures", "Current Value: 0.00123456", "Current Value: 0.001235"},
		{"ipv4 and semver untouched", "Target 10.0.12.45:9100 (192.168.100.12) running v0.34.1", "Target 10.0.12.45:9100 (192.168.100.12) running v0.34.1"},
		{"percent suffix and adjacent values", "Ratio 0.1234 0.5678 peak 99.9876%", "Ratio 0.12 0.57 peak 99.99%"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := roundNumbersInText(tc.in); got != tc.want {
				t.Errorf("roundNumbersInText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestAlertLevel(t *testing.T) {
	tests := []struct {
		status, severity string
		want             level
	}{
		{"firing", "critical", levelCritical},
		{"firing", "WARNING", levelWarning},
		{"firing", "info", levelInfo},
		{"firing", "", levelCritical},
		{"firing", "unknown", levelCritical},
		{"resolved", "critical", levelResolved},
	}
	for _, tc := range tests {
		if got := alertLevel(tc.status, tc.severity); got != tc.want {
			t.Errorf("alertLevel(%q, %q) = %v, want %v", tc.status, tc.severity, got, tc.want)
		}
	}
}

func TestFormatTimingField(t *testing.T) {
	tests := []struct {
		name               string
		alert              Alert
		now                time.Time
		wantTitle, wantVal string
	}{
		{
			name:      "sub-second firing reads just now",
			alert:     Alert{Status: "firing", StartsAt: "2026-12-18T07:47:00Z"},
			now:       time.Date(2026, 12, 18, 7, 47, 0, 500_000_000, time.UTC),
			wantTitle: "Started", wantVal: "2026-12-18 07:47 UTC (just now)",
		},
		{
			name:      "resolved with zero endsAt falls back to Started",
			alert:     Alert{Status: "resolved", StartsAt: "2026-12-18T07:47:00Z", EndsAt: "0001-01-01T00:00:00Z"},
			now:       time.Date(2026, 12, 18, 7, 59, 0, 0, time.UTC),
			wantTitle: "Started", wantVal: "2026-12-18 07:47 UTC (12m ago)",
		},
		{
			name:      "resolved across midnight shows both dates",
			alert:     Alert{Status: "resolved", StartsAt: "2026-12-17T23:50:00.123456789Z", EndsAt: "2026-12-18T01:05:00Z"},
			wantTitle: "Duration", wantVal: "1h 14m (2026-12-17 23:50 UTC → 2026-12-18 01:05 UTC)",
		},
		{
			name:  "missing startsAt gives no field",
			alert: Alert{Status: "firing"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			title, val := formatTimingField(tc.alert, tc.now)
			if title != tc.wantTitle || val != tc.wantVal {
				t.Errorf("got (%q, %q), want (%q, %q)", title, val, tc.wantTitle, tc.wantVal)
			}
		})
	}
}
