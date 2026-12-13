import io
from datetime import datetime
from zoneinfo import ZoneInfo

from PIL import Image, ImageDraw, ImageFont

from queue_bot import config
# Сучасна темна палітра дашборду (Slate / Indigo / Emerald / Amber / Rose)
BG_COLOR = (15, 23, 42)          # #0f172a
CARD_BG = (30, 41, 59)           # #1e293b
CARD_BORDER = (51, 65, 85)       # #334155
TEXT_PRIMARY = (248, 250, 252)   # #f8fafc
TEXT_SECONDARY = (148, 163, 184) # #94a3b8
PALETTE = [
    (56, 189, 248),   # Sky Blue #38bdf8
    (16, 185, 129),   # Emerald #10b981
    (245, 158, 11),   # Amber #f59e0b
    (168, 85, 247),   # Purple #a855f7
    (244, 63, 94),    # Rose #f43f5e
    (99, 102, 241),   # Indigo #6366f1
    (20, 184, 166),   # Teal #14b8a6
    (236, 72, 153),   # Pink #ec4899
    (132, 204, 22),   # Lime #84cc16
    (251, 146, 60),   # Orange #fb923c
]

_REGULAR_FONTS = [
    "segoeui.ttf",
    "arial.ttf",
    "calibri.ttf",
    "C:/Windows/Fonts/segoeui.ttf",
    "C:/Windows/Fonts/arial.ttf",
    "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
    "/usr/share/fonts/TTF/DejaVuSans.ttf",
    "/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
    "/usr/share/fonts/truetype/freefont/FreeSans.ttf",
]

_BOLD_FONTS = [
    "segoeuib.ttf",
    "arialbd.ttf",
    "calibrib.ttf",
    "C:/Windows/Fonts/segoeuib.ttf",
    "C:/Windows/Fonts/arialbd.ttf",
    "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
    "/usr/share/fonts/TTF/DejaVuSans-Bold.ttf",
    "/usr/share/fonts/truetype/liberation/LiberationSans-Bold.ttf",
    "/usr/share/fonts/truetype/freefont/FreeSansBold.ttf",
]


def _get_font(size: int, bold: bool = False) -> ImageFont.FreeTypeFont | ImageFont.ImageFont:
    candidates = _BOLD_FONTS if bold else _REGULAR_FONTS
    for path in candidates:
        try:
            return ImageFont.truetype(path, size)
        except Exception:
            continue
    for path in _REGULAR_FONTS:
        try:
            return ImageFont.truetype(path, size)
        except Exception:
            continue
    return ImageFont.load_default()


def _truncate(text: str, max_len: int) -> str:
    text = str(text or "").strip()
    if len(text) <= max_len:
        return text
    return text[: max_len - 1] + "…"


def _now_label() -> str:
    try:
        return datetime.now(ZoneInfo(config.TIMEZONE)).strftime("%d.%m.%Y %H:%M")
    except Exception:
        return datetime.now().strftime("%d.%m.%Y %H:%M")


def _draw_card(draw: ImageDraw.ImageDraw, box: tuple[int, int, int, int], radius: int = 24):
    draw.rounded_rectangle(box, radius=radius, fill=CARD_BG, outline=CARD_BORDER, width=2)


def _draw_donut(
    draw: ImageDraw.ImageDraw,
    cx: int,
    cy: int,
    outer_r: int,
    inner_r: int,
    segments: list[tuple[str, int, tuple[int, int, int]]],
    center_title: str,
    center_subtitle: str,
):
    """Малює кільцеву діаграму (Donut Chart) із центральним підписом."""
    total = sum(max(0, val) for _, val, _ in segments)
    bbox = (cx - outer_r, cy - outer_r, cx + outer_r, cy + outer_r)

    if total <= 0:
        draw.ellipse(bbox, fill=(51, 65, 85))
    else:
        start_angle = -90.0
        non_zero = [(label, val, col) for label, val, col in segments if val > 0]
        if len(non_zero) == 1:
            draw.ellipse(bbox, fill=non_zero[0][2])
        else:
            for _, val, color in non_zero:
                sweep = (val / total) * 360.0
                end_angle = start_angle + sweep
                draw.pieslice(bbox, start=start_angle, end=end_angle, fill=color, outline=CARD_BG, width=4)
                start_angle = end_angle

    inner_box = (cx - inner_r, cy - inner_r, cx + inner_r, cy + inner_r)
    draw.ellipse(inner_box, fill=CARD_BG)

    f_big = _get_font(42, bold=True)
    f_sub = _get_font(22, bold=False)
    draw.text((cx, cy - 12), center_title, font=f_big, fill=TEXT_PRIMARY, anchor="mm")
    draw.text((cx, cy + 26), center_subtitle, font=f_sub, fill=TEXT_SECONDARY, anchor="mm")


