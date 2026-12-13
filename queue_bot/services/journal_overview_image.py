"""Private Telegram reports with distinct personal and group columns."""

from collections import defaultdict
from io import BytesIO

from PIL import Image, ImageDraw, ImageFont

from queue_bot.services.journal_image import _ASSETS, _journal_rows, _shorten
from queue_bot.services.journal_layout import attestation_grade
from queue_bot.services.lesson_scheduler import subject_name

_INK = "#18212e"
_MUTED = "#54657a"
_GRID = "#d6deea"
_HEADER = "#e9f2fc"
_ALT = "#f5f8fc"
_PAD = 24
_TOP = 114
_PERSONAL_WIDTH = 960
_PERSONAL_ROWS = 35
_GROUP_STUDENTS = 25
_GROUP_SUBJECTS = 8


def personal_sections(subjects, records, viewer_id):
    """Make a named section for every subject, without other users' records."""
    by_subject = defaultdict(list)
    for record in records:
        if record["user_id"] == viewer_id:
            by_subject[record["subject_key"]].append(record)
    return [
        (subject["name"], [row for row in _journal_rows(subject, by_subject[subject["key"]])
                           if any(grade is not None for grade in row[2])])
        for subject in subjects
    ]


def group_attestation_table(subjects, students, averages):
    """Project only the two attestation cells for each student and subject."""
    subjects = sorted(
        (item for item in subjects if not item.get("coursework_for")),
        key=lambda item: subject_name(item["name"]) != subject_name("Філософія"),
    )
    names = [item["name"] for item in subjects]
    rows = []
    for student in students:
        summaries = averages.get(str(student["id"]), {})
        cells = []
        for subject in subjects:
            detail = summaries.get(subject["key"], {})
            cells.append(tuple(attestation_grade(detail.get(str(n), {})) for n in (1, 2)))
        rows.append((student["name"], cells))
    return names, rows


def _label(grade):
    return "—" if grade is None else str(grade).removesuffix(".0").replace(".", ",")


def _fonts(*sizes):
    path = str(_ASSETS / "fonts" / "DejaVuSans.ttf")
    return tuple(ImageFont.truetype(path, size) for size in sizes)


def _png(image):
    buffer = BytesIO()
    image.save(buffer, format="PNG", optimize=True)
    return buffer.getvalue()


def _heading(draw, title, subtitle, period, fonts, width):
    big, small = fonts
    year, semester = period.split(":")
    draw.text((_PAD, 17), title, font=big, fill=_INK)
    draw.text((_PAD, 54), _shorten(draw, subtitle, small, width - 2 * _PAD), font=small, fill=_INK)
    draw.text((_PAD, 83), f"{year} · семестр {semester}", font=small, fill=_MUTED)


def _personal_pages(sections):
    pages, page = [], []
    for name, rows in sections:
        rows = rows or [(None, "Оцінок ще немає", ())]
        # Keep each heading with at least its first work. Repeat it after a page break.
        if len(page) + 2 > _PERSONAL_ROWS:
            pages.append(page)
            page = []
        page.append((True, (None, name, ())))
        for row in rows:
            if len(page) == _PERSONAL_ROWS:
                pages.append(page)
                page = [(True, (None, name + " (продовження)", ()))]
            page.append((False, row))
    return pages + ([page] if page else [])


