"""Private Telegram reports with distinct personal and group columns."""

from collections import defaultdict
from io import BytesIO
from itertools import groupby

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


def group_attestation_table(subjects, students, averages, *, attestation):
    """Project exactly one rounded attestation mark per student and subject."""
    key = str(attestation)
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
            cells.append(attestation_grade(detail.get(key, {})))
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


# Personal-only palette. Group reports deliberately retain the plain table.
_PIXEL_BG = "#211431"
_PIXEL_FRAME = "#a56ef1"
_PIXEL_SURFACE = "#332449"
_PIXEL_LINE = "#634c82"
_PIXEL_TEXT = "#fff2dd"
_PIXEL_MUTED = "#d1bde8"
_PIXEL_ACCENTS = ("#ffd082", "#93f7d6", "#b9a6ff", "#ffb4d4")
_PIXEL_ICONS = (
    (".##..##.", "#..##..#", "#...#..#", "#...#..#", "###.####", "...##..."),
    ("..#..#..", ".#....#.", "#..##..#", ".#....#.", "..#..#..", "########"),
    (".######.", "##....##", ".######.", "##....##", ".######.", "........"),
    ("..###...", "..#.#...", "..###...", "...#....", "#######.", "#.....#."),
)
_PIXEL_ROW_H = 38
_PIXEL_GRADES = 5


def _personal_pages(sections):
    pages, page = [], []
    for name, rows in sections:
        if len(page) + 2 > _PERSONAL_ROWS:
            pages.append(page)
            page = []
        page.append((True, (None, name, ())))
        for attestation, title, values in rows or [(None, "Оцінок ще немає", ())]:
            for start in range(0, len(values) or 1, _PIXEL_GRADES):
                if len(page) == _PERSONAL_ROWS:
                    pages.append(page)
                    page = [(True, (None, name + " (продовження)", ()))]
                label = title if not start else f"{title} · {start + 1}–{min(start + _PIXEL_GRADES, len(values))}"
                page.append((False, (attestation, label, values[start:start + _PIXEL_GRADES])))
    return pages + ([page] if page else [])


def _pixel_block(draw, box, fill, step=7):
    x, y, right, bottom = box
    draw.polygon(((x + step, y), (right - step, y), (right - step, y + step),
                  (right, y + step), (right, bottom - step), (right - step, bottom - step),
                  (right - step, bottom), (x + step, bottom), (x + step, bottom - step),
                  (x, bottom - step), (x, y + step), (x + step, y + step)), fill=fill)


def _pixel_cards(lines):
    """Keep the original subject and row order within each attestation."""
    def section_key(item):
        return item[0]

    heading = None
    for is_heading, group in groupby(lines, key=section_key):
        if is_heading:
            heading = next(group)[1][1]
            continue

        first, second, other = [], [], []
        for _, (attestation, title, grades) in group:
            if grades:
                (first if attestation == 1 else second if attestation == 2 else other).append((title, grades))
        yield heading, first, second, other


def _pixel_grade(draw, xy, grade, font, chip_w):
    label = _label(grade)
    if draw.textlength(label, font=font) > chip_w - 5:
        size = font.size
        while size > 9 and draw.textlength(label, font=font) > chip_w - 5:
            size -= 1
            font = _fonts(size)[0]
    draw.text(xy, label, font=font, fill=_PIXEL_TEXT if grade is not None else _PIXEL_MUTED, anchor="mm")


