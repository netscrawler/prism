begin;

alter table public_links
    add column legacy boolean not null default true,
    add column outputs jsonb not null default '[]';

-- До 027 выдавался первый HTML либо первый успешный файл среди всех выходов.
with formats as (
    select r.id, n.pos, f.idx, n.node->>'id' as node_id, f.format
    from reports r
    cross join lateral json_array_elements(report_dsl_for_queries(r.dsl)->'nodes')
        with ordinality as n(node, pos)
    cross join lateral json_array_elements_text(n.node->'properties'->'formats')
        with ordinality as f(format, idx)
    where n.node->>'component' = 'snk.report'
      and exists (select 1 from public_links p where p.report_id = r.id)
), chosen as (
    select *, min(case when format = 'html' then pos end) over (partition by id) as first_html
    from formats
), grants as (
    select id, jsonb_agg(jsonb_build_object('node_id', node_id, 'format', format)
        order by pos, idx) as outputs
    from chosen
    where first_html is null or (pos = first_html and format = 'html')
    group by id
)
update public_links p set outputs = g.outputs from grants g where p.report_id = g.id;

alter table public_links alter column legacy set default false;

commit;
