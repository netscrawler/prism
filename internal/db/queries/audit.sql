-- name: InsertAuditEvent :exec
insert into audit_events (actor_id, actor_login, actor_ip, method, action, object_type, object_key, result, details, request_id)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: ListAuditEvents :one
-- Keep the page and count predicates in sync. The bounded page can use the
-- created_at/id index without sorting a materialized copy of all matching rows.
with page as (
    select id, created_at, actor_id, actor_login, host(actor_ip) as actor_ip,
           method, action, object_type, object_key, result, details, request_id
    from audit_events
    where created_at >= sqlc.arg(retention_cutoff)::timestamptz
      and ((sqlc.arg(actor_ids)::uuid[] is null and sqlc.arg(actor_refs)::jsonb[] is null)
           or actor_id = any(sqlc.arg(actor_ids)::uuid[])
           or (actor_id is null and jsonb_build_array(method, actor_login) = any(sqlc.arg(actor_refs)::jsonb[])))
      and (sqlc.arg(actions)::text[] is null or action = any(sqlc.arg(actions)::text[]))
      and (sqlc.arg(object_types)::text[] is null or object_type = any(sqlc.arg(object_types)::text[]))
      and (sqlc.arg(object_refs)::jsonb[] is null
           or jsonb_build_array(object_type, object_key) = any(sqlc.arg(object_refs)::jsonb[]))
      and (sqlc.narg(object_key)::text is null or object_key = sqlc.narg(object_key)::text)
      and (sqlc.narg(created_from)::timestamptz is null or created_at >= sqlc.narg(created_from)::timestamptz)
      and (sqlc.narg(created_to)::timestamptz is null or created_at < sqlc.narg(created_to)::timestamptz)
    order by created_at desc, id desc
    limit sqlc.arg(page_size)::bigint offset sqlc.arg(page_offset)::bigint
)
select (
    select count(*)
    from audit_events
    where created_at >= sqlc.arg(retention_cutoff)::timestamptz
      and ((sqlc.arg(actor_ids)::uuid[] is null and sqlc.arg(actor_refs)::jsonb[] is null)
           or actor_id = any(sqlc.arg(actor_ids)::uuid[])
           or (actor_id is null and jsonb_build_array(method, actor_login) = any(sqlc.arg(actor_refs)::jsonb[])))
      and (sqlc.arg(actions)::text[] is null or action = any(sqlc.arg(actions)::text[]))
      and (sqlc.arg(object_types)::text[] is null or object_type = any(sqlc.arg(object_types)::text[]))
      and (sqlc.arg(object_refs)::jsonb[] is null
           or jsonb_build_array(object_type, object_key) = any(sqlc.arg(object_refs)::jsonb[]))
      and (sqlc.narg(object_key)::text is null or object_key = sqlc.narg(object_key)::text)
      and (sqlc.narg(created_from)::timestamptz is null or created_at >= sqlc.narg(created_from)::timestamptz)
      and (sqlc.narg(created_to)::timestamptz is null or created_at < sqlc.narg(created_to)::timestamptz)
)::bigint as total,
       coalesce(jsonb_agg(to_jsonb(page) || jsonb_strip_nulls(jsonb_build_object('object_name', c.name))
                          order by page.created_at desc, page.id desc), '[]'::jsonb)::jsonb as items
from page
left join (connections c join source_access a on a.id = c.id and a.resource = 'connection' and not a.retired)
    on page.object_type = 'connection'
   and c.id = case when page.object_key ~ '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'
                   then page.object_key::uuid end;

-- name: DeleteExpiredAuditEvents :execrows
delete from audit_events where created_at < sqlc.arg(cutoff)::timestamptz;

-- name: AuditFilterOptions :one
with events as (
    select actor_id, actor_login, method, action, object_type, object_key, created_at, id
    from audit_events where created_at >= sqlc.arg(retention_cutoff)::timestamptz
), actors as (
    -- Для учётки нужна одна строка независимо от способа входа.
    select distinct on (actor_id, case when actor_id is null then method end,
                        case when actor_id is null then actor_login end)
           actor_id, actor_login, method
    from events
    order by actor_id, case when actor_id is null then method end,
             case when actor_id is null then actor_login end, created_at desc, id desc
), objects as (
    -- Ключ account бывает логином, в том числе похожим на UUID другой учётки.
    select object_type, object_key,
           case when object_key ~ '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'
                     and (object_type <> 'account' or bool_and(action in (
                         'ldap.sync.revoke', 'telegram_link.issue', 'telegram_link.apply', 'telegram_link.unlink')))
                then object_key::uuid end as object_id
    from events group by object_type, object_key
), named as (
    select object_type, object_key, coalesce(case object_type
        when 'report' then (select coalesce(nullif(report_dsl_for_queries(dsl)->>'title', ''), name)
                            from reports where id = object_id)
        when 'run' then (select report_name from runs where id = object_id)
        when 'connection' then (select c.name from connections c join source_access a on a.id = c.id
                                where c.id = object_id and a.resource = 'connection' and not a.retired)
        when 'secret' then (select name from secrets where id = object_id)
        when 'alert_rule' then (select name from alert_rules where id = object_id)
        when 'account' then (select coalesce(nullif(display_name, ''), login) from accounts where id = object_id)
        when 'api_token' then (select name from api_tokens where id = object_id)
        when 'ldap_mapping' then (select ad_group_dn from ldap_mappings where id = object_id)
        when 'chat' then (select title from chats where public_id = object_id)
        when 'recipient' then (select name from recipients where public_id = object_id)
        when 'cron' then (select name from crons where public_id = object_id)
        when 'public_link' then (select r.name from public_links l join reports r on r.id = l.report_id
                                 where l.id = object_id)
    end, '') as name from objects
)
select jsonb_build_object(
    'actors', coalesce((select jsonb_agg(jsonb_build_object(
        'id', actor_id, 'login', coalesce(a.login, actor_login), 'method', method,
        'name', coalesce(a.display_name, '')) order by a.display_name, actor_login, actor_id, method)
        from actors left join accounts a on a.id = actor_id), '[]'::jsonb),
    'actions', coalesce((select jsonb_agg(distinct action order by action) from events), '[]'::jsonb),
    'object_types', coalesce((select jsonb_agg(distinct object_type order by object_type) from events), '[]'::jsonb),
    'objects', coalesce((select jsonb_agg(jsonb_build_object(
        'type', object_type, 'key', object_key, 'name', name) order by name, object_type, object_key)
        from named), '[]'::jsonb)
)::jsonb as options;
