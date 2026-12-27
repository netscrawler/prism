package db_test

import (
	"os"
	"testing"

	"prism/internal/db/sqlcgen"
	"prism/internal/testpostgres"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestSystemCleanupMigration(t *testing.T) {
	t.Parallel()

	const migrations = "../../migrations/init.sql"

	raw, err := os.ReadFile(migrations + "/041_system_cleanup_schedule.sql")
	require.NoError(t, err)

	for _, scenario := range []string{"clean", "none", "disabled", "multiple"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			pool := testpostgres.NewPool(t, migrations)
			exec := func(statement string) {
				t.Helper()

				_, execErr := pool.Exec(ctx, statement)
				require.NoError(t, execErr)
			}

			if scenario != "clean" {
				exec(`
					delete from crons;
					alter table crons drop constraint crons_system_cleanup;
					insert into reports (id,name,dsl) values (md5('null')::uuid,'null','{"crons":null}');
				`)
			}

			if scenario == "disabled" {
				exec(`insert into crons(public_id,name,cron,event_type)
					  values(md5('disabled')::uuid,'Очистка сообщений','0 8 * * *',1)`)
			}

			if scenario == "multiple" {
				exec(`
					insert into crons(public_id,name,cron,is_active,event_type) values
						(md5('day')::uuid,'Очистка сообщений','0 8 * * *',true,0),
						(md5('taken')::uuid,'Очистка сообщений 2','0 9 * * *',false,0),
						(md5('early')::uuid,'early','0 5 * * *',false,1),
						(md5('late')::uuid,'late','0 6 * * *',true,1);
					update delivery_access set everyone_mask=3 where id=md5('day')::uuid;
					insert into reports(id,name,dsl,archived) values
						(md5('r')::uuid,'archived',
						'{"cr\u006fns":["early","Очистка сообщений 2","late","Очистка сообщений"],
						"x-ui":{"\u0000":"\u0000\u0001\\u0000","huge":1e999999}}',true),
						(md5('s')::uuid,'current','{"crons":["late"]}',false);
					insert into report_crons select r.id,c.id from reports r cross join crons c
						where r.archived or (r.name='current' and c.name='late');
					insert into report_versions(report_id,version,dsl,author_login)
						select id,1,dsl,'original' from reports;
					insert into runs(id,kind,state,snapshot)
						values(md5('run')::uuid,'cleanup','failed','{"name":"late"}');
					insert into delete_obligations(id,channel,chat_id,thread_id,message_id,due_at,source_run_id)
						values(md5('m')::uuid,'tg',1,0,'42',now(),md5('run')::uuid);
				`)
			}

			exec(string(raw))

			var id int

			require.NoError(
				t,
				pool.QueryRow(ctx, "select id from crons where event_type=1").
					Scan(&id),
			)
			exec(string(raw))

			var valid bool

			require.NoError(t, pool.QueryRow(ctx, `
				select count(*)=1 and bool_and(id=$1 and is_active and name='Очистка сообщений'
					and cron='0 * * * *' and not exists(select from delivery_access where id=public_id))
				from crons where event_type=1`, id).Scan(&valid))
			require.True(t, valid)

			_, lockErr := sqlcgen.New(pool).
				LockReportCron(ctx, "Очистка сообщений")
			require.ErrorIs(t, lockErr, pgx.ErrNoRows)

			if scenario == "multiple" {
				require.NoError(t, pool.QueryRow(ctx, `
					select (select count(*)=2 from report_crons)
						and exists(select from crons c join delivery_access a on a.id=c.public_id
							join report_crons rc on rc.cron_id=c.id
							where c.public_id=md5('day')::uuid and c.name='Очистка сообщений 3'
								and c.is_active and c.cron='0 8 * * *' and c.revision=2 and a.everyone_mask=3)
						and exists(select from reports where archived and revision=2
							and (report_dsl_for_queries(dsl)->'crons')::jsonb='["Очистка сообщений 2","Очистка сообщений 3"]'
							and strpos(dsl::text,'{"\u0000":"\u0000\u0001\\u0000","huge":1e999999}')>0)
						and exists(select from reports where name='current' and revision=2 and (dsl->'crons')::text='[]')
						and exists(select from report_versions where dsl::text like '%"early"%')
						and exists(select from runs where snapshot='{"name":"late"}')
						and exists(select from delete_obligations where state='pending' and message_id='42')
				`).Scan(&valid))
				require.True(t, valid)
			}
		})
	}
}
