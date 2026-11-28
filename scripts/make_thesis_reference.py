# -*- coding: utf-8 -*-
"""Customize pandoc reference.docx styles for the E-Notebook thesis.

Changes (user requirements):
- All paragraph styles: Times New Roman
- Body (Body Text / First Paragraph / Compact / Normal): 14pt, line 1.15, space after 6pt
- Headings: Times New Roman bold, dark blue #1F4E79
- Captions (Image Caption / Captioned Figure / Table Caption): 13pt
- Source Code: 12pt
Output: docs/thesis/thesis-reference.docx
"""
import os
import sys

from docx import Document
from docx.shared import Pt, RGBColor
from docx.oxml.ns import qn
from docx.oxml import OxmlElement

DARK = RGBColor(0x1F, 0x4E, 0x79)
FONT = "Times New Roman"
BODY_SIZE = Pt(14)
CAPTION_SIZE = Pt(13)
CODE_SIZE = Pt(12)

HEADING_SIZES = {
    "Heading 1": Pt(16),
    "Heading 2": Pt(14.5),
    "Heading 3": Pt(14),
    "Heading 4": Pt(13),
}


def set_run_font(rpr, font_name, size, color, bold=None):
    rfonts = rpr.find(qn("w:rFonts"))
    if rfonts is None:
        rfonts = OxmlElement("w:rFonts")
        rpr.insert(0, rfonts)
    rfonts.set(qn("w:ascii"), font_name)
    rfonts.set(qn("w:hAnsi"), font_name)
    rfonts.set(qn("w:cs"), font_name)
    rfonts.set(qn("w:eastAsia"), font_name)
    sz = rpr.find(qn("w:sz"))
    if sz is None:
        sz = OxmlElement("w:sz")
        rpr.append(sz)
    sz.set(qn("w:val"), str(int(size.pt * 2)))
    szcs = rpr.find(qn("w:szCs"))
    if szcs is None:
        szcs = OxmlElement("w:szCs")
        rpr.append(szcs)
    szcs.set(qn("w:val"), str(int(size.pt * 2)))
    color_el = rpr.find(qn("w:color"))
    if color_el is None:
        color_el = OxmlElement("w:color")
        rpr.append(color_el)
    color_el.set(qn("w:val"), "%02X%02X%02X" % (color[0], color[1], color[2]))
    if bold is not None:
        b = rpr.find(qn("w:b"))
        if b is None:
            b = OxmlElement("w:b")
            rpr.append(b)
        b.set(qn("w:val"), "1" if bold else "0")


def set_para_spacing(ppr, before_pt=None, after_pt=None, line=None):
    spacing = ppr.find(qn("w:spacing"))
    if spacing is None:
        spacing = OxmlElement("w:spacing")
        ppr.append(spacing)
    if before_pt is not None:
        spacing.set(qn("w:before"), str(int(before_pt * 20)))
    if after_pt is not None:
        spacing.set(qn("w:after"), str(int(after_pt * 20)))
    if line is not None:
        spacing.set(qn("w:line"), str(int(line * 240)))
        spacing.set(qn("w:lineRule"), "auto")


def main():
    src = sys.argv[1] if len(sys.argv) > 1 else r"C:\Users\great\AppData\Local\Temp\opencode\ref-default.docx"
    out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "docs", "thesis",
                       "thesis-reference.docx")
    doc = Document(src)

    # Default document font (docDefaults / Normal)
    try:
        normal = doc.styles["Normal"]
        normal.font.name = FONT
        normal.font.size = BODY_SIZE
        normal.paragraph_format.line_spacing = 1.15
        rpr = normal.element.get_or_add_rPr()
        set_run_font(rpr, FONT, BODY_SIZE, RGBColor(0x1A, 0x1A, 0x1A))
    except KeyError:
        pass

    for style in doc.styles:
        name = style.name or ""
        from docx.styles.style import _ParagraphStyle
        if not isinstance(style, _ParagraphStyle):
            continue
        if not style.paragraph_format:
            continue

        style.font.name = FONT

        if name in HEADING_SIZES:
            size = HEADING_SIZES[name]
            style.font.size = size
            style.font.color.rgb = DARK
            style.font.bold = True
            style.paragraph_format.space_before = Pt(18 if name == "Heading 1" else 12)
            style.paragraph_format.space_after = Pt(8)
            style.paragraph_format.line_spacing = 1.15
            rpr = style.element.get_or_add_rPr()
            set_run_font(rpr, FONT, size, DARK, bold=True)
            ppr = style.element.get_or_add_pPr()
            set_para_spacing(ppr, before_pt=18 if name == "Heading 1" else 12, after_pt=8, line=1.15)

        elif name in ("Body Text", "First Paragraph", "Compact"):
            style.font.size = BODY_SIZE
            style.font.color.rgb = RGBColor(0x1A, 0x1A, 0x1A)
            style.paragraph_format.line_spacing = 1.15
            style.paragraph_format.space_after = Pt(6)
            rpr = style.element.get_or_add_rPr()
            set_run_font(rpr, FONT, BODY_SIZE, style.font.color.rgb)
            ppr = style.element.get_or_add_pPr()
            set_para_spacing(ppr, after_pt=6, line=1.15)

        elif name in ("Image Caption", "Captioned Figure", "Table Caption", "Caption"):
            style.font.size = CAPTION_SIZE
            style.font.color.rgb = RGBColor(0x33, 0x33, 0x33)
            style.font.italic = True
            style.paragraph_format.space_after = Pt(6)
            rpr = style.element.get_or_add_rPr()
            set_run_font(rpr, FONT, CAPTION_SIZE, style.font.color.rgb)
            ppr = style.element.get_or_add_pPr()
            set_para_spacing(ppr, after_pt=6)

        elif name in ("Source Code", "Verbatim", "Verbatim Char"):
            style.font.size = CODE_SIZE
            style.font.color.rgb = RGBColor(0x33, 0x33, 0x33)
            # keep monospace for code glyphs (Consolas); only set size/color here
            rpr = style.element.get_or_add_rPr()
            cur = style.font.name or "Consolas"
            set_run_font(rpr, cur, CODE_SIZE, style.font.color.rgb)

        elif name in ("Title", "Subtitle", "Author", "Date"):
            size = Pt(24) if name == "Title" else Pt(16)
            style.font.size = size
            style.font.color.rgb = DARK if name == "Title" else RGBColor(0x1A, 0x1A, 0x1A)
            rpr = style.element.get_or_add_rPr()
            set_run_font(rpr, FONT, size, style.font.color.rgb)

    doc.save(out)
    print("reference saved:", out)


if __name__ == "__main__":
    main()