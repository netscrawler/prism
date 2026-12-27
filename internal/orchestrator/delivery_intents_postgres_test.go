package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"prism/internal/artifact"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/delivery"
	"prism/internal/delivery/guard"
	"prism/internal/delivery/outcome"
	"prism/internal/delivery/smtp"
	"prism/internal/delivery/telegram"
	"prism/internal/export"
	"prism/internal/export/layout"
	"prism/internal/generator"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/runqueue"
	"prism/internal/service"
	"prism/internal/shareddelivery"
	"prism/internal/store"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mymmrac/telego"
	"github.com/stretchr/testify/require"
)

type intentSMBFunc func(context.Context, string, models.Data) error

func (f intentSMBFunc) Upload(
	ctx context.Context,
	address string,
	data models.Data,
) error {
	return f(ctx, address, data)
}

func TestPostgresRunDeliveryIntents(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	storage := artifact.NewStore(pool, t.TempDir(), 1024)
	require.NoError(t, storage.Prepare())

	_, err := pool.Exec(t.Context(), `
		insert into integration_settings(channel,active) values ('smb','{"enabled":true}'),('telegram','{"enabled":true,"bot_id":"1"}');
 create function lose_delivery_confirmation() returns trigger language plpgsql as $$
		begin
		    raise exception using errcode = '08006', message = 'connection lost';
		end;
		$$;
		create trigger lose_delivery_confirmation before update on delivery_intents
		for each row when (new.state = 'sent' and new.target->'addresses'->>0 = 'lost result')
		execute procedure lose_delivery_confirmation();
	`)
	require.NoError(t, err)

	log := slog.New(slog.DiscardHandler)

	for _, tt := range []struct {
		name          string
		kind          models.RunKind
		fileOnly      bool
		wantState     models.RunStatus
		wantCode      string
		wantRows      int
		wantAddresses []string
		wantFailed    int
		wantFailedID  int32
		wantPending   int
		stop          string
	}{
		{
			name: "destination changed", kind: models.RunKindManual, stop: "changed",
			wantState: models.RunStatusPartial, wantCode: "delivery_failed", wantRows: 6,
			wantAddresses: []string{"first", "first", "last", "last"}, wantFailed: 2, wantFailedID: 12,
		},
		{
			name: "one failed recipient", kind: models.RunKindTelegram,
			wantState: models.RunStatusPartial, wantCode: "delivery_failed", wantRows: 6,
			wantAddresses: []string{"first", "first", "fails", "fails", "last", "last"},
			wantFailed:    2, wantFailedID: 12,
		},
		{
			name: "chat left after snapshot", kind: models.RunKindTelegram, stop: "left",
			wantState: models.RunStatusPartial, wantCode: "delivery_failed", wantRows: 6,
			wantAddresses: []string{"first", "first", "last", "last"},
			wantFailed:    2, wantFailedID: 12,
		},
		{name: "file", kind: models.RunKindWeb, fileOnly: true, wantState: models.RunStatusSuccess},
		{name: "test file", kind: models.RunKindTest, fileOnly: true, wantState: models.RunStatusSuccess},
		{name: "test telegram", kind: models.RunKindTest, wantState: models.RunStatusSuccess, wantRows: 2},
		{
			name: "access revoked after send", kind: models.RunKindManual, stop: "revoke",
			wantState: models.RunStatusPartial, wantCode: "report_unavailable", wantRows: 3,
			wantAddresses: []string{"first", "first"}, wantFailed: 1, wantFailedID: 12,
		},
		{
			name: "database loses confirmation", kind: models.RunKindTelegram, stop: "database",
			wantState: models.RunStatusInterrupted, wantCode: "delivery_unknown", wantRows: 1,
			wantAddresses: []string{"lost result"}, wantPending: 1,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			id := uuid.New()
			_, err := pool.Exec(
				ctx,
				"insert into runs(id, kind, state, report_id, author_id) values ($1, $2, 'running', $1, $1)",
				id,
				tt.kind,
			)
			require.NoError(t, err)

			files := make([]models.Data, 0, 2)
			outputs := make([]pipeline.Artifact, 0, 2)

			for range 2 {
				file := models.NewArtifactData(
					layout.FormatCSV,
					"out.csv",
					[]byte("row"),
				)

				file.ArtifactID = uuid.New()
				files = append(files, file)
				outputs = append(outputs, pipeline.Artifact{
					ID:     file.ArtifactID,
					Format: file.Format,
					Name:   file.FileName,
					Bytes:  file.Data.Bytes(),
				})
			}

			var addresses []string

			smb := intentSMBFunc(
				func(ctx context.Context, address string, data models.Data) error {
					addresses = append(addresses, address)

					var pending int

					queryErr := pool.QueryRow(ctx, `
					select count(*) from delivery_intents
					where run_id = $1 and state = 'pending'
					and target->'addresses'->>0 = $2 and artifact_ids = array[$3::uuid]
				`, id, address, data.ArtifactID).Scan(&pending)
					require.NoError(t, queryErr)
					require.Equal(t, 1, pending)

					if tt.stop == "revoke" && len(addresses) == len(files) {
						_, revokeErr := pool.Exec(
							ctx,
							"update reports set everyone_mask=1 where id=$1",
							id,
						)
						require.NoError(t, revokeErr)
					}

					if address == "fails" {
						return errors.New("private upstream error")
					}

					return nil
				},
			)
			api := &queuedRunTelegramAPI{}
			bot, err := telego.NewBot(
				"1:"+strings.Repeat("a", 35),
				telego.WithAPICaller(api),
			)
			require.NoError(t, err)

			o := &Orchestrator{
				log: log,
				gen: resultGenerator{generator.Result{
					Approved: true,
					Files:    files,
					Pipeline: &pipeline.Result{Artifacts: outputs},
				}},
				snd: delivery.NewDispatcher(
					shareddelivery.NewStore(pool).CheckDelivery,
					telegram.NewChatAdaptor(bot, nil, log),
					smb,
					nil,
					nil,
				),
			}
			o.SetArtifactStorage(storage, time.Hour, 1024)
			o.SetDeliveryJournal(sqlcgen.New(pool))

			report := goodReport(
				smbRcpt("first"),
				smbRcpt("fails"),
				smbRcpt("last"),
			)
			switch tt.stop {
			case "revoke":
				_, err = pool.Exec(
					ctx,
					"insert into accounts(id,login,role,source) values ($1,'sender','editor','local')",
					id,
				)
				require.NoError(t, err)

				_, err = pool.Exec(
					ctx,
					"insert into reports(id,name,dsl,active,everyone_mask) values ($1,'dispatch','{}',true,2)",
					id,
				)
				require.NoError(t, err)

				key := pgtype.UUID{Bytes: id, Valid: true}
				run := sqlcgen.Run{
					ID:       key,
					ReportID: key,
					AuthorID: key,
					Kind:     string(tt.kind),
				}

				ctx = guard.WithCheck(
					ctx,
					func(check context.Context) error { return service.AuthorizeRun(check, sqlcgen.New(pool), run, nil) },
				)

			case "left":
				report.Recipients[1] = models.Recipient{
					Type: models.TelegramRecipient,
					Chat: &models.Chat{
						ChatID:   -42,
						ChType:   models.ChatTypeTg,
						IsActive: true,
					},
				}
				_, err = pool.Exec(ctx, `
					insert into chats (public_id, chat_id, ch_type, type, is_active, membership)
					values ($1, -42, 'tg', 'group', true, 'left'), ($2, -42, 'max', 'group', true, 'member')
				`, uuid.New(), uuid.New())
				require.NoError(t, err)

			case "database":
				report.Recipients[0] = smbRcpt("lost result")
			}

			prepared := runqueue.PreparedRun{
				Report:       &report,
				FileOnly:     tt.fileOnly,
				Graph:        &pipeline.Snapshot{},
				RecipientIDs: []int32{11, 12, 13},
			}

			if tt.stop == "changed" {
				q := sqlcgen.New(pool)
				key := pgtype.UUID{Bytes: id, Valid: true}

				_, err = pool.Exec(
					ctx,
					`insert into accounts(id,login,role,source) values ($1,'manual','editor','local')`,
					id,
				)
				require.NoError(t, err)

				_, err = pool.Exec(
					ctx,
					`insert into reports(id,name,dsl,active,everyone_mask)
 values ($1,'frozen','{"schema_version":2,"title":"Report","nodes":[
 {"id":"out","component":"snk.report","properties":{"formats":["csv"]}}]}',true,2)`,
					id,
				)
				require.NoError(t, err)

				_, err = pool.Exec(ctx, `
 with r as (
 insert into recipients(id,public_id,name,type,remote_path) values
 (11,$2,'A','smb','first'), (12,$3,'B','smb','fails'),(13,$4,'C','smb','last')
 returning id)
 insert into report_recipients(report_id,recipient_id) select $1,id from r`, id, uuid.New(), uuid.New(), uuid.New())
				require.NoError(t, err)

				row, readErr := q.GetReportRowByID(ctx, key)
				require.NoError(t, readErr)

				snapshots := store.RunSnapshots{}
				raw, buildErr := snapshots.Build(
					ctx,
					q,
					row,
					store.RunSnapshotOptions{Channel: "web", Base: time.Now()},
				)
				require.NoError(t, buildErr)

				_, err = pool.Exec(ctx, `
                    delete from report_recipients;
                    update reports set revision=revision+1;
                    update recipients set remote_path='replaced' where id=12;`)
				require.NoError(t, err)

				prepared, err = snapshots.Load(
					ctx,
					q,
					sqlcgen.Run{
						ReportID: key,
						Snapshot: raw,
						Kind:     string(tt.kind),
						AuthorID: key,
					},
					service.AuthorizeRunAuthor,
				)
				require.NoError(t, err)
			}

			if !tt.fileOnly && tt.kind == models.RunKindTest {
				prepared.TelegramChat = new(int64(42))
				report.Recipients = []models.Recipient{
					runqueue.TelegramRecipient(42),
				}
				prepared.RecipientIDs = nil
			}

			run := o.handlePreparedRun(ctx, sqlcgen.Run{
				ID: pgtype.UUID{Bytes: id, Valid: true}, Kind: string(tt.kind),
			}, prepared, nil)
			require.Equal(t, string(tt.wantState), run.State)
			require.Equal(t, tt.wantCode, run.ErrorCode)

			rows, err := pool.Query(ctx, `
				select d.state, d.recipient_id, a.id, d.external_ids, d.error_code
				from delivery_intents d
				join artifacts a on a.run_id = d.run_id and a.id = any(d.artifact_ids)
				where d.run_id = $1
			`, id)
			require.NoError(t, err)

			defer rows.Close()

			seen := map[uuid.UUID]int{}

			var sent, failed, pending int

			for rows.Next() {
				var (
					state       string
					recipient   *int32
					fileID      uuid.UUID
					externalIDs []byte
					code        *string
				)

				require.NoError(
					t,
					rows.Scan(&state, &recipient, &fileID, &externalIDs, &code),
				)

				seen[fileID]++

				switch state {
				case "sent":
					sent++

					require.NotEmpty(t, externalIDs)
					require.Nil(t, code)

				case "failed":
					failed++

					require.Equal(t, tt.wantFailedID, *recipient)
					require.Equal(t, "delivery_failed", *code)

				case "pending":
					pending++

				default:
					t.Fatalf("unexpected intent state: %s", state)
				}
			}

			require.NoError(t, rows.Err())
			require.Equal(t, tt.wantRows, sent+failed+pending)
			require.Equal(t, tt.wantPending, pending)
			require.Equal(t, tt.wantFailed, failed)
			require.Equal(t, tt.wantAddresses, addresses)

			if pending == 0 && tt.stop != "revoke" {
				for _, file := range files {
					require.Equal(
						t,
						tt.wantRows/len(files),
						seen[file.ArtifactID],
					)
				}
			}

			if tt.fileOnly || tt.stop == "left" {
				require.Empty(t, api.calls)
			}
		})
	}
}

