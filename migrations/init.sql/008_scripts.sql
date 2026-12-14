create table lua_scripts
(
    id serial primary key,
    name varchar(255) unique not null,
    script TEXT not null
);
