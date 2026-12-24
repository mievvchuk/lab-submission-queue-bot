-- name: ListLessons :many
SELECT * FROM schedule_lessons ORDER BY pair, position;

-- name: ListLessonTeachers :many
SELECT * FROM schedule_teachers ORDER BY lesson_id, position;

-- name: ListReplacements :many
SELECT * FROM replacements WHERE group_name = $1 AND date BETWEEN sqlc.arg(first)::text AND sqlc.arg(last)::text AND NOT is_archived
ORDER BY date, lesson_number, id;

-- name: ListWorkingSaturdays :many
SELECT * FROM working_saturdays WHERE date BETWEEN sqlc.arg(first)::text AND sqlc.arg(last)::text;

-- name: ListFinishedSubjects :many
SELECT subject_key, completed_at::bigint AS completed_at FROM subject_pair_plans WHERE completed_at IS NOT NULL;

-- name: ListLessonSubjects :many
SELECT DISTINCT subject FROM schedule_lessons ORDER BY subject;

-- name: LockTimetable :exec
-- Зміни розкладу виконуються по черзі. Python блокує цей самий рядок і за ним знає, що розклад уже в базі.
INSERT INTO bot_state (key, value) VALUES ('base_schedule_imported', '1')
ON CONFLICT (key) DO UPDATE SET value = bot_state.value;

-- name: DeleteLessons :exec
DELETE FROM schedule_lessons WHERE day_key = $1 AND week_type = $2 AND pair = $3;

-- name: InsertLesson :one
INSERT INTO schedule_lessons (day_key, week_type, pair, position, subject, teacher, room, lessons, start_time, end_time, note)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id;

-- name: InsertLessonTeacher :exec
INSERT INTO schedule_teachers (lesson_id, position, name, room) VALUES ($1, $2, $3, $4);

-- name: ArchiveReplacements :exec
UPDATE replacements SET is_archived = TRUE WHERE group_name = $1 AND date = $2 AND NOT is_archived;

-- name: SaveReplacement :exec
INSERT INTO replacements (date, group_name, lesson_number, old_subject, new_subject, teacher, room, source_note, exam_time, is_archived)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, FALSE)
ON CONFLICT (date, group_name, lesson_number, new_subject) DO UPDATE
SET old_subject = excluded.old_subject, teacher = excluded.teacher, room = excluded.room,
    source_note = excluded.source_note, exam_time = excluded.exam_time, is_archived = FALSE;

-- name: SaveWorkingSaturday :exec
INSERT INTO working_saturdays (date, replaces_day, week_type, pairs_count, description) VALUES ($1, $2, $3, $4, '')
ON CONFLICT (date) DO UPDATE
SET replaces_day = excluded.replaces_day, week_type = excluded.week_type, pairs_count = excluded.pairs_count;

-- name: DeleteWorkingSaturday :execrows
DELETE FROM working_saturdays WHERE date = $1;
