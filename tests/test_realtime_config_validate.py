"""
Tests for RealtimeConfig.validate() cross-field invariants.

Usage: python tests/test_realtime_config_validate.py
"""

import sys
import os

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from cohere_asr.realtime_transcriber import RealtimeConfig


def _expect_valid(config, label):
    errors = config.validate()
    assert errors == [], f"[FAIL] {label}: expected valid, got errors: {errors}"
    print(f"  [OK] {label}")


def _expect_invalid(config, label, expected_substring=None):
    errors = config.validate()
    assert errors, f"[FAIL] {label}: expected violations, got none"
    if expected_substring:
        assert any(
            expected_substring in e for e in errors
        ), f"[FAIL] {label}: expected '{expected_substring}' in {errors}"
    print(f"  [OK] {label} -> {errors[0]}")


def test_default_config_valid():
    _expect_valid(RealtimeConfig(), "default config valid")


def test_diarization_overlap_invariant():
    # The exact bug fixed: overlap < min_audio => should_run always False
    _expect_invalid(
        RealtimeConfig(
            enable_diarization=True,
            diarization_overlap=4.0,
            diarization_min_audio=5.0,
        ),
        "diarization_overlap < min_audio invalid",
        expected_substring="diarization_overlap",
    )
    _expect_valid(
        RealtimeConfig(
            enable_diarization=True,
            diarization_overlap=6.0,
            diarization_min_audio=5.0,
        ),
        "diarization_overlap >= min_audio valid",
    )


def test_chunk_size_invariants():
    _expect_invalid(
        RealtimeConfig(min_chunk_size=10.0, max_chunk_size=5.0),
        "min_chunk > max_chunk invalid",
        expected_substring="min_chunk_size",
    )
    _expect_invalid(
        RealtimeConfig(chunk_overlap=5.0, max_chunk_size=5.0),
        "chunk_overlap >= max_chunk invalid",
        expected_substring="chunk_overlap",
    )
    _expect_invalid(
        RealtimeConfig(min_chunk_size=7.0, buffer_max_duration=6.0),
        "buffer_max < min_chunk invalid",
        expected_substring="buffer_max_duration",
    )


def test_vad_threshold_range():
    # 0.0 is a legitimate "disable VAD" pattern (used in benchmark_realtime_simple.py)
    _expect_valid(
        RealtimeConfig(vad_threshold=0.0),
        "vad_threshold 0 valid (disable VAD)",
    )
    _expect_valid(
        RealtimeConfig(vad_threshold=0.5),
        "vad_threshold 0.5 valid",
    )
    _expect_invalid(
        RealtimeConfig(vad_threshold=-0.1),
        "vad_threshold negative invalid",
        expected_substring="vad_threshold",
    )
    _expect_invalid(
        RealtimeConfig(vad_threshold=1.1),
        "vad_threshold >1 invalid",
        expected_substring="vad_threshold",
    )


def test_dedup_ngram_invariant():
    _expect_invalid(
        RealtimeConfig(dedup_min_ngram=10, dedup_max_ngram=5),
        "dedup_min_ngram > max invalid",
        expected_substring="dedup_min_ngram",
    )


def test_speaker_range_invariant():
    _expect_invalid(
        RealtimeConfig(
            enable_diarization=True,
            min_speakers=5,
            max_speakers=2,
        ),
        "min_speakers > max_speakers invalid",
        expected_substring="min_speakers",
    )
    _expect_valid(
        RealtimeConfig(
            enable_diarization=True,
            min_speakers=2,
            max_speakers=4,
        ),
        "min_speakers <= max_speakers valid",
    )


if __name__ == "__main__":
    tests = [
        test_default_config_valid,
        test_diarization_overlap_invariant,
        test_chunk_size_invariants,
        test_vad_threshold_range,
        test_dedup_ngram_invariant,
        test_speaker_range_invariant,
    ]
    passed = 0
    for t in tests:
        t()
        passed += 1
    print(f"\n{passed}/{len(tests)} tests passed")