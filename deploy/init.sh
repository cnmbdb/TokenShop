#!/bin/sh
(
set -eu
for name in tokenshop sub2api newapi; do
 case "$name" in
 tokenshop) pass=$SHOP_DB ;;
 sub2api) pass=$SUB_DB ;;
 newapi) pass=$NEW_DB ;;
 esac
 psql -v ON_ERROR_STOP=1 -U postgres -d postgres --set=role="$name" --set=secret="$pass" <<'SQL'
CREATE ROLE :"role" LOGIN PASSWORD :'secret';
CREATE DATABASE :"role" OWNER :"role";
REVOKE CONNECT ON DATABASE :"role" FROM PUBLIC;
GRANT CONNECT ON DATABASE :"role" TO :"role";
SQL
done
)
