# -*- coding: utf-8 -*-
"""Unit tests for speaker boundary split helpers in server/cohere_server.py.

These helpers are not directly importable because the parent module boots
FastAPI and a heavy ASR stack at import time, so we extract the relevant
functions via AST and exec them in an isolated namespace before running
the tests.
"""
import os
import re
import sys
import textwrap

import pytest

REPO_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
SERVER_FILE = os.path.join(REPO_ROOT, "server", "cohere_server.py")


def _extract_helpers(source: str) -> dict:
    """Extract speaker-assignment helpers into an isolated namespace.

    We pull just the relevant symbols (one numeric constant + four functions)
    out of server/cohere_server.py via regex so the test does not import the
    heavy FastAPI/ASR startup at module level.
    """
    namespace = {}
    # constant
    m = re.search(r"^OVERLAP_EPSILON_S\s*=\s*(.+)$", source, re.MULTILINE)
    if m:
        namespace["OVERLAP_EPSILON_S"] = float(m.group(1))
    # functions
    names = [
        "_word_aligned_cuts",
        "_slice_text_proportional",
        "_nearest_speaker",
        "_speaker_for_range",
        "split_segment_by_speaker_boundaries",
        "_find_speaker_for_segment",
    ]
    for name in names:
        pattern = re.compile(rf"^def {name}\b.*?(?=^def |\nclass |\Z)", re.MULTILINE | re.DOTALL)
        match = pattern.search(source)
        if not match:
            raise RuntimeError(f"Could not find {name}")
        exec(match.group(0), namespace)
    return namespace


@pytest.fixture(scope="module")
def helpers():
    with open(SERVER_FILE, encoding="utf-8") as f:
        source = f.read()
    return _extract_helpers(source)


def _seg(start, end, text):
    return {"start": start, "end": end, "text": text}


class TestSliceTextProportional:
    def test_full_range_returns_full_text(self, helpers):
        out = helpers["_slice_text_proportional"]("xin chào bạn", 0.0, 4.0, 0.0, 4.0)
        assert out == "xin chào bạn"

    def test_first_half_cuts_at_word_boundary(self, helpers):
        # "xin chào bạn" chia đôi theo thời gian ⇒ mốc rơi vào giữa từ "chào" (chỉ số 6).
        # Nay lùi về ranh giới từ ⇒ chỉ lấy "xin", KHÔNG cắt giữa từ ("xin ch" là chữ sai).
        out = helpers["_slice_text_proportional"]("xin chào bạn", 0.0, 4.0, 0.0, 2.0)
        assert out == "xin"

    def test_never_ends_mid_word(self, helpers):
        text = "alpha beta gamma delta epsilon"
        for r_end in (0.5, 1.0, 1.5, 2.0, 2.5, 3.0, 3.5):
            out = helpers["_slice_text_proportional"](text, 0.0, 4.0, 0.0, r_end)
            assert not out or out.split()[-1] in text.split(), f"cắt giữa từ: {out!r}"

    def test_word_aligned_cuts_are_monotonic_and_cover_text(self, helpers):
        text = "một hai ba bốn năm"
        idx = helpers["_word_aligned_cuts"](text, 0.0, 5.0, [1.0, 2.0, 3.0, 4.0])
        assert idx[0] == 0 and idx[-1] == len(text)
        assert idx == sorted(idx), f"chỉ số không tăng dần: {idx}"

    def test_zero_duration_returns_stripped(self, helpers):
        out = helpers["_slice_text_proportional"]("hello world", 1.0, 1.0, 1.0, 1.0)
        assert out == "hello world"

    def test_clamp_outside_range(self, helpers):
        out = helpers["_slice_text_proportional"]("abcdef", 0.0, 1.0, -1.0, 2.0)
        assert out == "abcdef"