def render_personal(student, period, sections):
    pages = _personal_pages(sections) or [[(False, (None, "Предметів поки немає", ()))]]
    big, small, body, score = _fonts(30, 18, 20, 22)
    images = []
    left, right, row_h, grade_step = _PAD, _PERSONAL_WIDTH - _PAD, 40, 96
    grade_start = right - 5 * grade_step
    for page, lines in enumerate(pages, 1):
        bottom = _TOP + row_h * (len(lines) + 1)
        image = Image.new("RGB", (_PERSONAL_WIDTH, bottom + 38), "white")
        draw = ImageDraw.Draw(image)
        _heading(draw, "Електронний журнал", student, period, (big, small), _PERSONAL_WIDTH)
        draw.rectangle((left, _TOP, right, _TOP + row_h), fill=_ALT)
        for x, label in ((left + 12, "Ат."), (left + 75, "Робота"), (grade_start + 12, "Оцінки")):
            draw.text((x, _TOP + 9), label, font=small, fill=_MUTED)
        for index, (heading, (attestation, title, values)) in enumerate(lines, 1):
            y = _TOP + index * row_h
            if heading:
                draw.rectangle((left, y, right, y + row_h), fill=_HEADER)
                draw.text((left + 12, y + 8), _shorten(draw, title, body, right - left - 24),
                          font=body, fill=_INK)
                continue
            draw.line((left, y, right, y), fill=_GRID)
            if attestation is not None:
                draw.text((left + 12, y + 9), str(attestation), font=small, fill=_MUTED)
            draw.text((left + 75, y + 8), _shorten(draw, title, body, grade_start - left - 90),
                      font=body, fill=_INK)
            for offset, value in enumerate(values):
                label = _label(value)
                x = grade_start + grade_step * offset + grade_step // 2
                p = (x, y + row_h // 2)
                if draw.textlength(label, font=score) <= grade_step - 10:
                    draw.text(p, label, font=score, fill=_INK if value is not None else _MUTED, anchor="mm")
                else:
                    text = "\n".join(label[i:i + 11] for i in range(0, len(label), 11))
                    draw.multiline_text(p, text, font=small, fill=_INK, anchor="mm", align="center", spacing=0)
        if len(pages) > 1:
            draw.text((right, bottom + 10), f"{page} / {len(pages)}", font=small, fill=_MUTED, anchor="ra")
        images.append(_png(image))
    return images


def _header_lines(draw, name, font, width):
    # Allow a line break at a hyphen without adding whitespace inside a word.
    parts = name.replace("-", "- ").split()
    lines, line = [], ""
    for part in parts:
        gap = "" if not line or line.endswith("-") else " "
        if line and draw.textlength(line + gap + part, font=font) > width:
            lines.append(line)
            line = ""
        line += ("" if not line or line.endswith("-") else " ") + part
    if line:
        lines.append(line)
    if len(lines) > 3:
        lines = lines[:2] + [" ".join(lines[2:])]
    return [_shorten(draw, line, font, width) for line in lines]


def render_group(period, subjects, rows):
    big, label, body, score = _fonts(30, 17, 19, 20)
    pages = [(c, subjects[c:c + _GROUP_SUBJECTS], rows[r:r + _GROUP_STUDENTS])
             for c in range(0, len(subjects) or 1, _GROUP_SUBJECTS)
             for r in range(0, len(rows) or 1, _GROUP_STUDENTS)]
    images = []
    name_width, col_width, header_h, row_h = 298, 164, 94, 40
    for page, (start, columns, students) in enumerate(pages, 1):
        left = _PAD
        data_left = left + name_width
        right = data_left + col_width * max(1, len(columns))
        bottom = _TOP + header_h + row_h * max(1, len(students))
        width = right + _PAD
        image = Image.new("RGB", (width, bottom + 38), "white")
        draw = ImageDraw.Draw(image)
        _heading(draw, "Журнал групи", "Лише атестаційні бали", period, (big, label), width)
        draw.rectangle((left, _TOP, right, _TOP + header_h), fill=_HEADER)
        draw.text((left + 12, _TOP + 33), "Студент", font=body, fill=_INK)
        for i, subject in enumerate(columns):
            x = data_left + i * col_width
            center = x + col_width // 2
            for line, text in enumerate(_header_lines(draw, subject, label, col_width - 14)):
                draw.text((center, _TOP + 7 + 19 * line), text, font=label, fill=_INK, anchor="ma")
            for j in (0, 1):
                draw.text((x + col_width * (2 * j + 1) // 4, _TOP + 69), f"Ат. {j + 1}",
                          font=label, fill=_MUTED, anchor="ma")
        if not columns or not students:
            draw.text((left + 12, _TOP + header_h + 8),
                      "Предметів поки немає" if not columns else "Студентів поки немає",
                      font=body, fill=_MUTED)
        else:
            for index, (student, cells) in enumerate(students):
                y = _TOP + header_h + index * row_h
                if index % 2 == 0:
                    draw.rectangle((left, y, right, y + row_h), fill=_ALT)
                draw.text((left + 12, y + 8), _shorten(draw, student, body, name_width - 24),
                          font=body, fill=_INK)
                for i, pair in enumerate(cells[start:start + len(columns)]):
                    for j, value in enumerate(pair):
                        x = data_left + i * col_width + col_width * (2 * j + 1) // 4
                        draw.text((x, y + row_h // 2), _label(value), font=score,
                                  fill=_INK if value is not None else _MUTED, anchor="mm")
            for i in range(len(columns) + 1):
                x = data_left + i * col_width
                draw.line((x, _TOP, x, bottom), fill=_GRID)
                if i < len(columns):
                    draw.line((x + col_width // 2, _TOP + 65, x + col_width // 2, bottom), fill=_GRID)
        if len(pages) > 1:
            draw.text((right, bottom + 10), f"{page} / {len(pages)}", font=label, fill=_MUTED, anchor="ra")
        images.append(_png(image))
    return images
