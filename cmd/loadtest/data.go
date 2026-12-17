package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"
)

const (
	reportPrefix  = "loadtest-report-"
	accountPrefix = "loadtest-user-"
	groupPrefix   = "loadtest-group-"
	maxDSLBytes   = 100 << 10
)

type fixture struct {
	api     client
	session session
	cfg     config
}

type resource struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Login    string          `json:"login"`
	Role     string          `json:"role"`
	Source   string          `json:"source"`
	Revision int64           `json:"revision"`
	DSL      json.RawMessage `json:"dsl"`
	etag     string
	flipped  bool
}

type mutation struct {
	Name string          `json:"name,omitempty"`
	DSL  json.RawMessage `json:"dsl,omitempty"`
}

func reportName(
	index int,
) string {
	return fmt.Sprintf("%s%03d", reportPrefix, index)
}

func accountName(
	index int,
) string {
	return fmt.Sprintf("%s%04d", accountPrefix, index)
}

func groupName(index int, flipped bool) string {
	suffix := "a"
	if flipped {
		suffix = "b"
	}

	return fmt.Sprintf("%s%02d-%s", groupPrefix, index, suffix)
}

func reportDSL(index int, stub string, flipped bool) json.RawMessage {
	name := reportName(index)
	title := name

	if flipped {
		title += "-saved"
	}

	prefix := fmt.Sprintf(
		`{"schema_version":2,"name":%q,"title":%q,"evaluation":"true","nodes":[{"id":"data","component":"src.http","properties":{"card_uuid":%q,"options":{"format":"json"}}},{"id":"output","component":"snk.report","inputs":["data"],"properties":{"title":"Load test","formats":["csv"],"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"table","type":"table","w":12,"table":"data"}]}]}}}]`,
		name,
		title,
		stub,
	)
	if index%10 != 0 {
		return json.RawMessage(prefix + "}")
	}

	prefix += `,"x-ui":{"padding":"`

	const suffix = `"}}`

	return json.RawMessage(
		prefix + strings.Repeat(
			"x",
			max(0, maxDSLBytes-len(prefix)-len(suffix)),
		) + suffix,
	)
}

func sameDSL(actual, expected json.RawMessage) bool {
	if bytes.Equal(actual, expected) {
		return true
	}

	var left, right any

	return json.Unmarshal(actual, &left) == nil &&
		json.Unmarshal(expected, &right) == nil &&
		reflect.DeepEqual(left, right)
}

func (f fixture) list(
	ctx context.Context,
	path string,
) (map[string]resource, error) {
	items := make(map[string]resource)
	for offset := 0; ; {
		delimiter := "?"
		if strings.Contains(path, "?") {
			delimiter = "&"
		}

		target := path + delimiter + fmt.Sprintf("limit=200&offset=%d", offset)
		if path == groupsPath {
			target = path // Group list is unpaginated.
		}

		var page struct {
			Items []resource `json:"items"`
			Total int        `json:"total"`
		}

		_, err := f.api.do(
			ctx,
			f.session,
			request{
				method: http.MethodGet,
				path:   target,
				status: http.StatusOK,
			},
			&page,
			nil,
		)
		if err != nil {
			return nil, err
		}

		for _, item := range page.Items {
			key := item.Name
			if item.Login != "" {
				key = item.Login
			}

			items[key] = item
		}

		offset += len(page.Items)
		if offset >= page.Total {
			return items, nil
		}

		if len(page.Items) == 0 || path == groupsPath {
			return nil, fmt.Errorf(
				"%s returned an incomplete fixture list",
				path,
			)
		}
	}
}

func (f fixture) count(ctx context.Context, path string) (int, error) {
	var page struct {
		Total int `json:"total"`
	}

	_, err := f.api.do(
		ctx,
		f.session,
		request{method: http.MethodGet, path: path, status: http.StatusOK},
		&page,
		nil,
	)

	return page.Total, err
}

func (f fixture) get(
	ctx context.Context,
	base, id string,
	stats *measurements,
) (resource, error) {
	var item resource

	if !objectIDPattern.MatchString(id) {
		return item, errors.New(
			"response did not identify a fixture resource by UUID",
		)
	}

	ret, err := f.api.do(ctx, f.session, request{
		method:    http.MethodGet,
		path:      base + "/" + id,
		status:    http.StatusOK,
		operation: "refresh ETag",
	}, &item, stats)
	if err != nil {
		return item, err
	}

	if item.ID != id || ret.etag == "" {
		return item, fmt.Errorf(
			"%s/%s returned an inconsistent resource or no ETag",
			base,
			id,
		)
	}

	item.etag = ret.etag

	return item, nil
}

