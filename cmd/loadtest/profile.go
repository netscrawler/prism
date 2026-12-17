package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	opRead       = "read"
	opSave       = "save"
	opLogin      = "login"
	opDownload   = "download"
	opGeneration = "generation"
	readPrefix   = opRead + " "
	writePrefix  = opSave + " "
)

type histogram struct {
	buckets map[time.Duration]uint64
	count   uint64
}

func (h *histogram) add(elapsed time.Duration) {
	if h.buckets == nil {
		h.buckets = make(map[time.Duration]uint64)
	}

	// Round up to microseconds so the strict latency threshold is conservative.
	bucket := (elapsed + time.Microsecond - 1).Truncate(time.Microsecond)
	h.buckets[bucket]++

	h.count++
}

func (h *histogram) p95() time.Duration {
	rank := h.count - h.count/20
	buckets := make([]time.Duration, 0, len(h.buckets))

	for bucket := range h.buckets {
		buckets = append(buckets, bucket)
	}

	slices.Sort(buckets)

	var cumulative uint64

	for _, bucket := range buckets {
		cumulative += h.buckets[bucket]
		if cumulative >= rank {
			return bucket
		}
	}

	return 0
}

type measurements struct {
	start, end            time.Time
	mu                    sync.Mutex
	ops                   map[string]*histogram
	statuses              map[int]uint64
	reads, writes         uint64
	conflicts, unexpected uint64
}

func (m *measurements) inWindow(started time.Time) bool {
	return m != nil && !started.Before(m.start) && started.Before(m.end)
}

func (m *measurements) record(
	started time.Time,
	call request,
	status int,
	allowedConflict bool,
) {
	if !m.inWindow(started) {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.statuses[status]++
	if allowedConflict {
		m.conflicts++
	}

	if status != call.status && !allowedConflict &&
		status < http.StatusInternalServerError {
		m.unexpected++
	}

	var aggregate string

	switch {
	case strings.HasPrefix(call.operation, readPrefix):
		m.reads++

		aggregate = opRead

	case strings.HasPrefix(call.operation, writePrefix):
		m.writes++

		aggregate = opSave
	}

	if status == call.status && call.operation != "" {
		elapsed := time.Since(started)
		m.add(call.operation, elapsed)

		if aggregate != "" {
			m.add(aggregate, elapsed)
		}
	}
}

func (m *measurements) add(operation string, elapsed time.Duration) {
	if m.ops[operation] == nil {
		m.ops[operation] = new(histogram)
	}

	m.ops[operation].add(elapsed)
}

func (m *measurements) generation(started time.Time) {
	if !m.inWindow(started) {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.add(opGeneration, time.Since(started))
}

func (m *measurements) requests() (total, serverErrors uint64) {
	for status, count := range m.statuses {
		if status != 0 {
			total += count
		}

		if status >= http.StatusInternalServerError {
			serverErrors += count
		}
	}

	return total, serverErrors
}

func (m *measurements) checkSLA() error {
	for _, name := range []string{opRead, opSave, opGeneration, opDownload, opLogin} {
		if m.ops[name] == nil || m.ops[name].count == 0 {
			return fmt.Errorf("no successful measured operation: %s", name)
		}
	}

	for _, name := range []string{opRead, opSave} {
		if p95 := m.ops[name].p95(); p95 >= 500*time.Millisecond {
			return fmt.Errorf("%s p95 is %s, want below 500ms", name, p95)
		}
	}

	total, serverErrors := m.requests()
	if total == 0 || serverErrors*1000 >= total {
		return fmt.Errorf(
			"5xx: %d/%d responses, want below 0.1%%",
			serverErrors,
			total,
		)
	}

	return nil
}

func (f fixture) generate(
	ctx context.Context,
	report resource,
	key string,
	stats *measurements,
) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute+15*time.Second)
	defer cancel()

	var accepted struct {
		ID string `json:"run_id"`
	}

	started := time.Now()

	_, err := f.api.do(ctx, f.session, request{
		method:         http.MethodPost,
		path:           reportsPath + "/" + report.ID + "/runs",
		operation:      "enqueue generation",
		status:         http.StatusAccepted,
		idempotencyKey: key,
		body: map[string]any{
			"mode":            "test",
			"report_revision": report.Revision,
		},
	}, &accepted, stats)
	if err != nil {
		return err
	}

	if !objectIDPattern.MatchString(accepted.ID) {
		return errors.New("test generation did not return a run UUID")
	}

	path := runsPath + "/" + accepted.ID
	for {
		var state struct {
			State     string `json:"state"`
			Artifacts []struct {
				ID   string `json:"id"`
				Size int64  `json:"size_bytes"`
			} `json:"artifacts"`
		}

		_, err := f.api.do(
			ctx,
			f.session,
			request{
				method:    http.MethodGet,
				path:      path,
				operation: "poll generation",
				status:    http.StatusOK,
			},
			&state,
			stats,
		)
		if err != nil {
			return err
		}

		switch state.State {
		case "queued", "running":
			if err := wait(ctx, 40*time.Millisecond); err != nil {
				return err
			}

		case "succeeded":
			if len(state.Artifacts) != 1 || state.Artifacts[0].Size <= 0 ||
				!objectIDPattern.MatchString(state.Artifacts[0].ID) {
				return fmt.Errorf(
					"test run %s succeeded without one non-empty fixture artifact",
					accepted.ID,
				)
			}

			stats.generation(started)

			if stats == nil {
				return nil
			}

			_, err := f.api.do(ctx, f.session, request{
				method:    http.MethodGet,
				path:      path + "/artifacts/" + state.Artifacts[0].ID,
				operation: opDownload,
				status:    http.StatusOK,
			}, nil, stats)

			return err

		default:
			return fmt.Errorf(
				"test run %s did not succeed (state %q)",
				accepted.ID,
				state.State,
			)
		}
	}
}

