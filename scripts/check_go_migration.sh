#!/usr/bin/env bash
# Перевіряє перехід на Go: база, створена Python-версією, після міграції зберігає рядки
# й отримує ту саму схему, що й нова база. Потребує TEST_DATABASE_URL, psql і pg_dump.
set -euo pipefail
cd "$(dirname "$0")/.."

server="${TEST_DATABASE_URL:?Set TEST_DATABASE_URL to a disposable PostgreSQL server}"
suffix="$$_$RANDOM"
legacy="legacy_$suffix" fresh="fresh_$suffix" work="$(mktemp -d)"
with_database() { python3 -c 'import sys,urllib.parse as u; print(u.urlsplit(sys.argv[1])._replace(path="/"+sys.argv[2]).geturl())' "$server" "$1"; }
cleanup() {
  for name in "$legacy" "$fresh"; do psql "$server" -qc "DROP DATABASE IF EXISTS $name WITH (FORCE)" 2>/dev/null; done
  rm -rf "$work"
}
trap cleanup EXIT

psql "$server" -qc "CREATE DATABASE $legacy" -c "CREATE DATABASE $fresh"
DATABASE_URL="" python3 - "$(with_database "$legacy")" <<'PY'
import sys
from queue_bot.storage import catalog, database
from queue_bot.services import admins, queues, users
from tests.sample_catalog import sample_catalog

conn = database.connect(sys.argv[1])
admins.init_admins(conn, [100])
catalog.insert_subjects(conn, sample_catalog())
for number, name in enumerate(('Староста Олена', 'Тестовий Андрій', 'Тестова Ірина')):
    users.register_user(conn, 100 + number, name)
session = queues.create_queue(conn, 100, 1, 1)
queues.join_queue(conn, 101, session, 3, lab_count=2, planned_minutes=20)
queues.join_queue(conn, 102, session, lab_count=1, planned_minutes=10)
queues.leave_queue(conn, 102, session)
conn.execute("""INSERT INTO journal_cells(id, user_id, period, subject_key, subject_name, kind, number, grade)
    VALUES ('legacy:1', 1, '2026-2027:1', 'x', 'X', 'lab', 1, 4.5)""")
conn.close()
PY

(cd backend && go build -o "$work/migrate" ./cmd/migrate)
migrate() { DATABASE_URL="$(with_database "$1")" "$work/migrate" "$2"; }
# Нову колонку catalog_subjects.is_archived прибираємо з порівняння: решта рядка має лишитися тією самою.
dump_data() {
  pg_dump "$(with_database "$legacy")" --data-only --inserts --exclude-table='goose_db_version*' | grep '^INSERT' |
    sed -E '/^INSERT INTO public.catalog_subjects /s/, false\);$/);/' | sort
}
dump_schema() { pg_dump "$(with_database "$1")" --schema-only --no-owner | grep -Ev '^(--|\\|$)'; }
# Порядок колонок залежить від віку бази й на роботу не впливає, тому рядки сортуються.
normalize() { sed 's/,$//' | sort; }

dump_data > "$work/before"
migrate "$legacy" verify > "$work/report"
migrate "$legacy" up > /dev/null
migrate "$legacy" up > /dev/null
dump_data > "$work/after"
diff -u "$work/before" "$work/after" || { echo "Migration changed existing rows" >&2; exit 1; }

migrate "$fresh" up > /dev/null
diff -u <(dump_schema "$legacy" | normalize) <(dump_schema "$fresh" | normalize) || { echo "Schemas differ" >&2; exit 1; }

# Стара версія має запускатися на перенесеній базі: це умова відкату.
DATABASE_URL="" python3 -c 'import sys; from queue_bot.storage import database; from queue_bot.services import queues
conn = database.connect(sys.argv[1]); assert queues.get_user_position(conn, 101, 1) == 3; conn.close()' "$(with_database "$legacy")"
echo "OK: $(wc -l < "$work/before") rows kept, schemas match, the Python version still works"
