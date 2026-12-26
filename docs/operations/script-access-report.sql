-- До 031. Вывод не содержит кода скриптов.
select s.public_id, s.name,
       case when count(e.id)=1 and bool_and(e.method in ('session','token') and e.actor_id=v.author_id)
            then a.id end as proposed_owner,
       case when v.author_id is null then 'no author'
            when a.id is null then 'unavailable account'
            when count(e.id)<>1 then 'missing or ambiguous creation'
            when not bool_and(e.method in ('session','token') and e.actor_id is not distinct from v.author_id)
                then 'unconfirmed author'
            else 'private' end as decision
from lua_scripts s
left join script_versions v on v.script_id=s.id and v.version=1
left join accounts a on a.id=v.author_id and a.role in ('admin','editor') and not a.disabled and not a.ad_denied
left join audit_events e on e.object_type='script' and e.object_key=s.name
    and e.action='script.create' and e.result='success'
group by s.id, v.author_id, a.id
order by s.name;
