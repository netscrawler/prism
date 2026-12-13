-- name: ListLDAPMappings :many
select id, ad_group_guid, ad_group_dn, kind, role, access_group_id, permission, revision
from ldap_mappings
order by id;

-- name: ListLDAPMappingsPage :many
select id, ad_group_guid, ad_group_dn, kind, role, access_group_id, permission, revision
from ldap_mappings
order by lower(ad_group_dn), id
limit sqlc.arg('limit') offset sqlc.arg('offset')::bigint;

-- name: CountLDAPMappings :one
select count(*) from ldap_mappings;

-- name: GetLDAPMappingByID :one
select id, ad_group_guid, ad_group_dn, kind, role, access_group_id, permission, revision
from ldap_mappings where id = $1;

-- name: CreateLDAPMapping :one
insert into ldap_mappings (id, ad_group_guid, ad_group_dn, kind, role, access_group_id, permission)
values ($1, $2, $3, $4, $5, $6, $7)
returning id, ad_group_guid, ad_group_dn, kind, role, access_group_id, permission, revision;

-- name: UpdateLDAPMapping :one
update ldap_mappings
set ad_group_guid = $2, ad_group_dn = $3, kind = $4, role = $5,
    access_group_id = $6, permission = $7, revision = revision + 1
where id = $1 and revision = $8
returning id, ad_group_guid, ad_group_dn, kind, role, access_group_id, permission, revision;

-- name: DeleteLDAPMapping :execrows
delete from ldap_mappings where id = $1 and revision = $2;

-- name: GetLDAPMappingsRevision :one
select revision from ldap_mappings_revision where singleton;

-- name: LockLDAPMappingsRevisionForShare :one
select revision from ldap_mappings_revision where singleton for share;

-- name: BumpLDAPMappingsRevision :one
update ldap_mappings_revision set revision = revision + 1 where singleton
returning revision;
