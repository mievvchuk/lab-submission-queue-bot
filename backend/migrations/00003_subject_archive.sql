-- +goose Up
-- Архівний предмет: нових черг немає, історія та оцінки лишаються. Попередня версія цієї колонки не помічає.
ALTER TABLE catalog_subjects ADD COLUMN IF NOT EXISTS is_archived BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE catalog_subjects DROP COLUMN is_archived;
