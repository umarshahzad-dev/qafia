#!/bin/sh
set -eu

PGUSER="${POSTGRES_USER:-qafia}"
PGDB="${POSTGRES_DB:-qafia}"
SCRATCH_CONTAINER="qafia-restore-drill-$$"
DUMP_FILE="$(mktemp "${TMPDIR:-/tmp}/qafia-backup-XXXXXX.dump")"

cleanup() {
	docker rm -f "$SCRATCH_CONTAINER" >/dev/null 2>&1 || true
	rm -f "$DUMP_FILE"
}
trap cleanup EXIT INT TERM

SRC_CONTAINER="$(docker compose ps -q postgres 2>/dev/null || true)"
if [ -z "$SRC_CONTAINER" ]; then
	echo "ERROR: Docker Compose 'postgres' container is not running. Run 'make up' first." >&2
	exit 1
fi

if ! docker exec "$SRC_CONTAINER" pg_isready -U "$PGUSER" -d "$PGDB" >/dev/null 2>&1; then
	echo "ERROR: Source postgres container ($SRC_CONTAINER) is not ready." >&2
	exit 1
fi

echo "==> 1/5 Dumping live database ($PGDB) with pg_dump --format=custom..."
DUMP_START="$(date +%s)"
docker exec "$SRC_CONTAINER" pg_dump -U "$PGUSER" -d "$PGDB" --format=custom > "$DUMP_FILE"
DUMP_END="$(date +%s)"
DUMP_BYTES="$(wc -c < "$DUMP_FILE" | tr -d '[:space:]')"
echo "    Dump complete: ${DUMP_BYTES} bytes in $((DUMP_END - DUMP_START))s"

echo "==> 2/5 Starting ephemeral scratch container ($SCRATCH_CONTAINER)..."
docker run -d \
	--name "$SCRATCH_CONTAINER" \
	-e "POSTGRES_USER=$PGUSER" \
	-e "POSTGRES_PASSWORD=scratch_drill" \
	-e "POSTGRES_DB=$PGDB" \
	postgres:16-alpine >/dev/null

READY=0
ATTEMPT=0
while [ "$ATTEMPT" -lt 30 ]; do
	if docker exec "$SCRATCH_CONTAINER" pg_isready -U "$PGUSER" -d "$PGDB" >/dev/null 2>&1; then
		READY=1
		break
	fi
	ATTEMPT=$((ATTEMPT + 1))
	sleep 1
done
if [ "$READY" -ne 1 ]; then
	echo "ERROR: Scratch postgres container did not become ready in time." >&2
	exit 1
fi

echo "==> 3/5 Restoring dump into scratch container with pg_restore --exit-on-error..."
RESTORE_START="$(date +%s)"
docker exec -i "$SCRATCH_CONTAINER" pg_restore \
	-U "$PGUSER" \
	-d "$PGDB" \
	--no-owner \
	--no-privileges \
	--exit-on-error < "$DUMP_FILE"
RESTORE_END="$(date +%s)"
echo "    Restore complete in $((RESTORE_END - RESTORE_START))s"

echo "==> 4/5 Verifying extensions, schema_migrations, and table row-count parity..."
EXT_COUNT="$(docker exec "$SCRATCH_CONTAINER" psql -U "$PGUSER" -d "$PGDB" -tAc "SELECT COUNT(*) FROM pg_extension WHERE extname = 'pg_trgm';")"
if [ "$EXT_COUNT" != "1" ]; then
	echo "ERROR: pg_trgm extension missing in restored database (count=$EXT_COUNT)." >&2
	exit 1
fi

SRC_MIGRATION="$(docker exec "$SRC_CONTAINER" psql -U "$PGUSER" -d "$PGDB" -tAc "SELECT version || ':' || dirty FROM schema_migrations LIMIT 1;")"
DST_MIGRATION="$(docker exec "$SCRATCH_CONTAINER" psql -U "$PGUSER" -d "$PGDB" -tAc "SELECT version || ':' || dirty FROM schema_migrations LIMIT 1;")"
if [ -z "$SRC_MIGRATION" ] || [ "$SRC_MIGRATION" != "$DST_MIGRATION" ]; then
	echo "ERROR: schema_migrations mismatch (source=$SRC_MIGRATION, restored=$DST_MIGRATION)." >&2
	exit 1
fi
case "$DST_MIGRATION" in
	*:f|*:false) ;;
	*)
		echo "ERROR: restored schema_migrations dirty flag is not false ($DST_MIGRATION)." >&2
		exit 1
		;;
esac
echo "    pg_trgm=1, schema_migrations=$DST_MIGRATION"

TABLES="languages users poems hashtags poem_hashtags follows blocks poem_likes comments reposts collections reports admin_audit_logs"
for tbl in $TABLES; do
	SRC_CNT="$(docker exec "$SRC_CONTAINER" psql -U "$PGUSER" -d "$PGDB" -tAc "SELECT COUNT(*) FROM $tbl;")"
	DST_CNT="$(docker exec "$SCRATCH_CONTAINER" psql -U "$PGUSER" -d "$PGDB" -tAc "SELECT COUNT(*) FROM $tbl;")"
	if [ "$SRC_CNT" != "$DST_CNT" ]; then
		echo "ERROR: Row-count mismatch on $tbl (source=$SRC_CNT, restored=$DST_CNT)." >&2
		exit 1
	fi
	printf "    %-18s source=%-8s restored=%-8s [OK]\n" "$tbl" "$SRC_CNT" "$DST_CNT"
done

echo "==> 5/5 Verifying live FTS search_vector query parity..."
FTS_QUERY="SELECT COUNT(*) FROM poems WHERE search_vector @@ plainto_tsquery('simple', 'love');"
SRC_FTS="$(docker exec "$SRC_CONTAINER" psql -U "$PGUSER" -d "$PGDB" -tAc "$FTS_QUERY")"
DST_FTS="$(docker exec "$SCRATCH_CONTAINER" psql -U "$PGUSER" -d "$PGDB" -tAc "$FTS_QUERY")"
if [ "$SRC_FTS" != "$DST_FTS" ]; then
	echo "ERROR: FTS query mismatch (source=$SRC_FTS, restored=$DST_FTS)." >&2
	exit 1
fi
echo "    FTS query parity: source=$SRC_FTS restored=$DST_FTS [OK]"
echo "Backup/restore drill PASSED."
