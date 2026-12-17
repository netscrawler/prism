package main

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestProfileDefaults(t *testing.T) {
	_, cfg, err := parseArgs([]string{
		"run",
		"-base-url",
		"http://127.0.0.1:8080",
		"-stub-url",
		"http://127.0.0.1:8081/rows",
		"-login",
		"admin",
		"-password-file",
		"password-file",
	})
	if err != nil {
		t.Fatal(err)
	}

	if cfg.reports != 100 || cfg.accounts != 1000 || cfg.runs != 10000 ||
		cfg.audit != 100000 ||
		cfg.clients != 20 ||
		cfg.warmup != time.Minute ||
		cfg.duration != 10*time.Minute ||
		generationJobs != 2 {
		t.Fatalf("unexpected profile: %+v", cfg)
	}

	large := reportDSL(0, cfg.stubURL, false)
	if len(large) != 100<<10 || !json.Valid(large) {
		t.Fatalf(
			"upper limit fixture should contain exactly 100 KiB of valid JSON, got %d bytes",
			len(large),
		)
	}
}

func TestLoopbackURLs(t *testing.T) {
	for _, address := range []string{"http://example.test", "http://localhost", "http://169.254.169.254", "http://user@127.0.0.1", "https://127.0.0.1", "http://127.0.0.1?target=external"} {
		if _, err := loopbackURL(address); err == nil {
			t.Errorf("unexpectedly allowed %s", address)
		}
	}

	if _, err := loopbackURL("http://[::1]:8080/rows"); err != nil {
		t.Fatal(err)
	}
}

func TestHistogramP95AndServerErrorThreshold(t *testing.T) {
	var h histogram

	for delay := 1; delay <= 20; delay++ {
		h.add(time.Duration(delay) * time.Millisecond)
	}

	if got := h.p95(); got != 19*time.Millisecond {
		t.Fatalf("p95 = %s, want 19ms", got)
	}

	m := measurements{
		ops: map[string]*histogram{
			"read":       &h,
			"save":       &h,
			"generation": &h,
			"download":   &h,
			"login":      &h,
		},
		statuses: map[int]uint64{
			http.StatusOK:                  1000,
			http.StatusInternalServerError: 1,
		},
	}
	if err := m.checkSLA(); err != nil {
		t.Fatal(err)
	}

	m.statuses[http.StatusOK] = 999
	if err := m.checkSLA(); err == nil {
		t.Fatal("1/1000 server errors must fail the strict SLA")
	}
}
