"""
Simple test runner for StreamingDiarization

Usage: python tests/test_streaming_diarization.py
"""

import sys
import os
import time
import numpy as np
import importlib.util
import pathlib
from unittest.mock import Mock

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

def load_streaming_diarization_module():
    root = pathlib.Path(__file__).resolve().parents[1]
    speaker_memory_path = root / "cohere_asr" / "speaker_memory.py"
    speaker_memory_spec = importlib.util.spec_from_file_location("speaker_memory", speaker_memory_path)
    speaker_memory_module = importlib.util.module_from_spec(speaker_memory_spec)
    sys.modules["speaker_memory"] = speaker_memory_module
    speaker_memory_spec.loader.exec_module(speaker_memory_module)

    path = root / "cohere_asr" / "streaming_diarization.py"
    spec = importlib.util.spec_from_file_location("streaming_diarization", path)
    module = importlib.util.module_from_spec(spec)
    sys.modules["streaming_diarization"] = module
    spec.loader.exec_module(module)
    return module


streaming_diarization = load_streaming_diarization_module()
StreamingDiarization = streaming_diarization.StreamingDiarization
SpeakerSegment = streaming_diarization.SpeakerSegment
DiarizationResult = streaming_diarization.DiarizationResult
SAMPLING_RATE = streaming_diarization.SAMPLING_RATE


def test_speaker_segment_creation():
    """Test SpeakerSegment creation"""
    seg = SpeakerSegment(speaker_id=1, start=0.0, end=5.0, confidence=0.9)
    
    assert seg.speaker_id == 1
    assert seg.start == 0.0
    assert seg.end == 5.0
    assert seg.duration == 5.0
    print("  [OK] test_speaker_segment_creation")


def test_speaker_segment_overlaps():
    """Test segment overlap detection"""
    seg1 = SpeakerSegment(speaker_id=1, start=0.0, end=5.0)
    seg2 = SpeakerSegment(speaker_id=2, start=3.0, end=8.0)
    seg3 = SpeakerSegment(speaker_id=1, start=10.0, end=15.0)
    
    assert seg1.overlaps_with(seg2) == True
    assert seg1.overlaps_with(seg3) == False
    print("  [OK] test_speaker_segment_overlaps")


def test_speaker_segment_merge():
    """Test merging segments"""
    seg1 = SpeakerSegment(speaker_id=1, start=0.0, end=5.0, confidence=0.9)
    seg2 = SpeakerSegment(speaker_id=1, start=3.0, end=8.0, confidence=0.85)
    
    merged = seg1.merge_with(seg2)
    
    assert merged.speaker_id == 1
    assert merged.start == 0.0
    assert merged.end == 8.0
    print("  [OK] test_speaker_segment_merge")


def test_speaker_segment_merge_different_speakers():
    """Test that merging different speakers raises error"""
    seg1 = SpeakerSegment(speaker_id=1, start=0.0, end=5.0)
    seg2 = SpeakerSegment(speaker_id=2, start=3.0, end=8.0)
    
    try:
        seg1.merge_with(seg2)
        assert False, "Should have raised ValueError"
    except ValueError:
        pass
    
    print("  [OK] test_speaker_segment_merge_different_speakers")


def test_streaming_diarization_initialization():
    """Test StreamingDiarization initialization"""
    model = Mock()
    diarization = StreamingDiarization(
        diarization_model=model,
        interval=8.0,
        min_audio_duration=6.0
    )
    
    assert diarization.interval == 8.0
    assert diarization.min_audio_duration == 6.0
    assert diarization.total_runs == 0
    print("  [OK] test_streaming_diarization_initialization")


def test_should_run_insufficient_audio():
    """Test should_run with insufficient audio"""
    model = Mock()
    diarization = StreamingDiarization(
        diarization_model=model,
        min_audio_duration=6.0
    )
    
    assert diarization.should_run(audio_duration=3.0) == False
    assert diarization.should_run(audio_duration=7.0) == True
    print("  [OK] test_should_run_insufficient_audio")


