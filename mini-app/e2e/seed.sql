-- Вигадані предмети, викладачі та розклад.
INSERT INTO catalog_subjects (id, name, ordinal) VALUES (1, 'Основи веброзробки', 0), (2, 'Бази даних', 1), (3, 'Чисельні методи', 2);
INSERT INTO catalog_teachers (id, name) VALUES (1, 'Макетний В.С.'), (2, 'Умовний Є.С.'), (3, 'Зразковий Д.С.');
INSERT INTO catalog_assignments (subject_id, teacher_id, ordinal) VALUES (1, 1, 0), (2, 2, 0), (2, 3, 1), (3, 3, 0);
INSERT INTO catalog_labs (subject_id, number, title, max_minutes)
SELECT s, n, 'Тема ' || n, 20 FROM generate_series(1, 2) s, generate_series(1, 6) n;
INSERT INTO catalog_layouts (label, first_count) VALUES ('Основи веброзробки', 3), ('Бази даних', 3);
INSERT INTO catalog_parts (label, number, parts)
SELECT l, n, 1 FROM unnest(ARRAY['Основи веброзробки', 'Бази даних']) l, generate_series(1, 6) n;
INSERT INTO schedule_lessons (day_key, week_type, pair, position, subject, teacher, room, lessons, start_time, end_time, note)
SELECT d, w, p, 0, (ARRAY['Основи веброзробки', 'Бази даних', 'Чисельні методи'])[p], 'Макетний В.С.', '20' || p, 'Лр', (ARRAY['08:30', '10:05', '11:55'])[p], (ARRAY['09:50', '11:25', '13:15'])[p], ''
FROM unnest(ARRAY['monday', 'tuesday', 'wednesday', 'thursday', 'friday']) d, unnest(ARRAY['numerator', 'denominator']) w, generate_series(1, 3) p;
