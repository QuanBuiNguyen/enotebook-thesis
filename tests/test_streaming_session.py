"""
Unit tests for StreamingSession
"""

import pytest
import numpy as np
import time
from cohere_asr.streaming_session import (
    StreamingSession,
    SessionState,
    SessionMetadata,
    AudioBuffer,
    TokenBuffer,
    SAMPLING_RATE
)


def test_session_metadata():
    """Test SessionMetadata creation"""
    metadata = SessionMetadata(
        session_id="test-123",
        user_id="user-456",
        record_id="record-789",
        language="vi"
    )

    assert metadata.session_id == "test-123"
    assert metadata.user_id == "user-456"
    assert metadata.record_id == "record-789"
    assert metadata.language == "vi"
    assert metadata.sample_rate == 16000


def test_audio_buffer_add():
    """Test AudioBuffer add operation"""
    buffer = AudioBuffer()

    # Add 1 second of audio
    audio = np.zeros(SAMPLING_RATE, dtype=np.float32)
    buffer.add(audio)

    assert buffer.get_duration() == 1.0
    assert len(buffer.data) == SAMPLING_RATE


def test_audio_buffer_trim():
    """Test AudioBuffer trim operation"""
    buffer = AudioBuffer(max_duration=5.0)

    # Add 10 seconds of audio
    audio = np.zeros(10 * SAMPLING_RATE, dtype=np.float32)
    buffer.add(audio)

    assert buffer.get_duration() == 10.0

    # Trim to 5 seconds
    buffer.trim(5.0)

    assert buffer.get_duration() == 5.0
    assert len(buffer.data) == 5 * SAMPLING_RATE


def test_audio_buffer_clear():
    """Test AudioBuffer clear operation"""
    buffer = AudioBuffer()

    audio = np.zeros(SAMPLING_RATE, dtype=np.float32)
    buffer.add(audio)

    assert buffer.get_duration() == 1.0

    buffer.clear()

    assert buffer.get_duration() == 0.0
    assert len(buffer.data) == 0


def test_token_buffer_commit():
    """Test TokenBuffer commit operation"""
    buffer = TokenBuffer()

    tokens = ["hello", "world"]
    buffer.commit(tokens)

    assert len(buffer.committed) == 2
    assert buffer.get_committed_text() == "hello world"


def test_token_buffer_pending():
    """Test TokenBuffer pending tokens"""
    buffer = TokenBuffer()

    buffer.commit(["hello"])
    buffer.update_pending(["world"])
    buffer.update_new(["test"])

    assert buffer.get_committed_text() == "hello"
    assert buffer.get_buffer_text() == "world test"
    assert buffer.get_all_text() == "hello world test"


def test_streaming_session_creation():
    """Test StreamingSession creation"""
    session = StreamingSession(
        session_id="test-123",
        user_id="user-456",
        language="vi"
    )

    assert session.metadata.session_id == "test-123"
    assert session.metadata.user_id == "user-456"
    assert session.state == SessionState.INITIALIZING
    assert session.is_active() == True


def test_streaming_session_add_audio():
    """Test adding audio to session"""
    session = StreamingSession(session_id="test-123")

    # Add 2 seconds of audio
    audio = np.zeros(2 * SAMPLING_RATE, dtype=np.float32)
    session.add_audio_chunk(audio)

    assert session.state == SessionState.ACTIVE
    assert session.audio_buffer.get_duration() == 2.0
    assert session.total_audio_duration == 2.0


def test_streaming_session_get_audio_for_transcription():
    """Test getting audio for transcription"""
    session = StreamingSession(session_id="test-123")

    # Not enough audio
    audio = np.zeros(int(0.5 * SAMPLING_RATE), dtype=np.float32)
    session.add_audio_chunk(audio)

    result = session.get_audio_for_transcription()
    assert result is None

    # Enough audio
    audio = np.zeros(int(1.5 * SAMPLING_RATE), dtype=np.float32)
    session.add_audio_chunk(audio)

    result = session.get_audio_for_transcription()
    assert result is not None
    assert len(result) == 2 * SAMPLING_RATE  # 0.5 + 1.5


def test_streaming_session_commit_tokens():
    """Test committing tokens"""
    session = StreamingSession(session_id="test-123")

    # Add audio
    audio = np.zeros(5 * SAMPLING_RATE, dtype=np.float32)
    session.add_audio_chunk(audio)

    # Commit tokens
    tokens = ["hello", "world"]
    session.commit_tokens(tokens, trim_buffer=True)

    assert len(session.token_buffer.committed) == 2
    # Buffer should be trimmed
    assert session.audio_buffer.get_duration() <= session.audio_buffer.max_duration


def test_streaming_session_get_state():
    """Test getting session state"""
    session = StreamingSession(session_id="test-123")

    audio = np.zeros(2 * SAMPLING_RATE, dtype=np.float32)
    session.add_audio_chunk(audio)

    state = session.get_state()

    assert state['session_id'] == "test-123"
    assert state['state'] == SessionState.ACTIVE.value
    assert state['audio_buffer_duration'] == 2.0
    assert state['total_audio_duration'] == 2.0


def test_streaming_session_reset():
    """Test session reset"""
    session = StreamingSession(session_id="test-123")

    # Add audio and tokens
    audio = np.zeros(2 * SAMPLING_RATE, dtype=np.float32)
    session.add_audio_chunk(audio)
    session.commit_tokens(["hello", "world"])

    # Reset
    session.reset()

    assert session.state == SessionState.INITIALIZING
    assert session.audio_buffer.get_duration() == 0.0
    assert len(session.token_buffer.committed) == 0
    assert session.total_audio_duration == 0.0


def test_streaming_session_close():
    """Test session close"""
    session = StreamingSession(session_id="test-123")

    audio = np.zeros(2 * SAMPLING_RATE, dtype=np.float32)
    session.add_audio_chunk(audio)

    session.close()

    assert session.state == SessionState.CLOSED
    assert session.is_active() == False

    # Should not be able to add audio after close
    with pytest.raises(ValueError):
        session.add_audio_chunk(audio)


def test_streaming_session_is_stale():
    """Test stale session detection"""
    session = StreamingSession(session_id="test-123")

    # Fresh session
    assert session.is_stale(timeout=1.0) == False

    # Simulate old activity
    session.metadata.last_activity = time.time() - 10.0

    assert session.is_stale(timeout=5.0) == True


def test_streaming_session_resample():
    """Test audio resampling"""
    session = StreamingSession(session_id="test-123")

    # 8kHz audio
    audio_8k = np.zeros(8000, dtype=np.float32)

    # Add with metadata
    session.add_audio_chunk(audio_8k, metadata={'sample_rate': 8000})

    # Should be resampled to 16kHz
    assert session.audio_buffer.get_duration() == 1.0
    assert len(session.audio_buffer.data) == SAMPLING_RATE


if __name__ == "__main__":
    pytest.main([__file__, "-v"])