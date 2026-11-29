#!/usr/bin/env python3
"""Dựng thư mục `experiments/20261129/` để đưa lên kho (mục 7, Giao việc E).

Đưa lên: scripts/, scoring/, manifests/lists/, logs/presets/, runs.csv, hyp/, các tệp .md tổng hợp,
logs/*_selection.json, logs/E5_*.json, logs/E6_*.json, appendix/ (diff, test, cây thư mục, trích nginx),
văn bản chuẩn A01 (reference_approved_0_900.txt).
KHÔNG đưa: âm thanh, văn bản chuẩn của bộ công khai (ref/, manifests/*.jsonl có trường `ref`), pcap, raw/,
log từng lượt, mọi khóa/token/mật khẩu/địa chỉ nội bộ.
Mọi tệp văn bản được thay địa chỉ nội bộ bằng nhãn; sau đó quét lại và DỪNG nếu còn mẫu nhạy cảm.
"""
import hashlib
import re
import shutil
import sys
from pathlib import Path

EXP = Path(__file__).resolve().parents[1]
DST = Path(sys.argv[1]) / "experiments" / "20261129"
A01_REF = Path("/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets/reference_approved_0_900.txt")
A01_WAV = Path("/home/ptpm/thesis_transfer/Phase18B_Experiment_Assets/audio/test2_eval_0_900.wav")

MASK = [
    (re.compile(r"192\.168\.\d{1,3}\.\d{1,3}"), "<may-chu-noi-bo>"),
    (re.compile(r"192\.186\.\d{1,3}\.\d{1,3}"), "<may-noi-bo>"),
    (re.compile(r"100\.86\.\d{1,3}\.\d{1,3}"), "<dia-chi-noi-bo>"),
    (re.compile(r"172\.(1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3}"), "<dia-chi-docker>"),
    (re.compile(r"<ten-may-chu>"), "<ten-may-chu>"),
    (re.compile(r"br-[0-9a-f]{12}"), "<cau-docker>"),
    (re.compile(r"eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}"), "<jwt-da-che>"),
]
FORBID = [re.compile(p) for p in (r"192\.168\.", r"eyJ[A-Za-z0-9_-]{20,}\.", r"hf_[A-Za-z0-9]{20,}", r"sk-[A-Za-z0-9]{20,}",
                                  r"BEGIN [A-Z ]*PRIVATE KEY", r"ENB_API_PASS\s*=\s*\S", r"gh[po]_[A-Za-z0-9]{20,}")]
TEXT = {".py", ".md", ".csv", ".json", ".txt", ".sh", ".diff", ".conf", ".html"}


def copy(src, dst):
    dst.parent.mkdir(parents=True, exist_ok=True)
    if src.suffix in TEXT:
        t = src.read_text(encoding="utf-8", errors="strict")
        for rx, lab in MASK:
            t = rx.sub(lab, t)
        dst.write_text(t, encoding="utf-8")
    else:
        shutil.copy2(src, dst)


def main():
    if DST.exists():
        shutil.rmtree(DST)
    sel = []
    for d in ("scripts", "scoring", "manifests/lists", "logs/presets", "hyp", "appendix"):
        sel += [p for p in (EXP / d).rglob("*") if p.is_file() and "__pycache__" not in p.parts]
    sel += [p for p in EXP.glob("*.md")] + [EXP / "runs.csv"]
    sel += sorted((EXP / "logs").glob("*_selection.json")) + sorted((EXP / "logs").glob("E5_*.json")) \
        + sorted((EXP / "logs").glob("E6_*.json")) + [EXP / "logs" / "E7_perf.json", EXP / "logs" / "E3_mix_log.json",
                                                      EXP / "logs" / "D3_unit_tests.txt",
                                                      EXP / "logs" / "D1_unit_tests_3of3.txt", EXP / "logs" / "D4_unit_tests.txt",
                                                      EXP / "logs" / "D8_concurrent_vad_crash.txt",
                                                      EXP / "logs" / "num2words_A01_test_r3.json",
                                                      EXP / "logs" / "D5_unit_tests.txt", EXP / "logs" / "D8_unit_tests.txt",
                                                      EXP / "logs" / "D8_concurrency_check.json", EXP / "logs" / "E0h_D8.log"]
    for p in sel:
        if p.exists() and p.suffix not in {".wav", ".pcap", ".webm", ".mp3"}:
            copy(p, DST / p.relative_to(EXP))
    copy(A01_REF, DST / "reference" / "A01_reference_approved_0_900.txt")
    bad = []
    for p in DST.rglob("*"):
        if p.is_file() and p.suffix in TEXT:
            t = p.read_text(encoding="utf-8")
            for rx in FORBID:
                if rx.search(t):
                    bad.append((str(p.relative_to(DST)), rx.pattern))
    if bad:
        raise SystemExit(f"CÒN MẪU NHẠY CẢM, dừng: {bad[:10]}")
    sha = lambda p: hashlib.sha256(p.read_bytes()).hexdigest()  # noqa: E731
    n = sum(1 for p in DST.rglob("*") if p.is_file())
    print("files", n, "A01_wav", sha(A01_WAV), "A01_ref", sha(A01_REF))


if __name__ == "__main__":
    main()
