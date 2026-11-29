#!/usr/bin/env python3
"""VN-EVAL-2 scoring lock for Phase 18B / Phase 19.

Policy is LOCKED before any E-Notebook measurement to avoid WER-driven rule shopping.
Implements normalization + WER/CER with RapidFuzz primary and JiWER cross-check.
"""
from __future__ import annotations

import json
import re
import unicodedata
from dataclasses import dataclass, field, asdict
from typing import Any, Dict, List, Optional, Sequence, Tuple

from rapidfuzz.distance import Levenshtein

NORM_VERSION = "VN-EVAL-2"
ALIGN_POLICY = (
    "Primary aligner: rapidfuzz.distance.Levenshtein.editops (minimum-cost edit script). "
    "If multiple minimum-cost alignments exist, accept the editops sequence returned by RapidFuzz "
    "without secondary tie-break heuristics. Cross-check totals S+D+I and N with jiwer.process_words "
    "/ process_characters. If S/D/I partitions differ at equal total cost, report RapidFuzz partition "
    "as official and note JiWER partition in crosscheck; do not pick the partition that minimizes WER "
    "for a preferred system."
)

_TONE_MAP = {
    "oà": "òa", "oá": "óa", "oả": "ỏa", "oã": "õa", "oạ": "ọa",
    "oè": "òe", "oé": "óe", "oẻ": "ỏe", "oẽ": "õe", "oẹ": "ọe",
    "uỳ": "ùy", "uý": "úy", "uỷ": "ủy", "uỹ": "ũy", "uỵ": "ụy",
}
_TONE_RE = re.compile("|".join(map(re.escape, _TONE_MAP)))
_SPK_PREFIX_RE = re.compile(r"(?m)^\s*(?:SPEAKER[_\s-]?\d+|Speaker\s*\d+|Người nói\s*\d+)\s*:\s*")
_BRACKET_RE = re.compile(r"\[[^\]]*\]")
_SPECIAL_TOKENS = {
    "[SIL]", "[MUSIC]", "[UNCLEAR]", "[NOISE]", "[OVERLAP]",
}


@dataclass
class NormStats:
    bracket_tags_removed: int = 0
    speaker_marks_removed: int = 0
    speaker_prefixes_removed: int = 0
    tone_placement_changes: int = 0
    special_tokens_kept: int = 0


def normalize(text: str, stats: NormStats | None = None) -> str:
    """VN-EVAL-2 normalization (identical on reference and hypothesis).

    1. Unicode NFC
    2. Protect special region tokens then strip other [...] tags, >>, SPEAKER_n:
    3. Lower-case (keep Vietnamese diacritics)
    4. Unify tone placement on oa/oe/uy to old style
    5. Remove punctuation (non alnum/space -> space); keep digits as digits
    6. Collapse whitespace
    7. Do NOT remove fillers; do NOT verbalize numbers in the locked metric
    8. Special tokens [SIL]/[MUSIC]/[UNCLEAR]/[NOISE]/[OVERLAP] survive as literal tokens
    """
    st = stats if stats is not None else NormStats()
    t = unicodedata.normalize("NFC", text or "")

    # Protect special tokens
    holders: Dict[str, str] = {}
    for i, tok in enumerate(_SPECIAL_TOKENS):
        key = f" __SPECTOK{i}__ "
        if tok.lower() in t.lower():
            # case-insensitive replace of exact bracket forms
            pat = re.compile(re.escape(tok), re.IGNORECASE)
            n = len(pat.findall(t))
            if n:
                st.special_tokens_kept += n
                t = pat.sub(key, t)
                holders[key.strip()] = tok.upper()

    st.speaker_prefixes_removed += len(_SPK_PREFIX_RE.findall(t))
    t = _SPK_PREFIX_RE.sub(" ", t)
    st.bracket_tags_removed += len(_BRACKET_RE.findall(t))
    t = _BRACKET_RE.sub(" ", t)
    st.speaker_marks_removed += t.count(">>")
    t = t.replace(">>", " ")
    t = t.lower()
    st.tone_placement_changes += len(_TONE_RE.findall(t))
    t = _TONE_RE.sub(lambda m: _TONE_MAP[m.group(0)], t)
    t = "".join(ch if (ch.isalnum() or ch.isspace() or ch == "_") else " " for ch in t)
    # restore special tokens (upper) after alnum filter used underscores
    for key, tok in holders.items():
        t = t.replace(key.strip().lower(), f" {tok} ")
        t = t.replace(key.strip(), f" {tok} ")
    t = " ".join(t.split())
    # map placeholder leftovers
    for i, tok in enumerate(_SPECIAL_TOKENS):
        t = t.replace(f"__spectok{i}__", tok)
        t = t.replace(f"__SPECTOK{i}__", tok)
    return t


