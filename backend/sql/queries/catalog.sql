-- name: ListSubjectTeachers :many
SELECT s.id AS subject_id, s.name AS subject, t.id AS teacher_id, t.name AS teacher
FROM catalog_subjects s JOIN catalog_assignments a ON a.subject_id = s.id
JOIN catalog_teachers t ON t.id = a.teacher_id ORDER BY s.ordinal, a.ordinal;

-- name: ListLabs :many
SELECT * FROM catalog_labs ORDER BY subject_id, number;

-- name: ListMappings :many
SELECT * FROM catalog_mappings ORDER BY ordinal;

-- name: ListSubgroupRules :many
SELECT * FROM catalog_subgroups;

-- name: ListLayouts :many
SELECT * FROM catalog_layouts ORDER BY label;

-- name: ListLayoutParts :many
SELECT * FROM catalog_parts ORDER BY label, number;

-- name: ListCoursework :many
SELECT * FROM catalog_coursework;

-- name: GetPriorityWindow :one
SELECT starts, ends FROM catalog_priority_window WHERE id = 1;

-- name: ListPriorityExclusions :many
SELECT subject_id FROM catalog_priority_exclusions ORDER BY ordinal;

-- name: ListSupervisees :many
SELECT s.teacher_id, e.student FROM catalog_supervisors s JOIN catalog_supervisees e ON e.supervisor = s.ordinal
ORDER BY s.ordinal, e.ordinal;

-- name: LockCatalog :exec
LOCK TABLE catalog_subjects IN SHARE ROW EXCLUSIVE MODE;

-- name: InsertSubject :one
INSERT INTO catalog_subjects (id, name, ordinal)
SELECT COALESCE(MAX(id), 0) + 1, sqlc.arg(name)::text, COALESCE(MAX(ordinal), -1) + 1 FROM catalog_subjects RETURNING id;

-- name: InsertTeacher :one
INSERT INTO catalog_teachers (id, name)
SELECT COALESCE(MAX(id), 0) + 1, sqlc.arg(name)::text FROM catalog_teachers RETURNING id;

-- name: AssignTeacher :exec
INSERT INTO catalog_assignments (subject_id, teacher_id, ordinal)
SELECT sqlc.arg(subject_id)::int, sqlc.arg(teacher_id)::int, COALESCE(MAX(ordinal), -1) + 1
FROM catalog_assignments WHERE subject_id = sqlc.arg(subject_id)::int;

-- name: RenameSubject :exec
UPDATE catalog_subjects SET name = $2 WHERE id = $1;

-- name: SaveLab :exec
INSERT INTO catalog_labs (subject_id, number, title, min_minutes, max_minutes) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (subject_id, number) DO UPDATE
SET title = excluded.title, min_minutes = excluded.min_minutes, max_minutes = excluded.max_minutes;

-- name: DeleteLab :execrows
DELETE FROM catalog_labs WHERE subject_id = $1 AND number = $2;
