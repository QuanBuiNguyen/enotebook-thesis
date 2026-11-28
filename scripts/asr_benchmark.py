#!/usr/bin/env python3
"""Small ASR benchmark harness for E-Notebook.

Input can be JSON, JSONL, or CSV. Each sample should contain:
  - id (optional)
  - reference or text
  - hypothesis or predicted_text
  - duration_s (optional)
  - latency_s (optional)

The script does not run an ASR model by itself. It evaluates outputs produced by
Cohere, Gipformer, or any future dual-ASR pipeline, so provider experiments can
be compared with the same metric code.
"""

from __future__ import annotations

import argparse
import csv
import json
import re
import statistics
import sys
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Any, Iterable


PUNCT_RE = re.compile(r"[.,;:!?()\[\]{}\"'“”‘’…]")


@dataclass
class BenchmarkRow:
    id: str
    reference: str
    hypothesis: str
    wer: float
    cer: float
    word_edits: int
    char_edits: int
    reference_words: int
    reference_chars: int
    duration_s: float | None = None
    latency_s: float | None = None
    rtf: float | None = None


def normalize_text(value: str) -> str:
    value = PUNCT_RE.sub(" ", value.lower().strip())
    return " ".join(value.split())


def levenshtein(a: list[str], b: list[str]) -> int:
    if not a:
        return len(b)
    if not b:
        return len(a)

    previous = list(range(len(b) + 1))
    current = [0] * (len(b) + 1)
    for i, left in enumerate(a, start=1):
        current[0] = i
        for j, right in enumerate(b, start=1):
            cost = 0 if left == right else 1
            current[j] = min(
                previous[j] + 1,
                current[j - 1] + 1,
                previous[j - 1] + cost,
            )
        previous, current = current, previous
    return previous[-1]


def error_rate(reference: list[str], hypothesis: list[str]) -> tuple[int, float]:
    edits = levenshtein(reference, hypothesis)
    if not reference:
        return edits, 0.0 if not hypothesis else 1.0
    return edits, edits / len(reference)


def coerce_float(value: Any) -> float | None:
    if value in (None, ""):
        return None
    try:
        return float(value)
    except (TypeError, ValueError):
        return None


def sample_text(sample: dict[str, Any], *keys: str) -> str:
    for key in keys:
        value = sample.get(key)
        if value is not None and str(value).strip():
            return str(value)
    return ""


def evaluate_sample(sample: dict[str, Any], index: int) -> BenchmarkRow:
    reference = sample_text(sample, "reference", "text", "corrected_text", "ground_truth")
    hypothesis = sample_text(sample, "hypothesis", "predicted_text", "asr_text", "original_text")
    sample_id = sample_text(sample, "id", "sample_id") or f"sample-{index:05d}"

    ref_norm = normalize_text(reference)
    hyp_norm = normalize_text(hypothesis)
    ref_words = ref_norm.split()
    hyp_words = hyp_norm.split()
    ref_chars = list(ref_norm.replace(" ", ""))
    hyp_chars = list(hyp_norm.replace(" ", ""))

    word_edits, wer = error_rate(ref_words, hyp_words)
    char_edits, cer = error_rate(ref_chars, hyp_chars)

    duration_s = coerce_float(sample.get("duration_s"))
    latency_s = coerce_float(sample.get("latency_s"))
    rtf = None
    if duration_s and duration_s > 0 and latency_s is not None:
        rtf = latency_s / duration_s

    return BenchmarkRow(
        id=sample_id,
        reference=reference,
        hypothesis=hypothesis,
        wer=wer,
        cer=cer,
        word_edits=word_edits,
        char_edits=char_edits,
        reference_words=len(ref_words),
        reference_chars=len(ref_chars),
        duration_s=duration_s,
        latency_s=latency_s,
        rtf=rtf,
    )


def load_samples(path: Path) -> list[dict[str, Any]]:
    suffix = path.suffix.lower()
    if suffix == ".csv":
        with path.open("r", encoding="utf-8-sig", newline="") as handle:
            return list(csv.DictReader(handle))

    text = path.read_text(encoding="utf-8-sig").strip()
    if not text:
        return []
    if suffix == ".jsonl":
        return [json.loads(line) for line in text.splitlines() if line.strip()]

    data = json.loads(text)
    if isinstance(data, list):
        return data
    if isinstance(data, dict):
        if isinstance(data.get("samples"), list):
            return data["samples"]
        if isinstance(data.get("rows"), list):
            return data["rows"]
    raise ValueError("JSON input must be a list or an object with samples/rows")


def mean(values: Iterable[float | None]) -> float | None:
    real_values = [value for value in values if value is not None]
    if not real_values:
        return None
    return statistics.fmean(real_values)


def percentile(values: Iterable[float | None], q: float) -> float | None:
    real_values = sorted(value for value in values if value is not None)
    if not real_values:
        return None
    index = min(len(real_values) - 1, max(0, round((len(real_values) - 1) * q)))
    return real_values[index]


def summarize(rows: list[BenchmarkRow]) -> dict[str, Any]:
    return {
        "samples": len(rows),
        "wer_mean": mean(row.wer for row in rows),
        "cer_mean": mean(row.cer for row in rows),
        "latency_s_mean": mean(row.latency_s for row in rows),
        "latency_s_p95": percentile((row.latency_s for row in rows), 0.95),
        "rtf_mean": mean(row.rtf for row in rows),
        "rtf_p95": percentile((row.rtf for row in rows), 0.95),
    }


def write_outputs(rows: list[BenchmarkRow], summary: dict[str, Any], output: Path | None, csv_output: Path | None) -> None:
    payload = {"summary": summary, "rows": [asdict(row) for row in rows]}
    if output:
        output.write_text(json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    else:
        print(json.dumps(payload, ensure_ascii=False, indent=2))

    if csv_output:
        with csv_output.open("w", encoding="utf-8-sig", newline="") as handle:
            writer = csv.DictWriter(handle, fieldnames=list(asdict(rows[0]).keys()) if rows else ["id"])
            writer.writeheader()
            for row in rows:
                writer.writerow(asdict(row))


def main() -> int:
    parser = argparse.ArgumentParser(description="Evaluate ASR hypotheses with WER/CER/latency/RTF.")
    parser.add_argument("manifest", type=Path, help="JSON, JSONL, or CSV input.")
    parser.add_argument("--output", type=Path, help="Write JSON report to this path.")
    parser.add_argument("--csv-output", type=Path, help="Write per-sample CSV rows to this path.")
    args = parser.parse_args()

    samples = load_samples(args.manifest)
    rows = [evaluate_sample(sample, index) for index, sample in enumerate(samples, start=1)]
    summary = summarize(rows)
    write_outputs(rows, summary, args.output, args.csv_output)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
