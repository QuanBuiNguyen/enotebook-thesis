"""
Simple test runner for RealtimeTranscriber

Usage: python tests/test_realtime_transcriber.py
"""

import sys
import os
import asyncio
import numpy as np

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from unittest.mock import Mock
from cohere_asr.realtime_transcriber import (
    RealtimeTranscriber,
    RealtimeConfig,
    TranscriptionResult
)
from cohere_asr.chunk_builder import AudioChunk
from cohere_asr.transcription_engine import TranscriptionSegment


SAMPLING_RATE = 16000


def test_realtime_transcriber_initialization():
    """Test RealtimeTranscriber initialization"""
    backend = Mock()
    backend._transcribe_impl = Mock(return_value=[
        Mock(text="hello", start=0.0, end=1.0)
    ])
    
    config = RealtimeConfig(
        min_chunk_size=2.0,
        max_chunk_size=10.0,
        process_interval=0.1
    )
    
    transcriber = RealtimeTranscriber(
        asr_backend=backend,
        session_id="test-123",
        config=config,
        language="vi"
    )
    
    assert transcriber.session_id == "test-123"
    assert transcriber.language == "vi"
    assert transcriber.state == "active"
    print("  [OK] test_realtime_transcriber_initialization")


def test_insert_audio():
    """Test inserting audio"""
    backend = Mock()
    backend._transcribe_impl = Mock(return_value=[])
    
    config = RealtimeConfig()
    transcriber = RealtimeTranscriber(
        asr_backend=backend,
        session_id="test-123",
        config=config
    )
    
    audio = np.random.randn(2 * SAMPLING_RATE).astype(np.float32) * 0.1
    transcriber.insert_audio(audio)
    
    assert transcriber.get_audio_buffer_duration() == 2.0
    print("  [OK] test_insert_audio")


def test_process_iter_no_chunks():
    """Test process_iter with no ready chunks"""
    backend = Mock()
    backend._transcribe_impl = Mock(return_value=[])
    
    config = RealtimeConfig(process_interval=0.1)
    transcriber = RealtimeTranscriber(
        asr_backend=backend,
        session_id="test-123",
        config=config
    )
    
    audio = np.zeros(int(0.5 * SAMPLING_RATE), dtype=np.float32)
    transcriber.insert_audio(audio)
    
    async def run():
        result = await transcriber.process_iter()
        return result
    
    result = asyncio.run(run())
    assert result is None
    print("  [OK] test_process_iter_no_chunks")


def test_get_stats():
    """Test getting statistics"""
    backend = Mock()
    backend._transcribe_impl = Mock(return_value=[])
    
    config = RealtimeConfig()
    transcriber = RealtimeTranscriber(
        asr_backend=backend,
        session_id="test-123",
        config=config
    )
    
    stats = transcriber.get_stats()
    
    assert 'session_id' in stats
    assert 'chunks_processed' in stats
    assert 'chunk_builder' in stats
    print("  [OK] test_get_stats")


def test_reset():
    """Test transcriber reset"""
    backend = Mock()
    backend._transcribe_impl = Mock(return_value=[])
    
    config = RealtimeConfig()
    transcriber = RealtimeTranscriber(
        asr_backend=backend,
        session_id="test-123",
        config=config
    )
    
    audio = np.random.randn(2 * SAMPLING_RATE).astype(np.float32) * 0.1
    transcriber.insert_audio(audio)
    transcriber.total_chunks_processed = 5
    
    transcriber.reset()
    
    assert transcriber.total_chunks_processed == 0
    assert transcriber.get_audio_buffer_duration() == 0.0
    print("  [OK] test_reset")


def test_inactive_session_error():
    """Test that inserting to closed session raises error"""
    backend = Mock()
    backend._transcribe_impl = Mock(return_value=[])
    
    config = RealtimeConfig()
    transcriber = RealtimeTranscriber(
        asr_backend=backend,
        session_id="test-123",
        config=config
    )
    
    transcriber.state = "closed"
    
    audio = np.zeros(SAMPLING_RATE, dtype=np.float32)
    
    try:
        transcriber.insert_audio(audio)
        assert False, "Should have raised ValueError"
    except ValueError:
        pass
    
    print("  [OK] test_inactive_session_error")


def test_audio_normalization():
    """Test audio normalization with amplify factor"""
    backend = Mock()
    backend._transcribe_impl = Mock(return_value=[])
    
    config = RealtimeConfig(amplify_factor=0.5)
    transcriber = RealtimeTranscriber(
        asr_backend=backend,
        session_id="test-123",
        config=config
    )
    
    audio = np.ones(SAMPLING_RATE, dtype=np.float32)
    transcriber.insert_audio(audio)
    
    buffered_audio = transcriber.audio_buffer
    assert np.allclose(buffered_audio, 0.5)
    print("  [OK] test_audio_normalization")


async def test_finish():
    """Test session finalization"""
    backend = Mock()
    backend._transcribe_impl = Mock(return_value=[])
    
    config = RealtimeConfig(process_interval=0.1)
    transcriber = RealtimeTranscriber(
        asr_backend=backend,
        session_id="test-123",
        config=config
    )
    
    audio = np.random.randn(3 * SAMPLING_RATE).astype(np.float32) * 0.1
    transcriber.insert_audio(audio)
    
    result = await transcriber.finish()
    
    assert result.is_final == True
    assert transcriber.state == "closed"
    print("  [OK] test_finish")


def main():
    print("=" * 60)
    print("RealtimeTranscriber Tests")
    print("=" * 60)
    
    tests = [
        test_realtime_transcriber_initialization,
        test_insert_audio,
        test_process_iter_no_chunks,
        test_get_stats,
        test_reset,
        test_inactive_session_error,
        test_audio_normalization,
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
    
    try:
        asyncio.run(test_finish())
        passed += 1
    except Exception as e:
        print(f"  [FAIL] test_finish: {e}")
        failed += 1
    
    print("=" * 60)
    print(f"Results: {passed} passed, {failed} failed")
    print("=" * 60)
    
    return failed == 0


if __name__ == "__main__":
    success = main()
    sys.exit(0 if success else 1)