def test_should_run_interval_check():
    """Test should_run respects interval"""
    model = Mock()
    diarization = StreamingDiarization(
        diarization_model=model,
        interval=5.0,
        min_audio_duration=6.0
    )
    
    current_time = time.time()
    
    diarization.last_run_time = 0.0
    assert diarization.should_run(audio_duration=7.0, current_time=current_time) == True
    
    diarization.last_run_time = current_time
    assert diarization.should_run(audio_duration=7.0, current_time=current_time) == False
    
    assert diarization.should_run(audio_duration=7.0, current_time=current_time + 6.0) == True
    print("  [OK] test_should_run_interval_check")


def test_run_diarization():
    """Test running diarization"""
    model = Mock()
    diarization = StreamingDiarization(
        diarization_model=model,
        min_audio_duration=6.0
    )
    
    audio = np.random.randn(10 * SAMPLING_RATE).astype(np.float32) * 0.1
    
    result = diarization.run(audio, audio_start_time=0.0)
    
    assert result is not None
    assert isinstance(result, DiarizationResult)
    assert result.num_speakers >= 1
    assert diarization.total_runs == 1
    print("  [OK] test_run_diarization")


def test_energy_heuristic_splits_turns():
    """Test heuristic creates separate turns after silence gap"""
    diarization = StreamingDiarization(
        diarization_model=None,
        min_audio_duration=1.0,
        min_silence_gap=0.3,
        energy_threshold_ratio=0.2,
    )

    speech_a = np.ones(int(1.0 * SAMPLING_RATE), dtype=np.float32) * 0.2
    silence = np.zeros(int(0.6 * SAMPLING_RATE), dtype=np.float32)
    speech_b = np.ones(int(1.0 * SAMPLING_RATE), dtype=np.float32) * 0.2
    audio = np.concatenate([speech_a, silence, speech_b])

    segments = diarization._run_model(audio, audio_start_time=0.0)

    assert len(segments) == 2
    assert segments[0].speaker_id == 1
    assert segments[1].speaker_id == 2
    print("  [OK] test_energy_heuristic_splits_turns")


def test_embedding_mapping_precedes_temporal_overlap():
    """Test embedding similarity can map speaker IDs without temporal overlap"""
    class Memory:
        threshold = 0.65

    diarization = StreamingDiarization(diarization_model=None, speaker_memory=Memory())
    diarization.speaker_history = [
        SpeakerSegment(speaker_id=7, start=0.0, end=1.0, embedding=[1.0, 0.0, 0.0]),
    ]
    new_segments = [
        SpeakerSegment(speaker_id=1, start=10.0, end=11.0, embedding=[0.95, 0.05, 0.0]),
    ]

    mapping = diarization._map_speaker_ids(new_segments)

    assert mapping[1] == 7
    print("  [OK] test_embedding_mapping_precedes_temporal_overlap")


def test_run_diarization_short_audio():
    """Test running diarization with too short audio"""
    model = Mock()
    diarization = StreamingDiarization(
        diarization_model=model,
        min_audio_duration=6.0
    )
    
    audio = np.random.randn(3 * SAMPLING_RATE).astype(np.float32) * 0.1
    
    result = diarization.run(audio, audio_start_time=0.0)
    
    assert result is None
    print("  [OK] test_run_diarization_short_audio")


def test_merge_overlapping_segments():
    """Test merging overlapping segments"""
    model = Mock()
    diarization = StreamingDiarization(diarization_model=model)
    
    segments = [
        SpeakerSegment(speaker_id=1, start=0.0, end=5.0),
        SpeakerSegment(speaker_id=1, start=3.0, end=8.0),
        SpeakerSegment(speaker_id=2, start=10.0, end=15.0),
    ]
    
    merged = diarization._merge_overlapping_segments(segments)
    
    assert len(merged) == 2
    assert merged[0].speaker_id == 1
    assert merged[0].start == 0.0
    assert merged[0].end == 8.0
    print("  [OK] test_merge_overlapping_segments")


