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
