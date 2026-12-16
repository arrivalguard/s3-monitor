package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arrivalguard/s3-monitor/internal/monitor"
)

type emptyLister struct{}

func (emptyLister) List(context.Context, monitor.Feed, string, func(monitor.Object) error) error {
	return nil
}

func TestCheckJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "feeds.json")
	if err := os.WriteFile(p, []byte(`{"feeds":[{"name":"daily","bucket":"test","prefix":"reports/{date}/","deadline":"00:00"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	now := func() time.Time { return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) }
	code := run(context.Background(), []string{"check", "--config", p, "--json"}, &stdout, &stderr, emptyLister{}, now)
	var results []monitor.Result
	if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
		t.Fatal(err)
	}
	if code != 1 || len(results) != 1 || results[0].Status != monitor.Missing {
		t.Fatalf("code=%d results=%+v stderr=%s", code, results, stderr.String())
	}
}