def test_calculate_overlap():
    """Test overlap calculation"""
    model = Mock()
    diarization = StreamingDiarization(diarization_model=model)
    
    segments_a = [SpeakerSegment(speaker_id=1, start=0.0, end=5.0)]
    segments_b = [SpeakerSegment(speaker_id=1, start=3.0, end=8.0)]
    
    overlap = diarization._calculate_overlap(segments_a, segments_b)
    
    assert 0.3 <= overlap <= 0.5
    print("  [OK] test_calculate_overlap")


def test_get_speaker_at_time():
    """Test getting speaker at specific time"""
    model = Mock()
    diarization = StreamingDiarization(diarization_model=model)
    
    diarization.speaker_history = [
        SpeakerSegment(speaker_id=1, start=0.0, end=5.0),
        SpeakerSegment(speaker_id=2, start=5.0, end=10.0),
    ]
    
    assert diarization.get_speaker_at_time(2.0) == 1
    assert diarization.get_speaker_at_time(7.0) == 2
    assert diarization.get_speaker_at_time(15.0) is None
    print("  [OK] test_get_speaker_at_time")


def test_get_segments_in_range():
    """Test getting segments in time range"""
    model = Mock()
    diarization = StreamingDiarization(diarization_model=model)
    
    diarization.speaker_history = [
        SpeakerSegment(speaker_id=1, start=0.0, end=5.0),
        SpeakerSegment(speaker_id=2, start=5.0, end=10.0),
        SpeakerSegment(speaker_id=1, start=10.0, end=15.0),
    ]
    
    segments = diarization.get_segments_in_range(3.0, 12.0)
    
    assert len(segments) == 3
    print("  [OK] test_get_segments_in_range")


def test_reset():
    """Test diarization reset"""
    model = Mock()
    diarization = StreamingDiarization(diarization_model=model)
    
    diarization.speaker_history = [SpeakerSegment(speaker_id=1, start=0.0, end=5.0)]
    diarization.total_runs = 5
    diarization.last_run_time = time.time()
    
    diarization.reset()
    
    assert len(diarization.speaker_history) == 0
    assert diarization.total_runs == 0
    print("  [OK] test_reset")


def test_get_stats():
    """Test getting statistics"""
    model = Mock()
    diarization = StreamingDiarization(diarization_model=model)
    
    diarization.speaker_history = [
        SpeakerSegment(speaker_id=1, start=0.0, end=5.0),
        SpeakerSegment(speaker_id=2, start=5.0, end=10.0),
        SpeakerSegment(speaker_id=1, start=10.0, end=15.0),
    ]
    diarization.total_runs = 3
    
    stats = diarization.get_stats()
    
    assert stats['total_runs'] == 3
    assert stats['num_speakers'] == 2
    assert stats['num_segments'] == 3
    print("  [OK] test_get_stats")


def main():
    print("=" * 60)
    print("StreamingDiarization Tests")
    print("=" * 60)
    
    tests = [
        test_speaker_segment_creation,
        test_speaker_segment_overlaps,
        test_speaker_segment_merge,
        test_speaker_segment_merge_different_speakers,
        test_streaming_diarization_initialization,
        test_should_run_insufficient_audio,
        test_should_run_interval_check,
        test_run_diarization,
        test_energy_heuristic_splits_turns,
        test_embedding_mapping_precedes_temporal_overlap,
        test_run_diarization_short_audio,
        test_merge_overlapping_segments,
        test_calculate_overlap,
        test_get_speaker_at_time,
        test_get_segments_in_range,
        test_reset,
        test_get_stats,
    ]
    
    passed = 0
    failed = 0
    
    for test in tests:
        try:
            test()
            passed += 1
        except Exception as e:
            print(f"  [FAIL] {test.__name__}: {e}")
            import traceback
            traceback.print_exc()
            failed += 1
    
    print("=" * 60)
    print(f"Results: {passed} passed, {failed} failed")
    print("=" * 60)
    
    return failed == 0


if __name__ == "__main__":
    success = main()
    sys.exit(0 if success else 1)