@dataclass
class ErrorCounts:
    n_ref: int
    n_hyp: int
    S: int
    D: int
    I: int
    H: int = field(init=False)

    def __post_init__(self) -> None:
        self.H = self.n_ref - self.S - self.D

    @property
    def errors(self) -> int:
        return self.S + self.D + self.I

    @property
    def rate(self) -> Optional[float]:
        return None if self.n_ref == 0 else self.errors / self.n_ref

    def as_dict(self) -> Dict[str, Any]:
        return {
            "N_ref": self.n_ref,
            "N_hyp": self.n_hyp,
            "H": self.H,
            "S": self.S,
            "D": self.D,
            "I": self.I,
            "errors": self.errors,
            "rate": None if self.rate is None else round(self.rate, 6),
        }


def align(ref: Sequence[str], hyp: Sequence[str]) -> Tuple[ErrorCounts, List[Tuple]]:
    ops = Levenshtein.editops(list(ref), list(hyp))
    S = D = I = 0
    out: List[Tuple] = []
    i = j = 0
    for op in ops:
        while i < op.src_pos and j < op.dest_pos:
            out.append(("=", ref[i], hyp[j], i, j))
            i += 1
            j += 1
        if op.tag == "replace":
            out.append(("S", ref[i], hyp[j], i, j))
            i += 1
            j += 1
            S += 1
        elif op.tag == "delete":
            out.append(("D", ref[i], None, i, None))
            i += 1
            D += 1
        elif op.tag == "insert":
            out.append(("I", None, hyp[j], None, j))
            j += 1
            I += 1
    while i < len(ref) and j < len(hyp):
        out.append(("=", ref[i], hyp[j], i, j))
        i += 1
        j += 1
    while i < len(ref):
        out.append(("D", ref[i], None, i, None))
        i += 1
        D += 1
    while j < len(hyp):
        out.append(("I", None, hyp[j], None, j))
        j += 1
        I += 1
    return ErrorCounts(len(ref), len(hyp), S, D, I), out


def wer(ref_text: str, hyp_text: str) -> Tuple[ErrorCounts, List[Tuple]]:
    return align(normalize(ref_text).split(), normalize(hyp_text).split())


def cer(ref_text: str, hyp_text: str) -> ErrorCounts:
    r = list(normalize(ref_text).replace(" ", ""))
    h = list(normalize(hyp_text).replace(" ", ""))
    counts, _ = align(r, h)
    return counts


def classify_errors(alignment: List[Tuple]) -> Dict[str, int]:
    """Coarse error groups for reporting (not a linguistic ontology)."""
    groups = {
        "substitution": 0,
        "deletion": 0,
        "insertion": 0,
        "digit_related_S": 0,
        "special_token_S": 0,
        "diacritic_like_S": 0,
    }
    for op, r, h, *_ in alignment:
        if op == "S":
            groups["substitution"] += 1
            if (r and any(ch.isdigit() for ch in r)) or (h and any(ch.isdigit() for ch in h)):
                groups["digit_related_S"] += 1
            if (r in _SPECIAL_TOKENS) or (h in _SPECIAL_TOKENS):
                groups["special_token_S"] += 1
            if r and h and r.replace(" ", "") != h.replace(" ", ""):
                # same letters ignoring combining? rough: NFC fold without marks unequal length similar
                rd = unicodedata.normalize("NFD", r)
                hd = unicodedata.normalize("NFD", h)
                rb = "".join(c for c in rd if unicodedata.category(c) != "Mn")
                hb = "".join(c for c in hd if unicodedata.category(c) != "Mn")
                if rb == hb and r != h:
                    groups["diacritic_like_S"] += 1
        elif op == "D":
            groups["deletion"] += 1
        elif op == "I":
            groups["insertion"] += 1
    return groups