class TestNearestSpeaker:
    def test_picks_closest_span(self, helpers):
        speakers = [
            {"speaker": "SPEAKER_A", "start": 10.0, "end": 20.0},
            {"speaker": "SPEAKER_B", "start": 30.0, "end": 40.0},
        ]
        # segment 0-2 → gap to A is 8s, to B is 28s → A wins
        out = helpers["_nearest_speaker"](0.0, 2.0, speakers)
        assert out == "SPEAKER_A"

    def test_span_containing_segment_returns_that_speaker(self, helpers):
        # Đoạn nằm GỌN trong lượt của A — câu trả lời đúng là A. (Bản cũ bỏ qua span chứa
        # đoạn rồi trả "SPEAKER_1", tức gán đoạn cho một người không tồn tại.)
        speakers = [{"speaker": "SPEAKER_A", "start": 0.0, "end": 10.0}]
        out = helpers["_nearest_speaker"](2.0, 5.0, speakers)
        assert out == "SPEAKER_A"

    def test_no_speaker_data_returns_none(self, helpers):
        assert helpers["_nearest_speaker"](0.0, 2.0, []) is None


class TestSpeakerForRange:
    def test_max_overlap_wins(self, helpers):
        speakers = [
            {"speaker": "SPEAKER_A", "start": 0.0, "end": 10.0},
            {"speaker": "SPEAKER_B", "start": 0.0, "end": 4.0},
        ]
        # range 0-8 → A overlaps 8s, B overlaps 4s → A wins
        out = helpers["_speaker_for_range"](0.0, 8.0, speakers)
        assert out == "SPEAKER_A"

    def test_near_tie_breaks_by_boundary_proximity(self, helpers):
        # Both spans cover the same duration but one sits exactly at the midpoint
        speakers = [
            {"speaker": "SPEAKER_A", "start": 0.0, "end": 10.02},
            {"speaker": "SPEAKER_B", "start": 10.0, "end": 20.0},
        ]
        # range 8-12, mid 10. Overlap A=2.02, B=2.0 → diff 0.02 < 50ms eps
        # midpoint gap: A end 10.02 → 0.02; B start 10.0 → 0.0 → B wins
        out = helpers["_speaker_for_range"](8.0, 12.0, speakers)
        assert out == "SPEAKER_B"

    def test_no_overlap_falls_back_to_nearest(self, helpers):
        speakers = [
            {"speaker": "SPEAKER_A", "start": 10.0, "end": 20.0},
            {"speaker": "SPEAKER_B", "start": 30.0, "end": 40.0},
        ]
        out = helpers["_speaker_for_range"](0.0, 2.0, speakers)
        assert out == "SPEAKER_A"