def _pixel_rows(draw, x, y, width, rows, body, score):
    for offset, (title, grades) in enumerate(rows):
        top = y + offset * _PIXEL_ROW_H
        chip_w, gap = 46, 5
        start = x + width - len(grades) * (chip_w + gap) + gap
        draw.text((x, top + 6), _shorten(draw, title, body, start - x - 10), font=body, fill=_PIXEL_TEXT)
        for i, value in enumerate(grades):
            left = start + i * (chip_w + gap)
            draw.rectangle((left, top + 2, left + chip_w, top + 31), fill="#45345f")
            _pixel_grade(draw, (left + chip_w // 2, top + 17), value, score, chip_w)


def render_personal(student, period, sections, summaries=None):
    """Render the existing private gradebook as pixel-art cards, not a flat grid."""
    summaries = summaries or {}
    raw_pages = _personal_pages(sections)
    pages = [list(_pixel_cards(page)) for page in raw_pages] or [[]]
    hero, subject, small, body, score = _fonts(58, 32, 20, 19, 21)
    year, semester = period.split(":")
    left, right, top = 54, _PERSONAL_WIDTH - 54, 176
    images = []
    for page_number, cards in enumerate(pages, 1):
        def card_height(card):
            name, first, second, other = card
            detail = summaries.get(name.removesuffix(" (продовження)"), {})
            has_attestations = bool(first or second or "1" in detail or "2" in detail)
            height = 72
            if has_attestations:
                height += 39 + _PIXEL_ROW_H * max(len(first), len(second), 1)
            if other:
                height += (26 if has_attestations else 0) + _PIXEL_ROW_H * len(other)
            if not has_attestations and not other:
                height += 32
            return height + 12

        bottom = top + sum(card_height(card) + 14 for card in cards) if cards else top + 88
        image = Image.new("RGB", (_PERSONAL_WIDTH, bottom + 77), "#171025")
        draw = ImageDraw.Draw(image)
        _pixel_block(draw, (13, 13, _PERSONAL_WIDTH - 14, image.height - 14), _PIXEL_FRAME, 14)
        _pixel_block(draw, (20, 20, _PERSONAL_WIDTH - 21, image.height - 21), _PIXEL_BG, 11)
        draw.text((left, 34), "ПІКСА / 8-БІТНИЙ ЖУРНАЛ", font=small, fill=_PIXEL_ACCENTS[2])
        draw.text((left + 3, 63), "Мої оцінки", font=hero, fill="#9664d0", stroke_width=1)
        draw.text((left, 60), "Мої оцінки", font=hero, fill=_PIXEL_TEXT, stroke_width=1)
        subtitle = f"{student} · {year} · семестр {semester}"
        draw.text((left, 133), _shorten(draw, subtitle, small, right - left), font=small, fill=_PIXEL_MUTED)
        draw.line((left, 162, right, 162), fill=_PIXEL_LINE, width=2)
        for (x, y, length) in ((846, 79, 15), (890, 55, 8), (886, 109, 6)):
            draw.rectangle((x - length, y - 3, x + length, y + 3), fill=_PIXEL_ACCENTS[0])
            draw.rectangle((x - 3, y - length, x + 3, y + length), fill=_PIXEL_ACCENTS[0])
        y = top
        if not cards:
            draw.text((left, y + 20), "Предметів поки немає", font=subject, fill=_PIXEL_MUTED)
        for card in cards:
            name, first, second, other = card
            base_name = name.removesuffix(" (продовження)")
            detail = summaries.get(base_name, {})
            has_attestations = bool(first or second or "1" in detail or "2" in detail)
            key = base_name.casefold()
            icon = next((i for i, part in enumerate(("філос", "констру", "бази", "мереж"))
                         if part in key), sum(map(ord, key)) % len(_PIXEL_ICONS))
            accent = _PIXEL_ACCENTS[icon]
            height = card_height(card)
            _pixel_block(draw, (left + 4, y + 5, right + 4, y + height + 5), "#100c1b")
            _pixel_block(draw, (left, y, right, y + height), _PIXEL_LINE)
            _pixel_block(draw, (left + 2, y + 2, right - 2, y + height - 2), _PIXEL_SURFACE)
            draw.rectangle((left + 13, y + 13, left + 65, y + 61), fill=_PIXEL_BG)
            for j, pixels in enumerate(_PIXEL_ICONS[icon]):
                for i, pixel in enumerate(pixels):
                    if pixel == "#":
                        x, py = left + 19 + i * 5, y + 22 + j * 5
                        draw.rectangle((x, py, x + 4, py + 4), fill=accent)
            draw.text((left + 81, y + 15), _shorten(draw, name, subject, right - left - 99),
                      font=subject, fill=_PIXEL_TEXT, stroke_width=1)
            draw.line((left + 15, y + 65, right - 15, y + 65), fill=_PIXEL_LINE)
            current = y + 72
            if has_attestations:
                middle = (left + right) // 2
                span = (right - left) // 2 - 29
                draw.line((middle, current + 2, middle, current + 35 + _PIXEL_ROW_H * max(len(first), len(second), 1)),
                          fill=_PIXEL_LINE)
                for n, (x, rows) in enumerate(((left + 16, first), (middle + 13, second)), 1):
                    mark = attestation_grade(detail.get(str(n), {}))
                    _pixel_block(draw, (x, current, x + 118, current + 31), accent, 4)
                    draw.text((x + 59, current + 15), f"А{n}  {_label(mark)}",
                              font=score, fill=_PIXEL_BG, anchor="mm")
                    if rows:
                        _pixel_rows(draw, x, current + 36, span, rows, body, score)
                    else:
                        draw.text((x, current + 43), "Ще немає оцінок", font=body, fill=_PIXEL_MUTED)
                current += 39 + _PIXEL_ROW_H * max(len(first), len(second), 1)
            if other:
                if has_attestations:
                    draw.text((left + 16, current), "Інші записи", font=small, fill=_PIXEL_MUTED)
                    current += 26
                _pixel_rows(draw, left + 16, current, right - left - 32, other, body, score)
            elif not has_attestations:
                draw.text((left + 16, current + 3), "Ще немає оцінок", font=body, fill=_PIXEL_MUTED)
            y += height + 14
        draw.line((left, bottom + 7, right, bottom + 7), fill=_PIXEL_LINE)
        draw.text((left, bottom + 21), "А1 / А2 = атестації", font=small, fill=_PIXEL_MUTED)
        if len(pages) > 1:
            draw.text((right, bottom + 20), f"{page_number} / {len(pages)}", font=small, fill=_PIXEL_MUTED, anchor="ra")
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


def render_group(period, subjects, rows, *, attestation):
    big, label, body, score = _fonts(30, 17, 19, 20)
    pages = [(c, subjects[c:c + _GROUP_SUBJECTS], rows[r:r + _GROUP_STUDENTS])
             for c in range(0, len(subjects) or 1, _GROUP_SUBJECTS)
             for r in range(0, len(rows) or 1, _GROUP_STUDENTS)]
    images = []
    name_width, col_width, header_h, row_h = 298, 164, 72, 40
    for page, (start, columns, students) in enumerate(pages, 1):
        left = _PAD
        data_left = left + name_width
        right = data_left + col_width * max(1, len(columns))
        bottom = _TOP + header_h + row_h * max(1, len(students))
        width = right + _PAD
        image = Image.new("RGB", (width, bottom + 38), "white")
        draw = ImageDraw.Draw(image)
        _heading(draw, f"Атестація {attestation}", "Журнал групи", period, (big, label), width)
        draw.rectangle((left, _TOP, right, _TOP + header_h), fill=_HEADER)
        draw.text((left + 12, _TOP + 24), "Студент", font=body, fill=_INK)
        for i, subject in enumerate(columns):
            x = data_left + i * col_width
            center = x + col_width // 2
            for line, text in enumerate(_header_lines(draw, subject, label, col_width - 14)):
                draw.text((center, _TOP + 7 + 19 * line), text, font=label, fill=_INK, anchor="ma")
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
                for i, value in enumerate(cells[start:start + len(columns)]):
                    x = data_left + i * col_width + col_width // 2
                    draw.text((x, y + row_h // 2), _label(value), font=score,
                              fill=_INK if value is not None else _MUTED, anchor="mm")
            for i in range(len(columns) + 1):
                x = data_left + i * col_width
                draw.line((x, _TOP, x, bottom), fill=_GRID)
        if len(pages) > 1:
            draw.text((right, bottom + 10), f"{page} / {len(pages)}", font=label, fill=_MUTED, anchor="ra")
        images.append(_png(image))
    return images