def draft_vs_upgrade(ref: str, draft: str, upgrade: str) -> Dict[str, Any]:
    """Fixed vs new errors between draft and upgrade against same reference."""
    _, a_d = wer(ref, draft)
    _, a_u = wer(ref, upgrade)
    # Map ref index -> hyp token for substitutions/hits; deletions have hyp None
    def ref_errors(alignment):
        err = {}
        for op, r, h, ri, hi in alignment:
            if op in {"S", "D"} and ri is not None:
                err[ri] = (op, r, h)
        return err

    ed = ref_errors(a_d)
    eu = ref_errors(a_u)
    fixed = []
    new = []
    persisted = []
    for ri, trip in ed.items():
        if ri not in eu:
            fixed.append({"ref_idx": ri, "draft": trip, "upgrade": None})
        elif eu[ri] != trip:
            # still wrong but different
            persisted.append({"ref_idx": ri, "draft": trip, "upgrade": eu[ri], "changed": True})
        else:
            persisted.append({"ref_idx": ri, "draft": trip, "upgrade": eu[ri], "changed": False})
    for ri, trip in eu.items():
        if ri not in ed:
            new.append({"ref_idx": ri, "draft": None, "upgrade": trip})
    # insertions compared loosely by count
    ins_d = sum(1 for op, *_ in a_d if op == "I")
    ins_u = sum(1 for op, *_ in a_u if op == "I")
    return {
        "fixed_ref_errors": len(fixed),
        "new_ref_errors": len(new),
        "persisted_ref_errors": len(persisted),
        "draft_insertions": ins_d,
        "upgrade_insertions": ins_u,
        "insertion_delta": ins_u - ins_d,
        "examples_fixed": fixed[:20],
        "examples_new": new[:20],
    }


def rtf(processing_seconds: float, audio_seconds: float) -> Optional[float]:
    if audio_seconds <= 0:
        return None
    return processing_seconds / audio_seconds


def nonspeech_false_text(ref_text: str, hyp_text: str) -> Dict[str, Any]:
    """Count wrongly generated text on empty / nonspeech reference regions.

    Ordinary WER rate is undefined when N_ref=0; this metric reports hyp mass instead.
    """
    ref_toks = normalize(ref_text).split()
    hyp_toks = normalize(hyp_text).split()
    empty_ref = len(ref_toks) == 0
    w, _ = wer(ref_text, hyp_text)
    return {
        "empty_ref": empty_ref,
        "wer_rate": w.rate,  # None when empty_ref
        "false_text_token_count": len(hyp_toks) if empty_ref else None,
        "false_text_char_count": len("".join(hyp_toks)) if empty_ref else None,
        "hyp_tokens": hyp_toks if empty_ref else None,
        "note": "Do not report ordinary WER when empty_ref=True; use false_text_* counts.",
    }


