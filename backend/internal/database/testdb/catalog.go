package testdb

import (
	"testing"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
)

// Вигаданий каталог. Предмет 1 має лабораторні, 2 поділено на підгрупи, 3 — без переліку робіт.
const catalogSQL = `
INSERT INTO catalog_subjects (id, name, ordinal) VALUES
	(1, 'Тестовий модуль Альфа', 0), (2, 'Тестовий модуль Бета', 1),
	(3, 'Тестовий модуль Гама', 2), (7, 'Курсова робота з ТЕХ', 3);
INSERT INTO catalog_teachers (id, name) VALUES
	(1, 'Макетний В.С.'), (2, 'Умовний Є.С.'), (3, 'Тестовий С.В.'), (4, 'Зразковий Д.С.');
INSERT INTO catalog_assignments (subject_id, teacher_id, ordinal) VALUES
	(1, 1, 0), (1, 4, 1), (2, 2, 0), (2, 3, 1), (3, 4, 0), (7, 1, 0);
INSERT INTO catalog_labs (subject_id, number, title, min_minutes, max_minutes) VALUES
	(1, 1, 'Вступ', NULL, 40), (1, 2, NULL, NULL, 40), (1, 3, NULL, NULL, 40),
	(2, 1, NULL, 10, 15), (2, 2, NULL, 10, 15);
INSERT INTO catalog_subgroups (subject_id, teacher_id, subgroup) VALUES (2, 2, 1), (2, 3, 2);
INSERT INTO catalog_layouts (label, first_count, optional_part, tests, first_tests, title) VALUES
	('Тестовий модуль Альфа', 2, NULL, NULL, NULL, NULL),
	('Тестовий модуль Бета', 1, 1, 2, 1, NULL),
	('Тестовий модуль Тета', 2, NULL, NULL, NULL, 'Норматив');
INSERT INTO catalog_parts (label, number, parts) VALUES
	('Тестовий модуль Альфа', 1, 1), ('Тестовий модуль Альфа', 2, 1), ('Тестовий модуль Альфа', 3, 1),
	('Тестовий модуль Бета', 1, 3), ('Тестовий модуль Бета', 2, 3),
	('Тестовий модуль Тета', 1, 1), ('Тестовий модуль Тета', 2, 1), ('Тестовий модуль Тета', 3, 1);
INSERT INTO catalog_coursework (label, parent_label) VALUES ('Курсова робота з ТЕХ', 'Тестовий модуль Альфа');
INSERT INTO catalog_mappings (kind, source, target, ordinal) VALUES
	('aliases', 'тма', 'тестовиймодульальфа', 0), ('short', 'тестовиймодульальфа', 'ТМА', 1),
	('extra', '0', 'Тестовий модуль Тета', 2), ('shortcuts', 'фв', 'Тестовий модуль Тета', 3),
	('subjects', 'тмб', 'Тестовий модуль Бета', 4), ('teachers', 'макетн', 'Макетний В.С.', 5);
`

// SeedCatalog додає вигадані предмети, викладачів і лабораторні.
func SeedCatalog(t testing.TB, base *database.DB) {
	t.Helper()
	if _, err := base.Pool.Exec(t.Context(), catalogSQL); err != nil {
		t.Fatalf("seed the catalog: %v", err)
	}
}