func (f fixture) reports(ctx context.Context, seed bool) ([]resource, error) {
	existing, err := f.list(ctx, reportsPath+"?q="+reportPrefix)
	if err != nil {
		return nil, err
	}

	reports := make([]resource, f.cfg.reports)
	for i := range reports {
		name := reportName(i)
		dsl := reportDSL(i, f.cfg.stubURL, false)
		item, found := existing[name]

		if !found {
			if !seed {
				return nil, fmt.Errorf(
					"missing fixture report %s; run seed first",
					name,
				)
			}

			_, err = f.api.do(ctx, f.session, request{
				method: http.MethodPost,
				path:   reportsPath,
				status: http.StatusCreated,
				body:   map[string]json.RawMessage{"dsl": dsl},
			}, &item, nil)
			if err != nil {
				return nil, fmt.Errorf(
					"create fixture report %s: %w",
					name,
					err,
				)
			}
		}

		item, err = f.get(ctx, reportsPath, item.ID, nil)
		if err != nil {
			return nil, err
		}

		if !sameDSL(item.DSL, dsl) {
			if i < generationJobs ||
				!sameDSL(item.DSL, reportDSL(i, f.cfg.stubURL, true)) {
				return nil, fmt.Errorf(
					"fixture report %s does not contain the expected local stub DSL",
					name,
				)
			}

			item.flipped = true
		}

		reports[i] = item
	}

	return reports, nil
}

func (f fixture) accounts(ctx context.Context, seed bool) error {
	existing, err := f.list(ctx, accountsPath+"?q="+accountPrefix)
	if err != nil {
		return err
	}

	const workers = 4

	return parallel(ctx, workers, func(ctx context.Context, lane int) error {
		for i := lane; i < f.cfg.accounts-1; i += workers {
			name := accountName(i)
			if item, found := existing[name]; found && item.Role == "viewer" &&
				item.Source == "local" {
				continue
			}

			if !seed {
				return fmt.Errorf(
					"missing fixture viewer %s; run seed first",
					name,
				)
			}

			_, err := f.api.do(ctx, f.session, request{
				method: http.MethodPost,
				path:   accountsPath,
				status: http.StatusCreated,
				body: map[string]any{
					"login":        name,
					"display_name": name,
					"role":         "viewer",
					"password":     rand.Text(),
					"permissions":  []string{},
					"groups":       []string{},
				},
			}, nil, nil)
			if err != nil {
				return fmt.Errorf("create fixture viewer %s: %w", name, err)
			}
		}

		return nil
	})
}

func (f fixture) groups(ctx context.Context, seed bool) ([]resource, error) {
	existing, err := f.list(ctx, groupsPath)
	if err != nil {
		return nil, err
	}

	groups := make([]resource, profileClients)
	for i := range groups {
		name := groupName(i, false)
		item, found := existing[name]

		if !found {
			item, found = existing[groupName(i, true)]
		}

		if !found {
			if !seed {
				return nil, fmt.Errorf(
					"missing fixture group %s; run seed first",
					name,
				)
			}

			_, err = f.api.do(ctx, f.session, request{
				method: http.MethodPost,
				path:   groupsPath,
				status: http.StatusCreated,
				body:   map[string]string{"name": name},
			}, &item, nil)
			if err != nil {
				return nil, fmt.Errorf("create fixture group %s: %w", name, err)
			}
		}

		item, err = f.get(ctx, groupsPath, item.ID, nil)
		if err != nil {
			return nil, err
		}

		item.flipped = item.Name == groupName(i, true)
		groups[i] = item
	}

	return groups, nil
}

func (f fixture) save(
	ctx context.Context,
	path, operation string,
	item *resource,
	body mutation,
	stats *measurements,
) error {
	var updated resource

	ret, err := f.api.do(ctx, f.session, request{
		method:       http.MethodPut,
		path:         path + "/" + item.ID,
		operation:    operation,
		status:       http.StatusOK,
		body:         body,
		etag:         item.etag,
		conflictCode: "version_conflict",
	}, &updated, stats)

	if err != nil && (stats == nil || !isServerError(err)) {
		return err
	}

	if ret.conflict && stats == nil {
		return fmt.Errorf(
			"%s/%s was updated by another process during seeding",
			path,
			item.ID,
		)
	}

	if ret.conflict || err != nil {
		fresh, refreshErr := f.get(ctx, path, item.ID, stats)
		if isServerError(refreshErr) {
			return nil
		}

		if refreshErr != nil {
			return refreshErr
		}

		item.etag = fresh.etag
		if body.Name != "" && body.Name == fresh.Name ||
			body.DSL != nil && sameDSL(fresh.DSL, body.DSL) {
			item.flipped = !item.flipped
		}

		return nil
	}

	if updated.ID != item.ID || ret.etag == "" {
		return fmt.Errorf(
			"%s/%s returned an inconsistent resource or no ETag",
			path,
			item.ID,
		)
	}

	item.etag, item.flipped = ret.etag, !item.flipped

	return nil
}

