package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dvbepg"
)

func TestRunMergesDuplicateEvents(t *testing.T) {
	service := dvbepg.Service{OriginalNetworkID: 1, TransportStreamID: 2, ServiceID: 3}
	start := time.Date(2026, time.November, 28, 23, 30, 0, 0, time.UTC)
	event := dvbepg.Event{
		Service:  service,
		EventID:  7,
		Version:  4,
		Start:    start,
		Duration: 90 * time.Minute,
		Title:    "Late Movie",
	}
	payload, err := json.Marshal([]dvbepg.Event{event, event})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "events.json")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	var output bytes.Buffer
	if err := run(path, false, false, nil, &output); err != nil {
		t.Fatal(err)
	}
	var got []dvbepg.Event
	if err := json.Unmarshal(output.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d events, want 1", len(got))
	}
	if got[0].Duration != 90*time.Minute {
		t.Fatalf("duration = %v, want 90m", got[0].Duration)
	}
}