func (f fixture) crud(
	ctx context.Context,
	index int,
	reports []resource,
	group resource,
	stats *measurements,
) error {
	accountsPage := accountsPath + "?limit=50&offset=" + strconv.Itoa(index*50)
	reads := []request{
		{path: reportsPath + "?limit=50", operation: "read reports"},
		{path: accountsPage, operation: "read users"},
		{path: groupsPath, operation: "read groups"},
		{path: runsPath + "?limit=50", operation: "read journal"},
		{path: auditPath + "?limit=50", operation: "read audit"},
	}

	var owned resource

	if len(reports) > generationJobs+index {
		owned = reports[generationJobs+index]
	}

	for i := 0; time.Now().Before(stats.end); i++ {
		if (i+index)%10 == 9 {
			item, path, operation := &group, groupsPath, "save group"
			body := mutation{Name: groupName(index, !group.flipped)}

			if owned.ID != "" && (i+index)/10%2 == 0 {
				item, path, operation = &owned, reportsPath, "save report"
				body = mutation{
					DSL: reportDSL(
						generationJobs+index,
						f.cfg.stubURL,
						!owned.flipped,
					),
				}
			}

			if err := f.save(
				ctx,
				path,
				operation,
				item,
				body,
				stats,
			); err != nil {
				return err
			}

			continue
		}

		var call request

		if i%3 == 0 {
			item := reports[(i+index)%len(reports)]

			call = request{
				path:      reportsPath + "/" + item.ID,
				operation: "read report",
			}
		} else {
			call = reads[(i+index)%len(reads)]
		}

		call.method, call.status = http.MethodGet, http.StatusOK

		if _, err := f.api.do(
			ctx,
			f.session,
			call,
			nil,
			stats,
		); err != nil &&
			!isServerError(err) {
			return err
		}
	}

	return nil
}