class TestSplitSegmentBySpeakerBoundaries:
    def test_no_boundary_returns_single_entry(self, helpers):
        speakers = [{"speaker": "SPEAKER_A", "start": 0.0, "end": 10.0}]
        seg = _seg(2.0, 8.0, "xin chào bạn")
        result = helpers["split_segment_by_speaker_boundaries"](seg, speakers)
        assert len(result) == 1
        assert result[0]["speaker"] == "SPEAKER_A"
        assert result[0]["text"] == "xin chào bạn"
        assert result[0]["start"] == 2.0
        assert result[0]["end"] == 8.0

    def test_chunk_spans_two_speakers_splits(self, helpers):
        speakers = [
            {"speaker": "SPEAKER_A", "start": 0.0, "end": 5.0},
            {"speaker": "SPEAKER_B", "start": 5.0, "end": 10.0},
        ]
        seg = _seg(0.0, 10.0, "xin chào các bạn thân mến")
        result = helpers["split_segment_by_speaker_boundaries"](seg, speakers)
        assert len(result) == 2
        assert result[0]["speaker"] == "SPEAKER_A"
        assert result[0]["start"] == 0.0
        assert result[0]["end"] == 5.0
        assert result[1]["speaker"] == "SPEAKER_B"
        assert result[1]["start"] == 5.0
        assert result[1]["end"] == 10.0
        # Text split proportionally — each half should contain some words
        assert result[0]["text"]
        assert result[1]["text"]
        # Combined text roughly equals original (stripping whitespace)
        assert (result[0]["text"] + " " + result[1]["text"]).replace("  ", " ").strip() == \
               "xin chào các bạn thân mến".strip()

    def test_chunk_spans_three_speakers(self, helpers):
        speakers = [
            {"speaker": "SPEAKER_A", "start": 0.0, "end": 3.0},
            {"speaker": "SPEAKER_B", "start": 3.0, "end": 6.0},
            {"speaker": "SPEAKER_C", "start": 6.0, "end": 10.0},
        ]
        seg = _seg(0.0, 10.0, "một hai ba bốn năm sáu bảy tám chín mười")
        result = helpers["split_segment_by_speaker_boundaries"](seg, speakers)
        assert len(result) == 3
        assert [r["speaker"] for r in result] == [
            "SPEAKER_A",
            "SPEAKER_B",
            "SPEAKER_C",
        ]
        assert result[0]["end"] == 3.0
        assert result[1]["start"] == 3.0
        assert result[1]["end"] == 6.0
        assert result[2]["start"] == 6.0

    def test_boundary_touching_segment_start_kept_whole(self, helpers):
        # Speaker change exactly at seg_start → not an internal boundary
        speakers = [
            {"speaker": "SPEAKER_A", "start": 0.0, "end": 5.0},
            {"speaker": "SPEAKER_B", "start": 5.0, "end": 10.0},
        ]
        seg = _seg(5.0, 10.0, "bạn khỏe không")
        result = helpers["split_segment_by_speaker_boundaries"](seg, speakers)
        assert len(result) == 1
        assert result[0]["speaker"] == "SPEAKER_B"
        assert result[0]["text"] == "bạn khỏe không"

    def test_empty_speakers_leaves_speaker_unknown(self, helpers):
        seg = _seg(0.0, 5.0, "hello world")
        result = helpers["split_segment_by_speaker_boundaries"](seg, [])
        assert len(result) == 1
        # Không có dữ liệu tách giọng ⇒ CHƯA XÁC ĐỊNH người nói (None), KHÔNG bịa "SPEAKER_1".
        assert result[0]["speaker"] is None
        assert result[0]["text"] == "hello world"

    def test_split_conserves_text_exactly(self, helpers):
        # Không mất chữ, không lặp chữ: ghép các mảnh lại phải đúng bằng văn bản gốc.
        speakers = [
            {"speaker": "SPEAKER_A", "start": 0.0, "end": 4.0},
            {"speaker": "SPEAKER_B", "start": 4.0, "end": 7.0},
            {"speaker": "SPEAKER_A", "start": 7.0, "end": 10.0},
        ]
        text = "một hai ba bốn năm sáu bảy tám chín mười"
        seg = _seg(0.0, 10.0, text)
        result = helpers["split_segment_by_speaker_boundaries"](seg, speakers)
        assert len(result) == 3
        assert " ".join(r["text"] for r in result) == text
        for r in result:
            for w in r["text"].split():
                assert w in text.split(), f"từ lạ trong mảnh: {w!r}"

    def test_does_not_split_text_when_no_overlap(self, helpers):
        # speaker spans far from segment → no overlap, no boundary inside → single entry
        speakers = [
            {"speaker": "SPEAKER_A", "start": 20.0, "end": 30.0},
        ]
        seg = _seg(0.0, 5.0, "hello world")
        result = helpers["split_segment_by_speaker_boundaries"](seg, speakers)
        assert len(result) == 1
        # Nearest speaker fallback picks A
        assert result[0]["speaker"] == "SPEAKER_A"
        assert result[0]["text"] == "hello world"


class TestFindSpeakerForSegment:
    def test_max_overlap(self, helpers):
        speakers = [
            {"speaker": "SPEAKER_A", "start": 0.0, "end": 6.0},
            {"speaker": "SPEAKER_B", "start": 0.0, "end": 4.0},
        ]
        seg = _seg(0.0, 5.0, "xin chào")
        out = helpers["_find_speaker_for_segment"](seg, speakers)
        assert out == "SPEAKER_A"

    def test_empty_speakers_returns_none(self, helpers):
        seg = _seg(0.0, 5.0, "hello")
        # Không có dữ liệu tách giọng ⇒ chưa xác định người nói, không bịa nhãn.
        assert helpers["_find_speaker_for_segment"](seg, []) is None

    def test_nearest_when_no_overlap(self, helpers):
        speakers = [
            {"speaker": "SPEAKER_A", "start": 10.0, "end": 20.0},
        ]
        seg = _seg(0.0, 2.0, "hi")
        assert helpers["_find_speaker_for_segment"](seg, speakers) == "SPEAKER_A"