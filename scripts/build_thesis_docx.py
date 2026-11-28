# -*- coding: utf-8 -*-
"""Build the merged thesis markdown and produce the final DOCX via pandoc.

Usage:
    .venv\\Scripts\\python.exe scripts\\build_thesis_docx.py

Steps:
1. Concatenate docs/thesis/{front-matter,00..06}.md with \newpage separators
   -> docs/thesis/_thesis_merged.md
2. pandoc -> docs/thesis/E-Notebook-tong-hop.docx using thesis-reference.docx
   (Segoe UI Semibold headings, Cambria body, #1F4E79, TOC depth 2)
"""
import os
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
THESIS = os.path.join(ROOT, "docs", "thesis")
ORDER = ["front-matter", "00-tong-quan", "01-kien-truc", "02-cong-nghe",
         "03-nghien-cuu", "04-api-du-lieu", "05-trien-khai-hieu-nang",
         "06-ket-luan"]
SEP = "\n\n\\newpage\n\n"
TAIL = "06-ket-luan"


def merge():
    parts = []
    for name in ORDER:
        path = os.path.join(THESIS, name + ".md")
        with open(path, encoding="utf-8") as f:
            parts.append(f.read())
    head = SEP.join(parts[:-1])
    merged = head + "\n\n" + parts[-1]
    out = os.path.join(THESIS, "_thesis_merged.md")
    with open(out, "w", encoding="utf-8") as f:
        f.write(merged)
    print("merged:", out, len(merged), "chars")
    return out


def build(merged_md):
    out = os.path.join(THESIS, "E-Notebook-tong-hop.docx")
    ref = os.path.join(THESIS, "thesis-reference.docx")
    cmd = ["pandoc", merged_md, "-o", out,
           "--from", "markdown+pipe_tables",
           "--reference-doc", ref,
           "--resource-path", THESIS,
           "--toc", "--toc-depth=2",
           "--standalone"]
    result = subprocess.run(cmd, capture_output=True, text=True)
    if result.returncode != 0:
        print("PANDOC ERROR:", result.stderr)
        sys.exit(1)
    print("built:", out, os.path.getsize(out), "bytes")


if __name__ == "__main__":
    merged = merge()
    build(merged)