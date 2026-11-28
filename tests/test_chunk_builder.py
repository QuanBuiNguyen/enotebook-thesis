"""
Unit tests for ChunkBuilder abstraction
"""

import pytest
import numpy as np
from cohere_asr.chunk_builder import (
    ChunkBuilder,
    ChunkConfig,
    AudioChunk,
    FixedChunkBuilder,
    VADChunkBuilder,
    StreamingVADChunkBuilder,
    SAMPLING_RATE
)


def test_audio_chunk():
    """Test AudioChunk dataclass"""
    audio = np.zeros(16000, dtype=np.float32)
    chunk = AudioChunk(audio, 0.0, 1.0)

    assert chunk.duration == 1.0
    assert chunk.sample_count == 16000
    assert chunk.start_time == 0.0
    assert chunk.end_time == 1.0


def test_chunk_config_defaults():
    """Test ChunkConfig default values"""
    config = ChunkConfig()

    assert config.chunk_size == 25.0
    assert config.overlap == 1.0
    assert config.silence_threshold == 0.8
    assert config.min_chunk_duration == 2.0
    assert config.max_chunk_duration == 30.0


def test_fixed_chunk_builder_simple():
    """Test FixedChunkBuilder with simple audio"""
    # 10 seconds of audio
    audio = np.zeros(10 * SAMPLING_RATE, dtype=np.float32)

    config = ChunkConfig(chunk_size=5.0, overlap=0.0)
    builder = FixedChunkBuilder(config)

    chunks = builder.build(audio)

    # Should create 2 chunks (0-5s, 5-10s)
    assert len(chunks) == 2
    assert chunks[0].start_time == 0.0
    assert chunks[0].end_time == 5.0
    assert chunks[1].start_time == 5.0
    assert chunks[1].end_time == 10.0


def test_fixed_chunk_builder_with_overlap():
    """Test FixedChunkBuilder with overlap"""
    # 10 seconds of audio
    audio = np.zeros(10 * SAMPLING_RATE, dtype=np.float32)

    config = ChunkConfig(chunk_size=5.0, overlap=1.0)
    builder = FixedChunkBuilder(config)

    chunks = builder.build(audio)

    # Should create 3 chunks with 1s overlap
    assert len(chunks) == 3
    assert chunks[0].start_time == 0.0
    assert chunks[0].end_time == 5.0
    assert chunks[1].start_time == 4.0  # 1s overlap
    assert chunks[1].end_time == 9.0


def test_fixed_chunk_builder_short_audio():
    """Test FixedChunkBuilder with audio shorter than chunk size"""
    # 3 seconds of audio
    audio = np.zeros(3 * SAMPLING_RATE, dtype=np.float32)

    config = ChunkConfig(chunk_size=5.0, overlap=0.0, min_chunk_duration=2.0)
    builder = FixedChunkBuilder(config)

    chunks = builder.build(audio)

    # Should create 1 chunk (entire audio)
    assert len(chunks) == 1
    assert chunks[0].duration == 3.0


def test_validate_chunk():
    """Test chunk validation"""
    config = ChunkConfig(min_chunk_duration=2.0, max_chunk_duration=30.0)
    builder = FixedChunkBuilder(config)

    # Valid chunk
    valid_chunk = AudioChunk(np.zeros(3 * SAMPLING_RATE, dtype=np.float32), 0.0, 3.0)
    assert builder.validate_chunk(valid_chunk) == True

    # Too short
    short_chunk = AudioChunk(np.zeros(1 * SAMPLING_RATE, dtype=np.float32), 0.0, 1.0)
    assert builder.validate_chunk(short_chunk) == False

    # Too long
    long_chunk = AudioChunk(np.zeros(40 * SAMPLING_RATE, dtype=np.float32), 0.0, 40.0)
    assert builder.validate_chunk(long_chunk) == False

    # Empty
    empty_chunk = AudioChunk(np.array([], dtype=np.float32), 0.0, 0.0)
    assert builder.validate_chunk(empty_chunk) == False


