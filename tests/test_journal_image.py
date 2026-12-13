from io import BytesIO

from PIL import Image

from queue_bot.services import journal_image
from queue_bot.services.journal_layout import layout


def test_export_preserves_zero_missing_cells_history_and_pagination():
    title = "Тестовий модуль Дзета"
    subject = {"name": title, **layout(title)}
    records = [
        {"kind": "lab", "number": 1, "part": 1, "grade": 0.0},
        {"kind": "lab", "number": 51, "part": 1, "grade": 4.375},
        {"kind": "lab", "number": 99, "part": 2, "grade": 5},
    ]
    rows = journal_image._journal_rows(subject, records)
    assert (1, "ЛР 1", (0.0,)) in rows
    assert (1, "Тест 1", (4.375,)) in rows
    assert (None, "ЛР 99 (раніше)", (None, 5)) in rows
    assert (1, "ЛР 2", (None,)) in rows
    images = journal_image.render_journal(subject, {"name": "Тестовий Студент"}, "2026-2027:1", records, {})
    assert len(images) == 2
    for content in images:
        with Image.open(BytesIO(content)) as image:
            assert image.format == "PNG" and image.width == 960
            image.verify()


def test_coursework_image_has_only_one_grade_row_and_kpz_can_show_it_in_second_attestation():
    title = "Курсова робота з ТЕХ"
    course = {"name": title, **layout(title)}
    records = [
        {"kind": "lab", "number": 1, "part": 1, "grade": 4.5},
        {"kind": "attestation", "number": 1, "part": 1, "grade": 5},
    ]
    assert journal_image._journal_rows(course, records) == [(None, "Курсова робота", (4.5,))]
    kpz = {"name": "ТЕХ", **layout("ТЕХ")}
    assert journal_image._journal_rows(kpz, [], records)[-1] == (2, "Курсова робота", (4.5,))
    content, = journal_image.render_journal(course, {"name": "Студент"}, "2026-2027:1", records, {})
    with Image.open(BytesIO(content)) as image:
        assert image.width == 960 and image.height < 300
        assert image.getpixel((0, 0)) == (255, 255, 255)


def test_overview_images_paginate_large_reports_and_preserve_privacy():
    from queue_bot.services import journal_overview_image as report

    subject = {"key": "subject", "name": "Філософія", "labs": [
        {"attestation": 1, "number": n, "title": f"Робота {n}", "parts": 1} for n in range(1, 81)
    ]}
    records = [{"user_id": 1, "subject_key": "subject", "kind": "lab",
                "number": n, "part": 1, "grade": 0 if n == 1 else 4.25}
               for n in range(1, 81)]
    records.append({**records[0], "user_id": 2, "grade": 5})
    sections = report.personal_sections(
        [subject, {**subject, "key": "empty", "name": "Предмет без оцінок"}], records, 1,
    )
    assert sections[0][1][0] == (1, "Робота 1", (0,))
    assert len(sections[0][1]) == 80 and sections[1][1] == []
    for index, page in enumerate(report._personal_pages(sections), 1):
        assert page[0][0] is True and page[1][0] is False
        assert (page[0][1][1].endswith("(продовження)")) == (index > 1)
    images = report.render_personal("Тестовий студент", "2026-2027:1", sections)
    assert len(images) == 3
    subjects = [subject, *[{**subject, "key": f"s{n}", "name": f"Довга назва предмета номер {n}"}
                          for n in range(9)]]
    students = [{"id": i, "name": f"Студент {i}"} for i in range(51)]
    averages = {"0": {"subject": {
        "1": {"average": 0}, "2": {"average": 4.25}, "all": {"average": 2},
    }}}
    names, first = report.group_attestation_table(subjects, students, averages, attestation=1)
    names_again, second = report.group_attestation_table(subjects, students, averages, attestation=2)
    assert names[0] == "Філософія" and names_again == names and len(first) == len(second) == 51
    assert first[0][1][0] == 0 and second[0][1][0] == 4
    assert first[1][1][0] is None and second[1][1][0] is None
    first_pages = report.render_group("2026-2027:1", names, first, attestation=1)
    second_pages = report.render_group("2026-2027:1", names, second, attestation=2)
    assert len(first_pages) == len(second_pages) == 6
    group = first_pages + second_pages
    for content in images + group:
        with Image.open(BytesIO(content)) as image:
            assert image.format == "PNG" and image.width + image.height < 10000
            image.verify()