def score_segments(
    pairs: Sequence[Tuple[str, str]],
    segment_ids: Optional[Sequence[str]] = None,
) -> Dict[str, Any]:
    """Score independent segments and micro-average WER/CER.

    Micro-average = sum(errors) / sum(N_ref) across segments with N_ref>0.
    Empty-ref segments contribute to nonspeech_false_text aggregates, not to WER rate.
    """
    rows: List[Dict[str, Any]] = []
    sum_S = sum_D = sum_I = sum_N = 0
    sum_cS = sum_cD = sum_cI = sum_cN = 0
    false_tokens = 0
    false_chars = 0
    empty_n = 0
    for i, (ref, hyp) in enumerate(pairs):
        sid = segment_ids[i] if segment_ids is not None else f"seg_{i+1:04d}"
        w, al = wer(ref, hyp)
        c = cer(ref, hyp)
        ns = nonspeech_false_text(ref, hyp)
        row = {
            "segment_id": sid,
            "wer": w.as_dict(),
            "cer": c.as_dict(),
            "nonspeech_false_text": ns,
            "error_groups": classify_errors(al),
        }
        rows.append(row)
        if w.n_ref == 0:
            empty_n += 1
            false_tokens += ns["false_text_token_count"] or 0
            false_chars += ns["false_text_char_count"] or 0
        else:
            sum_S += w.S
            sum_D += w.D
            sum_I += w.I
            sum_N += w.n_ref
            sum_cS += c.S
            sum_cD += c.D
            sum_cI += c.I
            sum_cN += c.n_ref
    micro_wer = None if sum_N == 0 else (sum_S + sum_D + sum_I) / sum_N
    micro_cer = None if sum_cN == 0 else (sum_cS + sum_cD + sum_cI) / sum_cN
    return {
        "norm_version": NORM_VERSION,
        "n_segments": len(pairs),
        "n_empty_ref_segments": empty_n,
        "segments": rows,
        "micro_wer": {
            "S": sum_S,
            "D": sum_D,
            "I": sum_I,
            "N_ref": sum_N,
            "errors": sum_S + sum_D + sum_I,
            "rate": None if micro_wer is None else round(micro_wer, 6),
        },
        "micro_cer": {
            "S": sum_cS,
            "D": sum_cD,
            "I": sum_cI,
            "N_ref": sum_cN,
            "errors": sum_cS + sum_cD + sum_cI,
            "rate": None if micro_cer is None else round(micro_cer, 6),
        },
        "nonspeech_aggregate": {
            "false_text_token_count": false_tokens,
            "false_text_char_count": false_chars,
        },
    }


def classify_run_status(status: str, has_transcript: bool) -> Dict[str, Any]:
    """Policy for failed / incomplete experiment runs (pre-result lock)."""
    s = (status or "").strip().upper()
    if s in {"COMPLETED", "SUCCESS", "OK"} and has_transcript:
        return {"include_in_wer": True, "include_in_rtf": True, "label": "OK"}
    if s in {"FAILED_INFRA", "CRASH", "TIMEOUT", "5XX", "ERROR"}:
        return {
            "include_in_wer": False,
            "include_in_rtf": False,
            "label": "FAILED_INFRA",
            "action": "retry≤1 after cooldown; never drop a completed run for poor WER",
        }
    if s in {"COMPLETED", "SUCCESS", "OK"} and not has_transcript:
        return {
            "include_in_wer": False,
            "include_in_rtf": True,
            "label": "EMPTY_OUTPUT",
            "action": "keep as measured empty; score via nonspeech_false_text if ref empty else D-heavy WER",
        }
    return {"include_in_wer": False, "include_in_rtf": False, "label": "UNKNOWN", "action": "triage"}


def check_realtime_timestamps(
    events: Sequence[Dict[str, Any]],
    require_fields: Sequence[str] = ("t_wall", "audio_s"),
) -> Dict[str, Any]:
    """Validate whether realtime latency metrics are measurable from event marks."""
    missing = 0
    usable = 0
    for ev in events:
        if all(k in ev and ev[k] is not None for k in require_fields):
            usable += 1
        else:
            missing += 1
    measurable = usable > 0 and missing == 0
    return {
        "n_events": len(events),
        "n_usable": usable,
        "n_missing_fields": missing,
        "latency_measurable": measurable,
        "policy": (
            "If clocks cannot be synced or partial/commit events lack timestamps: "
            "mark content latency NOT MEASUREABLE; still report well-defined waits "
            "(e.g., finalize→upgrade ready) and RTF_task when wall times exist."
        ),
    }