def _finalize_image(img: Image.Image, target_w: int, target_h: int) -> bytes:
    """Зменшує 2x-полотно з антиаліасингом LANCZOS та експортує у PNG."""
    smooth = img.resize((target_w, target_h), Image.Resampling.LANCZOS)
    buf = io.BytesIO()
    smooth.save(buf, format="PNG", optimize=True)
    return buf.getvalue()


def generate_poll_results_chart_png(poll_data: dict) -> bytes:
    W, H = 1800, 1000
    img = Image.new("RGB", (W, H), BG_COLOR)
    draw = ImageDraw.Draw(img)

    poll = poll_data["poll"]
    options = poll_data["options"]
    total_voters = poll_data["total_voters"]

    f_title = _get_font(42, bold=True)
    f_sub = _get_font(25, bold=False)
    f_sec = _get_font(32, bold=True)
    f_opt = _get_font(25, bold=False)
    f_val = _get_font(26, bold=True)

    q_title = _truncate(poll["question"], 55)
    status_str = "Завершено" if poll["status"] == "closed" else "Активне опитування"
    anon_str = "Анонімне" if bool(poll["is_anonymous"]) else "Публічне"

    draw.text((60, 42), f"Опитування #{poll['id']}: {q_title}", font=f_title, fill=TEXT_PRIMARY)
    draw.text((60, 102), f"{status_str}  •  {anon_str}  •  Проголосувало: {total_voters}  •  {_now_label()}", font=f_sub, fill=TEXT_SECONDARY)

    # Ліва картка: Кругова / Кільцева діаграма часток голосів
    _draw_card(draw, (60, 165, 720, 940))
    draw.text((100, 205), "Частка голосів (Кругова)", font=f_sec, fill=TEXT_PRIMARY)

    segs = [
        (_truncate(opt["text"], 18), opt["count"], PALETTE[i % len(PALETTE)])
        for i, opt in enumerate(options)
    ]
    _draw_donut(
        draw,
        cx=390,
        cy=520,
        outer_r=200,
        inner_r=105,
        segments=segs,
        center_title=str(total_voters),
        center_subtitle="голосів",
    )

    # Права картка: Смугова діаграма варіантів
    _draw_card(draw, (760, 165, 1740, 940))
    draw.text((805, 205), "Розподіл за варіантами відповіді", font=f_sec, fill=TEXT_PRIMARY)

    oy = 280
    row_step = min(72, int(620 / max(1, len(options))))
    for i, opt in enumerate(options[:10]):
        col = PALETTE[i % len(PALETTE)]
        pct = opt["percent"]
        cnt = opt["count"]

        draw.rounded_rectangle((805, oy + 6, 833, oy + 34), radius=6, fill=col)
        draw.text((850, oy + 20), f"{i + 1}. {_truncate(opt['text'], 24)}", font=f_opt, fill=TEXT_PRIMARY, anchor="lm")

        bx = 1280
        bw_max = 310
        draw.rounded_rectangle((bx, oy + 4, bx + bw_max, oy + 36), radius=10, fill=(15, 23, 42))
        if pct > 0:
            fw = max(18, int((pct / 100) * bw_max))
            draw.rounded_rectangle((bx, oy + 4, bx + fw, oy + 36), radius=10, fill=col)

        draw.text((bx + bw_max + 20, oy + 20), f"{pct}% ({cnt})", font=f_val, fill=TEXT_PRIMARY, anchor="lm")
        oy += row_step

    return _finalize_image(img, 900, 500)