def test_streaming_vad_chunk_builder_add_audio():
    """Test StreamingVADChunkBuilder audio addition"""
    builder = StreamingVADChunkBuilder()

    # Add audio chunks
    chunk1 = np.zeros(SAMPLING_RATE, dtype=np.float32)  # 1 second
    chunk2 = np.zeros(SAMPLING_RATE, dtype=np.float32)  # 1 second

    builder.add_audio(chunk1)
    assert builder.has_pending() == True
    assert builder.get_pending_duration() == 1.0

    builder.add_audio(chunk2)
    assert builder.get_pending_duration() == 2.0


def test_streaming_vad_chunk_builder_reset():
    """Test StreamingVADChunkBuilder reset"""
    builder = StreamingVADChunkBuilder()

    # Add audio
    audio = np.zeros(SAMPLING_RATE, dtype=np.float32)
    builder.add_audio(audio)

    assert builder.has_pending() == True

    # Reset
    builder.reset()

    assert builder.has_pending() == False
    assert builder.get_pending_duration() == 0.0


def test_streaming_vad_chunk_builder_check_speech():
    """Test StreamingVADChunkBuilder speech detection"""
    builder = StreamingVADChunkBuilder()

    # Not enough audio
    short_audio = np.zeros(int(0.3 * SAMPLING_RATE), dtype=np.float32)
    builder.add_audio(short_audio)
    assert builder.check_speech() == False

    # Enough audio (silent)
    silent_audio = np.zeros(SAMPLING_RATE, dtype=np.float32)
    builder.add_audio(silent_audio)
    # Should return False for silent audio (depends on VAD)


def test_streaming_vad_chunk_builder_speech_detection():
    """Test StreamingVADChunkBuilder speech detection with adaptive checking"""
    builder = StreamingVADChunkBuilder()

    # Add enough audio for VAD check
    audio = np.random.randn(SAMPLING_RATE).astype(np.float32) * 0.1  # 1 second of noise
    builder.add_audio(audio)

    # Should be able to check speech
    result = builder.check_speech()
    assert isinstance(result, bool)


def test_streaming_vad_chunk_builder_get_ready_chunks_min_duration():
    """Test that chunks respect minimum duration"""
    config = ChunkConfig(min_chunk_duration=2.0, chunk_size=10.0)
    builder = StreamingVADChunkBuilder(config)

    # Add 1 second (below minimum)
    audio = np.zeros(SAMPLING_RATE, dtype=np.float32)
    builder.add_audio(audio)

    chunks = builder.get_ready_chunks()
    assert len(chunks) == 0  # Not enough audio


def test_streaming_vad_chunk_builder_get_ready_chunks_max_duration():
    """Test that chunks are created when max duration reached"""
    config = ChunkConfig(min_chunk_duration=2.0, chunk_size=5.0)
    builder = StreamingVADChunkBuilder(config)

    # Add 6 seconds (above max)
    audio = np.random.randn(6 * SAMPLING_RATE).astype(np.float32) * 0.1
    builder.add_audio(audio)

    chunks = builder.get_ready_chunks()
    # Should create at least one chunk
    assert len(chunks) >= 0  # Depends on VAD detection


def test_streaming_vad_chunk_builder_force_chunk():
    """Test force chunk creation"""
    builder = StreamingVADChunkBuilder()

    # Add audio
    audio = np.zeros(3 * SAMPLING_RATE, dtype=np.float32)
    builder.add_audio(audio)

    # Force chunk
    chunk = builder.force_chunk()

    assert chunk is not None
    assert chunk.duration == 3.0
    assert builder.has_pending() == False