type intentSMTPFunc func(context.Context, smtp.Mail) error

func (f intentSMTPFunc) Send(ctx context.Context, mail smtp.Mail) error {
	return f(ctx, mail)
}

// @C08 №039.
func TestPostgresPersonalEmail(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	storage := artifact.NewStore(pool, t.TempDir(), 1024)
	require.NoError(t, storage.Prepare())

	_, err := pool.Exec(
		t.Context(),
		`insert into integration_settings(channel,active) values ('smtp','{"enabled":true}')`,
	)
	require.NoError(t, err)

	const address = "viewer@example.test"

	refusal := errors.New("550 private response for " + address)
	html := []layout.Format{layout.FormatHTML}

	for _, tt := range []struct {
		name                string
		formats             []layout.Format
		failure             error
		state, code, intent string
	}{
		{"html", html, nil, "succeeded", "", "sent"},
		{"multiple outputs", []layout.Format{layout.FormatHTML, layout.FormatText, layout.FormatPNG, layout.FormatPDF, layout.FormatXLSX, layout.FormatCSV, layout.FormatCSV}, nil, "succeeded", "", "sent"},
		{"refused", html, refusal, "failed", "delivery_failed", "failed"},
		{"lost", html, outcome.MarkUnknown(refusal), "interrupted", "delivery_unknown", "unknown"},
		{"empty", nil, nil, "failed", "no_artifacts", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			id := uuid.New()
			_, err := pool.Exec(
				ctx,
				`insert into runs(id,kind,state,report_id,author_id) values ($1,'web','running',$1,$1)`,
				id,
			)
			require.NoError(t, err)

			result := generator.Result{
				Approved: true,
				Pipeline: &pipeline.Result{Dashboard: &pipeline.DashboardRun{}},
			}

			var ids []uuid.UUID

			for _, format := range tt.formats {
				name := "out." + string(format)
				file := models.NewArtifactData(format, name, []byte(name))

				file.ArtifactID = uuid.New()
				ids = append(ids, file.ArtifactID)
				result.Files = append(result.Files, file)

				output := pipeline.Artifact{
					ID:     file.ArtifactID,
					NodeID: "first",
					Format: format,
					Name:   name,
					Bytes:  file.Data.Bytes(),
				}

				if format == layout.FormatHTML {
					output.HTML = &export.HTMLMetadata{}
				} else if len(ids) == len(tt.formats) {
					output.NodeID = "second"
				}

				result.Pipeline.Artifacts = append(
					result.Pipeline.Artifacts,
					output,
				)
			}

			calls := 0
			sender := intentSMTPFunc(
				func(ctx context.Context, mail smtp.Mail) error {
					calls++

					require.Equal(t, []string{address}, mail.Recipients)
					require.Empty(t, mail.Copy)
					require.Empty(t, mail.Body)
					require.Len(t, mail.Attachments, len(ids))

					names := map[string]bool{}
					for _, a := range mail.Attachments {
						require.False(t, names[a.Name])

						names[a.Name] = true
					}

					require.True(t, names["out.html"])

					var pending []uuid.UUID

					require.NoError(
						t,
						pool.QueryRow(ctx, `select artifact_ids from delivery_intents where run_id=$1 and state='pending' and recipient_id is null`, id).
							Scan(&pending),
					)
					require.ElementsMatch(t, ids, pending)

					return tt.failure
				},
			)

			var logs bytes.Buffer

			o := &Orchestrator{
				log: slog.New(slog.NewTextHandler(&logs, nil)),
				gen: resultGenerator{result},
				snd: delivery.NewDispatcher(
					shareddelivery.NewStore(pool).CheckDelivery,
					nil,
					nil,
					sender,
					nil,
				),
			}
			o.SetArtifactStorage(storage, time.Hour, 1024)
			o.SetDeliveryJournal(sqlcgen.New(pool))

			report := goodReport(
				models.Recipient{
					Type:  models.EmailRecipient,
					Email: &models.EmailTemplate{Dest: []string{address}},
				},
			)

			report.ID = id
			report.Dedup = true

			run := o.handlePreparedRun(
				ctx,
				sqlcgen.Run{
					ID:   pgtype.UUID{Bytes: id, Valid: true},
					Kind: "web",
				},
				runqueue.PreparedRun{
					Report: &report,
					Graph:  &pipeline.Snapshot{},
				},
				nil,
			)
			require.Equal(t, tt.state, run.State, run.ErrorMessage)
			require.Equal(t, tt.code, run.ErrorCode)
			require.Empty(t, run.DataHash)
			require.NotContains(t, logs.String()+run.ErrorMessage, address)
			require.NotContains(
				t,
				logs.String()+run.ErrorMessage,
				"private response",
			)

			var states string

			require.NoError(
				t,
				pool.QueryRow(ctx, `select coalesce(string_agg(state,','),'') from delivery_intents where run_id=$1`, id).
					Scan(&states),
			)
			require.Equal(t, tt.intent, states)
			require.Equal(t, min(1, len(ids)), calls)

			var count int

			require.NoError(
				t,
				pool.QueryRow(ctx, `select count(*) from dashboard_versions where report_id=$1`, id).
					Scan(&count),
			)
			require.Zero(t, count)
		})
	}
}

