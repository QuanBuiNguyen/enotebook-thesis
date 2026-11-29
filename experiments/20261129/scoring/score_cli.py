#!/usr/bin/env python3
"""Offline scorer for Phase 19. Reads UTF-8 text files; writes JSON metrics."""
from __future__ import annotations

import argparse
import json
from pathlib import Path

import vn_eval2 as m


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--ref", required=True)
    ap.add_argument("--hyp", required=True)
    ap.add_argument("--out", required=True)
    ap.add_argument("--draft")
    ap.add_argument("--upgrade")
    ap.add_argument("--audio-seconds", type=float)
    ap.add_argument("--asr-seconds", type=float)
    ap.add_argument("--task-seconds", type=float)
    a = ap.parse_args()
    ref = Path(a.ref).read_text(encoding="utf-8")
    hyp = Path(a.hyp).read_text(encoding="utf-8")
    out = m.score_pair(ref, hyp)
    if a.draft and a.upgrade:
        out["draft_vs_upgrade"] = m.draft_vs_upgrade(
            ref,
            Path(a.draft).read_text(encoding="utf-8"),
            Path(a.upgrade).read_text(encoding="utf-8"),
        )
    if a.audio_seconds is not None:
        out["RTF_ASR"] = m.rtf(a.asr_seconds, a.audio_seconds) if a.asr_seconds is not None else None
        out["RTF_task"] = m.rtf(a.task_seconds, a.audio_seconds) if a.task_seconds is not None else None
    Path(a.out).write_text(json.dumps(out, ensure_ascii=False, indent=2), encoding="utf-8")
    print("wrote", a.out, "WER", out["wer"]["rate"], "CER", out["cer"]["rate"])


if __name__ == "__main__":
    main()