def crosscheck_jiwer(ref: str, hyp: str) -> Dict[str, Any]:
    import jiwer

    rn = normalize(ref)
    hn = normalize(hyp)
    # words
    wo = jiwer.process_words(rn, hn)
    # characters without spaces
    rc = rn.replace(" ", "")
    hc = hn.replace(" ", "")
    co = jiwer.process_characters(rc, hc)
    rf_w, _ = wer(ref, hyp)
    rf_c = cer(ref, hyp)
    return {
        "jiwer_words": {
            "hits": wo.hits,
            "substitutions": wo.substitutions,
            "deletions": wo.deletions,
            "insertions": wo.insertions,
            "wer": wo.wer,
            "ref_tokens": len(rn.split()),
        },
        "jiwer_chars": {
            "hits": co.hits,
            "substitutions": co.substitutions,
            "deletions": co.deletions,
            "insertions": co.insertions,
            "cer": co.cer,
            "ref_chars": len(rc),
        },
        "rapidfuzz_wer": rf_w.as_dict(),
        "rapidfuzz_cer": rf_c.as_dict(),
        "wer_total_errors_match": (wo.substitutions + wo.deletions + wo.insertions) == rf_w.errors,
        "cer_total_errors_match": (co.substitutions + co.deletions + co.insertions) == rf_c.errors,
        "wer_partition_match": (
            wo.substitutions == rf_w.S and wo.deletions == rf_w.D and wo.insertions == rf_w.I
        ),
        "align_policy": ALIGN_POLICY,
        "norm_version": NORM_VERSION,
    }


def score_pair(ref: str, hyp: str) -> Dict[str, Any]:
    w, al = wer(ref, hyp)
    c = cer(ref, hyp)
    return {
        "norm_version": NORM_VERSION,
        "ref_norm": normalize(ref),
        "hyp_norm": normalize(hyp),
        "wer": w.as_dict(),
        "cer": c.as_dict(),
        "error_groups": classify_errors(al),
        "crosscheck": crosscheck_jiwer(ref, hyp),
    }


POLICY_TEXT = f"""# VN-EVAL-2 — Locked scoring policy (Phase 18B)

**Status:** LOCKED before Phase 19 measurements.  
**Do not** change rules after seeing E-Notebook WER.

## Normalization
1. Unicode NFC
2. Remove `>>`, non-special `[...]` tags, and speaker prefixes (`SPEAKER_00:`, …)
3. Lower-case; **keep** Vietnamese tone marks
4. Unify tone placement on oa/oe/uy (hoà→hòa)
5. Strip punctuation to spaces; **keep digits as digits** (no verbalization in locked metric)
6. Collapse whitespace
7. Do **not** drop fillers; do **not** expand abbreviations
8. Region convention tokens kept if present in GT: `[SIL] [MUSIC] [UNCLEAR] [NOISE] [OVERLAP]`

## Units
- WER: whitespace tokens after normalize (= Vietnamese syllables; no word segmentation)
- CER: characters after normalize with spaces removed
- WER = (S+D+I)/N_ref; if N_ref=0 report rate=null and raw I

## Alignment
{ALIGN_POLICY}

## Timing metrics (separate from WER)
- RTF_ASR = asr_processing_seconds / audio_duration_seconds
- RTF_task = end_to_end_task_seconds / audio_duration_seconds
- Do not infer content latency from PCM bytes sent alone

## Out of scope for locked metric
- NORM_V1N number verbalization (sensitivity only, labeled EXPLORATORY)
- Semantic summary quality (RQ3 functional only)
"""


if __name__ == "__main__":
    print(json.dumps(score_pair("Kính thưa đồng chí Tô Lâm, [âm nhạc]", "kính thưa đồng chí tô lâm"), ensure_ascii=False, indent=2))
