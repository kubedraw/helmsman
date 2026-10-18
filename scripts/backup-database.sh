#!/usr/bin/env sh
set -eu
umask 077
{ [ "$#" -eq 1 ] && [ -n "${PGDATABASE:-}" ]; } || { printf 'Usage: PGDATABASE=<database> backup-database.sh <new-backup.dump>\n' >&2; exit 2; }
for tool in pg_dump pg_restore psql mktemp ln; do command -v "$tool" >/dev/null || { printf 'PostgreSQL client tools are required.\n' >&2; exit 2; }; done
destination=$1
{ [ ! -e "$destination" ] && [ ! -L "$destination" ]; } || { printf 'Backup destination already exists.\n' >&2; exit 2; }
directory=$(dirname -- "$destination")
[ -d "$directory" ] || { printf 'Backup directory must already exist and be private.\n' >&2; exit 2; }
actual=$(psql -X -v ON_ERROR_STOP=1 -Atc 'SELECT current_database()')
[ "$actual" = "$PGDATABASE" ] || { printf 'Connected database differs from PGDATABASE.\n' >&2; exit 2; }
partial=$(mktemp "$directory/.helmsman-backup.XXXXXXXX")
trap 'rm -f -- "$partial"' EXIT
pg_dump --format=custom --no-owner --no-privileges --file="$partial"
pg_restore --list "$partial" >/dev/null
# A same-filesystem hard link publishes the complete file atomically and refuses
# an existing target, including one created since the initial check.
ln -T -- "$partial" "$destination"
printf 'Database backup complete. Store it as sensitive data.\n'