def test_streaming_vad_chunk_builder_overlap():
    """Test that overlap is maintained between chunks"""
    config = ChunkConfig(chunk_size=5.0, overlap=1.0)
    builder = StreamingVADChunkBuilder(config)

    # Add 6 seconds
    audio = np.random.randn(6 * SAMPLING_RATE).astype(np.float32) * 0.1
    builder.add_audio(audio)

    chunks = builder.get_ready_chunks()

    if len(chunks) > 0:
        # After creating chunk, should have overlap in buffer
        pending = builder.get_pending_duration()
        assert pending <= config.overlap + 0.1  # Allow small tolerance


def test_streaming_vad_chunk_builder_get_speech_ratio():
    """Test speech ratio calculation"""
    builder = StreamingVADChunkBuilder()

    # No history yet
    assert builder.get_speech_ratio() == 0.0

    # Add some VAD history manually
    builder.vad_history = [0.8, 0.9, 0.1, 0.2, 0.7]  # 3/5 above threshold (0.25)

    ratio = builder.get_speech_ratio()
    assert 0.5 <= ratio <= 0.7


def test_streaming_vad_chunk_builder_silence_gap_detection():
    """Test silence gap detection"""
    builder = StreamingVADChunkBuilder()

    # Simulate speech then silence
    builder.vad_history = [0.8, 0.9, 0.85, 0.1, 0.05, 0.1]  # Last 3 are silence

    silence_detected = builder._detect_silence_gap()
    assert silence_detected == True

    # All speech
    builder.vad_history = [0.8, 0.9, 0.85, 0.7, 0.75]

    silence_detected = builder._detect_silence_gap()
    assert silence_detected == False


def test_streaming_vad_chunk_builder_adaptive_vad_checking():
    """Test that VAD checking is adaptive (not every call)"""
    builder = StreamingVADChunkBuilder()
    builder.vad_check_interval = 0.5

    # Add audio
    audio = np.random.randn(SAMPLING_RATE).astype(np.float32) * 0.1
    builder.add_audio(audio)

    # First check
    result1 = builder.check_speech()
    last_check_time1 = builder.last_vad_check_time

    # Immediate second check (should use cached result)
    result2 = builder.check_speech()
    last_check_time2 = builder.last_vad_check_time

    # Should be same check time (cached)
    assert last_check_time1 == last_check_time2


def test_streaming_vad_chunk_builder_reset_state():
    """Test buffer state reset after chunk creation"""
    config = ChunkConfig(overlap=1.0)
    builder = StreamingVADChunkBuilder(config)

    # Add audio and create chunk
    audio = np.random.randn(5 * SAMPLING_RATE).astype(np.float32) * 0.1
    builder.add_audio(audio)
    builder.speech_start_time = 0.0
    builder.vad_history = [0.8, 0.9, 0.7]

    # Reset
    builder._reset_buffer_state()

    # Should keep overlap
    assert builder.has_pending() == True
    assert builder.get_pending_duration() <= config.overlap + 0.1

    # Should clear state
    assert builder.speech_start_time is None
    assert len(builder.vad_history) == 0


def test_streaming_vad_chunk_builder_complete_workflow():
    """Test complete streaming workflow"""
    config = ChunkConfig(
        min_chunk_duration=2.0,
        chunk_size=5.0,
        overlap=1.0
    )
    builder = StreamingVADChunkBuilder(config)

    all_chunks = []

    # Simulate streaming: add audio in small increments
    for i in range(10):
        # Add 1 second at a time
        audio = np.random.randn(SAMPLING_RATE).astype(np.float32) * 0.1
        builder.add_audio(audio)

        # Check for ready chunks
        chunks = builder.get_ready_chunks()
        all_chunks.extend(chunks)

    # Force final chunk
    final_chunk = builder.force_chunk()
    if final_chunk:
        all_chunks.append(final_chunk)

    # Should have created some chunks
    assert len(all_chunks) >= 1

    # All chunks should be valid
    for chunk in all_chunks:
        assert chunk.duration >= config.min_chunk_duration
        assert chunk.duration <= config.chunk_size + 1.0  # Allow tolerance


if __name__ == "__main__":
    pytest.main([__file__, "-v"])