// @C08 №039.
func TestPostgresWebTelegramStopsAfterRebinding(t *testing.T) {
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	q := sqlcgen.New(pool)
	key := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	_, err := pool.Exec(ctx, `
  insert into integration_settings(channel,active)
  values ('telegram','{"enabled":true,"bot_id":"1"}')`)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
  insert into accounts(id,login,role,source,telegram_id)
  values ($1,'sender','viewer','local',42)`, key)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
  insert into reports(id,name,dsl,active,everyone_mask)
  values ($1,'dispatch','{}',true,2)`, key)
	require.NoError(t, err)

	target, err := auth.ReadPersonalRecipient(ctx, q, key)
	require.NoError(t, err)
	require.NotNil(t, target.Versions.Telegram)

	report := goodReport(runqueue.TelegramRecipient(42))
	snapshot, err := json.Marshal(map[string]any{
		"recipient_version": target.Versions.Telegram,
		"recipients":        report.Recipients,
	})
	require.NoError(t, err)

	run := sqlcgen.Run{
		Kind:     "web",
		ReportID: key,
		AuthorID: key,
		Snapshot: snapshot,
	}
	api := &queuedRunTelegramAPI{}
	bot, err := telego.NewBot(
		"1:"+strings.Repeat("a", 35),
		telego.WithAPICaller(api),
	)
	require.NoError(t, err)

	log := slog.New(slog.DiscardHandler)
	o := &Orchestrator{
		log: log,
		gen: resultGenerator{
			generator.Result{Approved: true, Files: []models.Data{
				models.NewArtifactData(
					layout.FormatCSV,
					"one.csv",
					[]byte("one"),
				),
				models.NewArtifactData(
					layout.FormatCSV,
					"two.csv",
					[]byte("two"),
				),
			}},
		},
		snd: delivery.NewDispatcher(
			allowDelivery,
			telegram.NewChatAdaptor(bot, nil, log),
			nil,
			nil,
			nil,
		),
	}

	ctx = guard.WithCheck(ctx, func(check context.Context) error {
		if len(api.calls) == 1 {
			_, changeErr := pool.Exec(
				check,
				"update accounts set telegram_id=43 where id=$1",
				key,
			)
			require.NoError(t, changeErr)
		}

		return service.AuthorizeRun(check, q, run, target.ChatID)
	})

	result := o.handlePreparedRun(ctx, run, runqueue.PreparedRun{
		Report:       &report,
		Graph:        &pipeline.Snapshot{},
		TelegramChat: target.ChatID,
	}, nil)

	require.Equal(t, []string{"sendDocument"}, api.calls)
	require.Equal(t, string(models.RunStatusPartial), result.State)
	require.Equal(t, "report_unavailable", result.ErrorCode)
}
