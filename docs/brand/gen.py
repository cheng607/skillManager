#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""skillm mark —— 书脊（Spines / 0.2）

在架本数两套，靠环境变量切换：
  SHELF=5（默认，现行）  5 在架 12 / 7 / 13.5 / 8 / 11 + 1 倾出  外框 89×63  缝 2.4  可用下限 42px
  SHELF=3（备选）        3 在架 15 / 9 / 16  + 1 倾出           外框 67×63  缝 3–7  可用下限 33px
  SHELF=3 OUT=dist/_shelf3 python gen.py   → 只写备选目录，不动 web/

五条硬规则：
1. 书脊一律 R=1.2 的锐角（不是胶囊）。圆角一大就成 UI 控件，书是有纸口的。
2. 共基线 y=86；在架书脊宽窄不等（等宽即柱状图），缝等宽，节奏来自宽度差。
3. 只有最后一本倾出 14°，全标唯一变量。
4. 只有倾斜的那一本着色（朱红），其余全是墨。
5. ≤32px 换简版：两本在架 + 一本倾出，笔画加粗。
"""
import os, json, math

INK = "#16171A"
ACC = "#E23D1B"
PAPER = "#F4F1EA"
R = 1.2
WH = 100.0
BASELINE = 86.0

SHELF = int(os.environ.get("SHELF", "5"))

# (x, y, w, h, r) —— y + h 一律等于 BASELINE
if SHELF == 5:
    SPINES = [
        (12.0, 30.0, 12.0, 56.0, R),
        (26.4, 24.0,  7.0, 62.0, R),
        (35.8, 34.0, 13.5, 52.0, R),
        (51.7, 28.0,  8.0, 58.0, R),
        (62.1, 32.0, 11.0, 54.0, R),
    ]
    # 倾出本与第 5 本留 2.2 的缝——不能叠靠，一叠就黏成一块
    LEAN = dict(x=75.3, y=30.0, w=12.0, h=56.0, r=R, deg=14.0)
else:
    SPINES = [
        (14.0, 30.0, 15.0, 56.0, R),
        (32.0, 24.0,  9.0, 62.0, R),
        (45.0, 34.0, 16.0, 52.0, R),
    ]
    LEAN = dict(x=68.0, y=28.0, w=13.0, h=58.0, r=R, deg=14.0)

ICON_SPINES = [
    (12.0, 32.0, 20.0, 54.0, 1.5),
    (37.0, 24.0, 12.0, 62.0, 1.5),
]
ICON_LEAN = dict(x=57.0, y=28.0, w=16.0, h=58.0, r=1.5, deg=14.0)

WIDTHS = " / ".join(f"{s[2]:g}" for s in SPINES)


def bbox(spines, lean):
    xs, ys = [], []
    for (x, y, w, h, r) in spines:
        xs += [x, x + w]
        ys += [y, y + h]
    cx = lean["x"] + lean["w"] / 2
    cy = lean["y"] + lean["h"]
    t = math.radians(lean["deg"])
    for px, py in [(lean["x"], lean["y"]), (lean["x"] + lean["w"], lean["y"]),
                   (lean["x"], lean["y"] + lean["h"]), (lean["x"] + lean["w"], lean["y"] + lean["h"])]:
        dx, dy = px - cx, py - cy
        xs.append(cx + dx * math.cos(t) - dy * math.sin(t))
        ys.append(cy + dx * math.sin(t) + dy * math.cos(t))
    return min(xs), min(ys), max(xs), max(ys)


def center_offset(spines, lean):
    x0, y0, x1, y1 = bbox(spines, lean)
    return WH / 2 - (x0 + x1) / 2, WH / 2 - (y0 + y1) / 2


def rects(spines, lean, ink, acc, dx=0.0, dy=0.0):
    out = []
    for (x, y, w, h, r) in spines:
        out.append(f'<rect x="{x + dx:g}" y="{y + dy:g}" width="{w:g}" height="{h:g}" rx="{r:g}" fill="{ink}"/>')
    cx = lean["x"] + lean["w"] / 2 + dx
    cy = lean["y"] + lean["h"] + dy
    out.append(
        f'<rect x="{lean["x"] + dx:g}" y="{lean["y"] + dy:g}" width="{lean["w"]:g}" height="{lean["h"]:g}" '
        f'rx="{lean["r"]:g}" fill="{acc}" transform="rotate({lean["deg"]:g} {cx:g} {cy:g})"/>'
    )
    return "\n  ".join(out)


def svg(body, label="skillm"):
    return (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="100" height="100" '
        f'role="img" aria-label="{label}">\n  <title>{label}</title>\n  {body}\n</svg>\n'
    )


ROOT = os.path.dirname(os.path.abspath(__file__))
DIST = os.path.join(ROOT, "dist")
OUT = os.environ.get("OUT") or DIST
OUT = OUT if os.path.isabs(OUT) else os.path.join(ROOT, OUT)
os.makedirs(OUT, exist_ok=True)
FORMAL = os.path.abspath(OUT) == os.path.abspath(DIST)

DX, DY = center_offset(SPINES, LEAN)
IDX, IDY = center_offset(ICON_SPINES, ICON_LEAN)

files = {
    "mark.svg": svg(rects(SPINES, LEAN, INK, ACC, DX, DY)),
    "mark-mono.svg": svg(rects(SPINES, LEAN, INK, INK, DX, DY)),
    "mark-reverse.svg": svg(rects(SPINES, LEAN, PAPER, ACC, DX, DY)),
    "mark-icon.svg": svg(rects(ICON_SPINES, ICON_LEAN, INK, ACC, IDX, IDY), "skillm icon"),
    "mark-icon-reverse.svg": svg(rects(ICON_SPINES, ICON_LEAN, PAPER, ACC, IDX, IDY), "skillm icon"),
}
for name, content in files.items():
    with open(os.path.join(OUT, name), "w", encoding="utf-8", newline="\n") as f:
        f.write(content)

x0, y0, x1, y1 = bbox(SPINES, LEAN)
x0 += DX; x1 += DX; y0 += DY; y1 += DY
pad = min(x1 - x0, y1 - y0) * 0.25
safe = (
    f'<rect x="0" y="0" width="100" height="100" fill="{PAPER}"/>'
    f'<rect x="{x0 - pad:.3f}" y="{y0 - pad:.3f}" width="{x1 - x0 + 2 * pad:.3f}" '
    f'height="{y1 - y0 + 2 * pad:.3f}" fill="none" stroke="{ACC}" stroke-width="0.45" stroke-dasharray="2 1.6"/>'
    f'<rect x="{x0:.3f}" y="{y0:.3f}" width="{x1 - x0:.3f}" height="{y1 - y0:.3f}" fill="none" stroke="{INK}" stroke-width="0.4" stroke-opacity=".3"/>'
    + rects(SPINES, LEAN, INK, ACC, DX, DY)
)
with open(os.path.join(OUT, "safe-zone.svg"), "w", encoding="utf-8", newline="\n") as f:
    f.write(svg(safe, "skillm safe zone"))

if FORMAL:
    scale = 0.68
    app = (
        f'<rect x="0" y="0" width="100" height="100" rx="21" fill="{PAPER}"/>'
        f'<g transform="translate(50 50) scale({scale:g}) translate(-50 -50)">'
        f'{rects(SPINES, LEAN, INK, ACC, DX, DY)}</g>'
    )
    web_logo = (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="100" height="100" role="img" aria-label="skillm">\n'
        '  <title>skillm</title>\n'
        f'  <!-- 书脊：{len(SPINES)} 本在架（{WIDTHS}），最后一本倾出 {LEAN["deg"]:g}° 且只它着色。\n'
        '       一份 skill 被取用的那一刻——其余仍在架上。 -->\n'
        f'  {app}\n</svg>\n'
    )
    with open(os.path.join(ROOT, "..", "..", "web", "logo.svg"), "w", encoding="utf-8", newline="\n") as f:
        f.write(web_logo)

    # 小尺寸板：≤48px 的图标（favicon、任务栏、ico 的 16/32/48 层）用简版，否则五道缝缩没了
    small = (
        f'<rect x="0" y="0" width="100" height="100" rx="21" fill="{PAPER}"/>'
        f'<g transform="translate(50 50) scale(0.66) translate(-50 -50)">'
        f'{rects(ICON_SPINES, ICON_LEAN, INK, ACC, IDX, IDY)}</g>'
    )
    web_logo_small = (
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="100" height="100" role="img" aria-label="skillm">\n'
        '  <title>skillm</title>\n'
        '  <!-- 小尺寸图标板：板 + 简版（两本在架 + 一本倾出）。≤48px 用这个，完整版在该尺寸下缝会糊。 -->\n'
        f'  {small}\n</svg>\n'
    )
    with open(os.path.join(ROOT, "..", "..", "web", "logo-small.svg"), "w", encoding="utf-8", newline="\n") as f:
        f.write(web_logo_small)

gaps = [round(SPINES[i + 1][0] - (SPINES[i][0] + SPINES[i][2]), 2) for i in range(len(SPINES) - 1)]
gaps.append(round(LEAN["x"] - (SPINES[-1][0] + SPINES[-1][2]), 2))  # 负值 = 底部叠靠
meta = {
    "brand": {"name_zh": "skill 仓库", "name_en": "skillm", "tagline": "One shelf, many readers"},
    "palette": {"structural": INK, "primary": ACC, "panel": PAPER},
    "canvas": 100,
    "baseline": BASELINE,
    "shelf": len(SPINES),
    "rules": {
        "corner_radius": R,
        "lean_deg": LEAN["deg"],
        "spine_widths": [s[2] for s in SPINES],
        "gaps": gaps,
        "full_min_px": 32,
        "icon_max_px": 24,
        "colors": 2,
    },
    "spines": [dict(x=x, y=y, w=w, h=h, r=r) for (x, y, w, h, r) in SPINES],
    "lean": LEAN,
    "icon": {"spines": [dict(x=x, y=y, w=w, h=h, r=r) for (x, y, w, h, r) in ICON_SPINES], "lean": ICON_LEAN},
    "bbox_raw": [round(v, 3) for v in bbox(SPINES, LEAN)],
    "notes": "锐角（R=1.2）是这条母题的底线：圆角一大，书脊就退化成 UI 胶囊，整张标会立刻像柱状图。"
             f"{len(SPINES)} 根共基线，宽窄不等、缝等宽；唯一变量是 14° 与朱红。"
             + ("5 本在架是密度上限：缝 2.4，26px 顶栏已不可读，≤32px 一律换简版，完整版可用下限 42px。"
                if SHELF == 5 else
                "3 本在架 + 1 倾出是密度与辨识的平衡点：最小缝 3 单位，可用下限 33px。"),
}
with open(os.path.join(OUT, "mark.json"), "w", encoding="utf-8", newline="\n") as f:
    json.dump(meta, f, ensure_ascii=False, indent=2)
    f.write("\n")

print("shelf", SHELF, "| out", OUT)
print("offset", round(DX, 2), round(DY, 2), "| raw bbox", [round(v, 2) for v in bbox(SPINES, LEAN)])
print("size", round(x1 - x0, 2), "x", round(y1 - y0, 2), "| gaps", gaps)
print("written", list(files) + ["safe-zone.svg", "mark.json"] + (["../../web/logo.svg"] if FORMAL else []))
