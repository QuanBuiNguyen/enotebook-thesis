"""
Simple test runner for enhanced StreamingVADChunkBuilder

Tests the new features:
- Adaptive VAD checking
- Overlap handling
- Force chunk
- Speech ratio
- Complete workflow
"""

import sys
import os
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

import numpy as np
from cohere_asr.chunk_builder import (
    StreamingVADChunkBuilder,
    ChunkConfig,
    SAMPLING_RATE,
)


def test_streaming_vad_chunk_builder_force_chunk():
    """Test force chunk creation"""
    print("Testing force_chunk...")
    builder = StreamingVADChunkBuilder()

    audio = np.zeros(3 * SAMPLING_RATE, dtype=np.float32)
    builder.add_audio(audio)

    chunk = builder.force_chunk()

    assert chunk is not None, "Chunk should not be None"
    assert chunk.duration == 3.0, f"Duration should be 3.0, got {chunk.duration}"
    assert builder.has_pending() == False, "Should not have pending after force_chunk"

    print("  [OK] force_chunk")


def test_streaming_vad_chunk_builder_get_speech_ratio():
    """Test speech ratio calculation"""
    print("Testing get_speech_ratio...")
    builder = StreamingVADChunkBuilder()

    assert builder.get_speech_ratio() == 0.0, "Should be 0.0 with no history"

    builder.vad_history = [0.8, 0.9, 0.1, 0.2, 0.7]

    ratio = builder.get_speech_ratio()
    assert 0.5 <= ratio <= 0.7, f"Ratio should be between 0.5 and 0.7, got {ratio}"

    print("  [OK] get_speech_ratio")


def test_streaming_vad_chunk_builder_silence_gap_detection():
    """Test silence gap detection"""
    print("Testing silence gap detection...")
    builder = StreamingVADChunkBuilder()

    builder.vad_history = [0.8, 0.9, 0.85, 0.1, 0.05, 0.1]
    assert builder._detect_silence_gap() == True, "Should detect silence gap"

    builder.vad_history = [0.8, 0.9, 0.85, 0.7, 0.75]
    assert builder._detect_silence_gap() == False, "Should not detect silence gap when all speech"

    print("  [OK] silence_gap_detection")


def test_streaming_vad_chunk_builder_adaptive_vad_checking():
    """Test adaptive VAD checking"""
    print("Testing adaptive VAD checking...")
    builder = StreamingVADChunkBuilder()
    builder.vad_check_interval = 0.5

    audio = np.random.randn(SAMPLING_RATE).astype(np.float32) * 0.1
    builder.add_audio(audio)

    result1 = builder.check_speech()
    last_check_time1 = builder.last_vad_check_time

    result2 = builder.check_speech()
    last_check_time2 = builder.last_vad_check_time

    assert last_check_time1 == last_check_time2, "Should cache VAD result"

    print("  [OK] adaptive_vad_checking")


def test_streaming_vad_chunk_builder_overlap():
    """Test overlap handling"""
    print("Testing overlap handling...")
    config = ChunkConfig(chunk_size=5.0, overlap=1.0)
    builder = StreamingVADChunkBuilder(config)

    audio = np.random.randn(6 * SAMPLING_RATE).astype(np.float32) * 0.1
    builder.add_audio(audio)

    chunks = builder.get_ready_chunks()

    if len(chunks) > 0:
        pending = builder.get_pending_duration()
        assert pending <= config.overlap + 0.1, f"Should have overlap, got {pending}"

    print("  [OK] overlap_handling")


def test_streaming_vad_chunk_builder_complete_workflow():
    """Test complete streaming workflow"""
    print("Testing complete workflow...")
    config = ChunkConfig(
        min_chunk_duration=2.0,
        chunk_size=5.0,
        overlap=1.0
    )
    builder = StreamingVADChunkBuilder(config)

    all_chunks = []

    for i in range(10):
        audio = np.random.randn(SAMPLING_RATE).astype(np.float32) * 0.1
        builder.add_audio(audio)

        chunks = builder.get_ready_chunks()
        all_chunks.extend(chunks)

    final_chunk = builder.force_chunk()
    if final_chunk:
        all_chunks.append(final_chunk)

    assert len(all_chunks) >= 1, "Should have at least one chunk"

    for chunk in all_chunks:
        assert chunk.duration >= config.min_chunk_duration

    print(f"  Created {len(all_chunks)} chunks")
    print("  [OK] complete_workflow")


def main():
    print("=" * 60)
    print("Enhanced StreamingVADChunkBuilder Tests")
    print("=" * 60)

    try:
        test_streaming_vad_chunk_builder_force_chunk()
        test_streaming_vad_chunk_builder_get_speech_ratio()
        test_streaming_vad_chunk_builder_silence_gap_detection()
        test_streaming_vad_chunk_builder_adaptive_vad_checking()
        test_streaming_vad_chunk_builder_overlap()
        test_streaming_vad_chunk_builder_complete_workflow()

        print("=" * 60)
        print("All tests passed!")
        print("=" * 60)
        return True

    except Exception as e:
        print(f"Test failed: {e}")
        import traceback
        traceback.print_exc()
        return False


if __name__ == "__main__":
    success = main()
    sys.exit(0 if success else 1)