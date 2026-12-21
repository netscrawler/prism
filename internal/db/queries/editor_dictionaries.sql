-- name: GetEditorDictionaryNames :one
select
    array(select name from recipients order by name)::text[] as recipients,
    array(select distinct title::text from chats where btrim(title) <> '' order by title::text)::text[] as chats,
    array(select name from crons order by name)::text[] as crons,
    array(select name from lua_scripts order by name)::text[] as scripts,
    array(select name from secrets order by name)::text[] as secrets,
    array(select host from secrets order by name)::text[] as secret_hosts;
