# -*- coding: utf-8 -*-
"""Verify the generated thesis DOCX: styles, images, tables, TOC, headings.

Usage:
    .venv\\Scripts\\python.exe scripts\\verify_thesis_docx.py
"""
import os
import sys

from docx import Document
from docx.oxml.ns import qn

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DOCX = os.path.join(ROOT, "docs", "thesis", "E-Notebook-tong-hop.docx")

HEAD_STYLES = ("Heading 1", "Heading 2", "Heading 3", "Heading 4")


def main():
    if not os.path.exists(DOCX):
        print("FAIL: docx not found:", DOCX)
        sys.exit(1)
    doc = Document(DOCX)

    # 1. images
    images = [r for r in doc.part.rels.values()
              if "image" in r.reltype]
    print("images embedded:", len(images))

    # 2. tables
    tables = doc.tables
    print("tables:", len(tables))

    # 3. TOC field present
    body_xml = doc.element.body.xml
    has_toc = "TOC" in body_xml or "Toc" in body_xml
    print("TOC field:", has_toc)

    # 4. heading inventory (level, text)
    heads = []
    for p in doc.paragraphs:
        if p.style and p.style.name in HEAD_STYLES:
            heads.append((p.style.name, p.text.strip()[:70]))
    print("headings:", len(heads))
    for h in heads[:60]:
        print("  ", h[0], "|", h[1])

    # 5. body style spot check
    body_styles = {}
    for p in doc.paragraphs:
        if p.style and p.style.name:
            body_styles.setdefault(p.style.name, 0)
            body_styles[p.style.name] += 1
    print("style usage:", body_styles)

    # 6. figure captions (paragraphs starting with "Hình ")
    caps = [p.text for p in doc.paragraphs if p.text.strip().startswith("Hình ")]
    print("figure captions:", len(caps))
    for c in caps:
        print("  -", c[:90])

    # 7. table captions ("Bảng ")
    bcaps = [p.text for p in doc.paragraphs if p.text.strip().startswith("Bảng ")]
    print("table captions:", len(bcaps))
    for c in bcaps:
        print("  -", c[:90])

    print("VERIFY DONE")


if __name__ == "__main__":
    main()