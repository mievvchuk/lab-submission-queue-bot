package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Report порівнюють до й після міграції: кількість рядків і порушення зв'язків.
type Report struct {
	Rows     map[string]int64 `json:"rows"`
	Problems map[string]int64 `json:"problems"`
}

// Перевірки зв'язків, які схема не гарантує зовнішніми ключами.
var integrityChecks = map[string]string{
	"queue_sessions without subject": `SELECT count(*) FROM queue_sessions s WHERE s.status <> 'archived'
		AND NOT EXISTS (SELECT 1 FROM catalog_subjects c WHERE c.id = s.subject_id)`,
	"active entries without position": `SELECT count(*) FROM queue_entries WHERE status = 'active' AND position IS NULL`,
	"active entries in archived queues": `SELECT count(*) FROM queue_entries e JOIN queue_sessions s ON s.id = e.session_id
		WHERE e.status = 'active' AND s.status = 'archived'`,
	"positions with gaps": `SELECT count(*) FROM (SELECT session_id FROM queue_entries WHERE status = 'active'
		GROUP BY session_id HAVING max(position) <> count(*)) AS broken`,
	"grades outside the scale": `SELECT count(*) FROM journal_cells WHERE grade < 0 OR grade > 5`,
	"administrators without account": `SELECT count(*) FROM admins a WHERE NOT EXISTS
		(SELECT 1 FROM users u WHERE u.telegram_id = a.telegram_id)`,
}

func (d *DB) Verify(ctx context.Context) (Report, error) {
	report := Report{Rows: map[string]int64{}, Problems: map[string]int64{}}
	err := pgx.BeginTxFunc(ctx, d.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT table_name::text FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' ORDER BY table_name`)
		if err != nil {
			return err
		}
		tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, table := range tables {
			query := "SELECT count(*) FROM " + pgx.Identifier{table}.Sanitize()
			if err := scanCount(ctx, tx, query, table, report.Rows); err != nil {
				return err
			}
		}
		for name, query := range integrityChecks {
			if err := scanCount(ctx, tx, query, name, report.Problems); err != nil {
				return err
			}
		}
		return nil
	})
	return report, err
}

func scanCount(ctx context.Context, tx pgx.Tx, query, name string, target map[string]int64) error {
	var count int64
	if err := tx.QueryRow(ctx, query).Scan(&count); err != nil {
		return fmt.Errorf("check %s: %w", name, err)
	}
	target[name] = count
	return nil
}
