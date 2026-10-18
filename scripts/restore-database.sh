#!/usr/bin/env sh
set -eu
umask 077
{ [ "$#" -eq 1 ] && [ -n "${PGDATABASE:-}" ]; } || { printf 'Usage: PGDATABASE=<empty-database> restore-database.sh <backup.dump>\n' >&2; exit 2; }
for tool in psql pg_restore mktemp; do command -v "$tool" >/dev/null || { printf 'PostgreSQL client tools are required.\n' >&2; exit 2; }; done
{ [ -f "$1" ] && [ -r "$1" ]; } || { printf 'A readable backup is required.\n' >&2; exit 2; }
case "$PGDATABASE" in postgres|template0|template1) printf 'A separate empty target database is required.\n' >&2; exit 2;; esac
actual=$(psql -X -v ON_ERROR_STOP=1 -Atc 'SELECT current_database()')
[ "$actual" = "$PGDATABASE" ] || { printf 'Connected database differs from PGDATABASE.\n' >&2; exit 2; }
objects=$(psql -X -v ON_ERROR_STOP=1 -Atc "SELECT
 (SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
  WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema') +
 (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
  WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema') +
 (SELECT count(*) FROM pg_type t JOIN pg_namespace n ON n.oid=t.typnamespace
  WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema')")
[ "$objects" = 0 ] || { printf 'Restore refused: target database contains application objects.\n' >&2; exit 2; }
pg_restore --list -- "$1" >/dev/null
working=$(mktemp -d "${TMPDIR:-/tmp}/helmsman-restore.XXXXXXXX")
trap 'rm -f -- "$working/restore.sql" "$working/revoke.sql"; rmdir -- "$working"' EXIT
# Decode and validate the archive before touching the target database.
pg_restore --exit-on-error --no-owner --no-privileges --file="$working/restore.sql" -- "$1"
cat > "$working/revoke.sql" <<'SQL'
SET LOCAL search_path TO pg_catalog, public;
DELETE FROM public.browser_sessions;
DELETE FROM public.oidc_states;
UPDATE public.users SET session_version=session_version+1;
UPDATE public.api_tokens SET revoked_at=now() WHERE revoked_at IS NULL;
SQL
# One transaction includes both restore and credential invalidation. Never
# --clean or --create: any SQL/credential-reset error rolls back the whole restore.
psql -X -v ON_ERROR_STOP=1 --single-transaction --file="$working/restore.sql" --file="$working/revoke.sql"
printf 'Database restored; previous browser sessions, OIDC state and API tokens invalidated. Verify data before starting workers.\n'