func (f fixture) run(ctx context.Context, password string) error {
	reports, err := f.reports(ctx, false)
	if err != nil {
		return err
	}

	if accountsErr := f.accounts(ctx, false); accountsErr != nil {
		return accountsErr
	}

	groups, err := f.groups(ctx, false)
	if err != nil {
		return err
	}

	var logins histogram

	for range 3 {
		started := time.Now()

		session, loginErr := f.api.login(ctx, f.cfg.login, password)
		if loginErr != nil {
			return loginErr
		}

		logins.add(time.Since(started))

		if logoutErr := f.api.logout(ctx, session); logoutErr != nil {
			return logoutErr
		}
	}

	counts, err := f.baseline(ctx, reports)
	if err != nil {
		return err
	}

	log.Printf(
		"baseline before warm-up: reports=%d accounts=%d runs=%d fixture_runs=%d audit=%d",
		counts.Reports,
		counts.Accounts,
		counts.Runs,
		counts.FixtureRuns,
		counts.Audit,
	)

	full := f.cfg.reports == profileReports && f.cfg.accounts == profileUsers &&
		f.cfg.runs == profileRuns &&
		f.cfg.audit == profileAudit &&
		f.cfg.clients == profileClients &&
		f.cfg.warmup == profileWarmup &&
		f.cfg.duration == profileTime
	start := time.Now().Add(f.cfg.warmup)
	stats := &measurements{
		start: start, end: start.Add(f.cfg.duration),
		ops: make(map[string]*histogram), statuses: make(map[int]uint64),
	}

	stats.ops[opLogin] = &logins
	err = parallel(
		ctx,
		f.cfg.clients+generationJobs,
		func(ctx context.Context, lane int) error {
			if lane < f.cfg.clients {
				return f.crud(ctx, lane, reports, groups[lane], stats)
			}

			report := reports[lane-f.cfg.clients]
			for time.Now().Before(stats.end) {
				if genErr := f.generate(
					ctx,
					report,
					"loadtest-measured-"+rand.Text(),
					stats,
				); genErr != nil {
					return genErr
				}
			}

			return nil
		},
	)

	complete := err == nil
	if complete && full {
		err = stats.checkSLA()
	}

	return errors.Join(err, stats.print(f.cfg, counts, full, complete, err))
}

type baseline struct {
	Reports     int `json:"reports"`
	Accounts    int `json:"accounts"`
	Runs        int `json:"runs"`
	FixtureRuns int `json:"fixture_runs"`
	Audit       int `json:"audit"`
}

func (m *measurements) print(
	cfg config,
	counts baseline,
	full, complete bool,
	runErr error,
) error {
	type operation struct {
		Samples uint64  `json:"successful_samples"`
		P95MS   float64 `json:"p95_ms"`
	}

	ops := make(map[string]operation, len(m.ops))
	for name, record := range m.ops {
		ops[name] = operation{
			Samples: record.count,
			P95MS:   float64(record.p95()) / float64(time.Millisecond),
		}
	}

	total, serverErrors := m.requests()
	fraction := float64(serverErrors) / float64(max(total, 1))

	result := map[string]any{
		"full_profile":        full,
		"complete":            complete,
		"sla_passed":          full && complete && runErr == nil,
		"warmup_seconds":      cfg.warmup.Seconds(),
		"measurement_seconds": cfg.duration.Seconds(),
		"clients":             cfg.clients,

		"generation_clients":    generationJobs,
		"baseline":              counts,
		"operations":            ops,
		"responses_by_status":   m.statuses,
		"http_responses":        total,
		"server_errors":         serverErrors,
		"server_error_fraction": fraction,
		"expected_conflicts":    m.conflicts,
		"unexpected_non_5xx":    m.unexpected,
		"read_attempts":         m.reads,
		"save_attempts":         m.writes,
	}
	if runErr != nil {
		result["error"] = runErr.Error()
	}

	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")

	return encoder.Encode(result)
}