func (f fixture) successfulRuns(
	ctx context.Context,
	report resource,
) (int, error) {
	return f.count(
		ctx,
		runsPath+"?limit=1&type=test&state=succeeded&actor_id="+f.session.id+"&report_id="+report.ID,
	)
}

func (f fixture) seed(ctx context.Context) error {
	reports, err := f.reports(ctx, true)
	if err != nil {
		return err
	}

	log.Printf("reports: %d", len(reports))

	if accountsErr := f.accounts(ctx, true); accountsErr != nil {
		return accountsErr
	}

	log.Printf("fixture accounts ready: %d", f.cfg.accounts)

	groups, err := f.groups(ctx, true)
	if err != nil {
		return err
	}

	seedRunsErr := parallel(
		ctx,
		generationJobs,
		func(ctx context.Context, lane int) error {
			report := reports[lane]

			existing, countErr := f.successfulRuns(ctx, report)
			if countErr != nil {
				return countErr
			}

			for i := existing*generationJobs + lane; i < f.cfg.runs; i += generationJobs {
				key := "loadtest-seed-" + rand.Text()

				genErr := f.generate(ctx, report, key, nil)
				if genErr != nil {
					return genErr
				}

				if i%1000 == 998 {
					log.Printf("fixture run seed milestone: %d", i+2)
				}
			}

			return nil
		},
	)
	if seedRunsErr != nil {
		return seedRunsErr
	}

	runs, err := f.verifyRuns(ctx, reports)
	if err != nil {
		return err
	}

	log.Printf("successful fixture runs: %d", runs)

	existing, err := f.count(ctx, auditPath+"?limit=1")
	if err != nil {
		return err
	}

	seedAuditErr := parallel(
		ctx,
		len(groups),
		func(ctx context.Context, lane int) error {
			for i := existing + lane; i < f.cfg.audit; i += len(groups) {
				group := &groups[lane]
				body := mutation{Name: groupName(lane, !group.flipped)}

				if saveErr := f.save(
					ctx,
					groupsPath,
					"",
					group,
					body,
					nil,
				); saveErr != nil {
					return saveErr
				}

				if i%10000 == 9999 {
					log.Printf("audit seed milestone: %d", i+1)
				}
			}

			return nil
		},
	)
	if seedAuditErr != nil {
		return seedAuditErr
	}

	counts, err := f.baseline(ctx, reports)
	if err != nil {
		return err
	}

	log.Printf(
		"seeded: reports=%d accounts=%d runs=%d fixture_runs=%d audit=%d",
		counts.Reports,
		counts.Accounts,
		counts.Runs,
		counts.FixtureRuns,
		counts.Audit,
	)

	return nil
}

func (f fixture) baseline(
	ctx context.Context,
	reports []resource,
) (baseline, error) {
	var counts baseline

	for _, item := range []struct {
		path  string
		min   int
		count *int
	}{
		{reportsPath, f.cfg.reports, &counts.Reports},
		{accountsPath, f.cfg.accounts, &counts.Accounts},
		{runsPath, f.cfg.runs, &counts.Runs},
		{auditPath, f.cfg.audit, &counts.Audit},
	} {
		count, err := f.count(ctx, item.path+"?limit=1")
		if err != nil {
			return counts, err
		}

		if count < item.min {
			return counts, fmt.Errorf(
				"%s has %d records, want at least %d; run seed first",
				item.path,
				count,
				item.min,
			)
		}

		*item.count = count
	}

	var err error

	counts.FixtureRuns, err = f.verifyRuns(ctx, reports)

	return counts, err
}

func (f fixture) verifyRuns(
	ctx context.Context,
	reports []resource,
) (int, error) {
	var total int

	for _, report := range reports[:generationJobs] {
		count, err := f.successfulRuns(ctx, report)
		if err != nil {
			return 0, err
		}

		total += count
	}

	if total < f.cfg.runs {
		return total, fmt.Errorf(
			"only %d successful fixture runs, want at least %d; run seed first",
			total,
			f.cfg.runs,
		)
	}

	return total, nil
}

func parallel(
	ctx context.Context,
	count int,
	job func(context.Context, int) error,
) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	var workers sync.WaitGroup

	for lane := range count {
		workers.Go(func() {
			if err := job(ctx, lane); err != nil {
				cancel(err)
			}
		})
	}

	workers.Wait()

	return context.Cause(ctx)
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}
