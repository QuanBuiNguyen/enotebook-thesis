"""
Unit tests for TranscriptionEngine abstraction
"""

import pytest
import numpy as np
from cohere_asr.transcription_engine import (
    TranscriptionEngine,
    TranscriptionSegment,
    TranscriptionChunk,
    CohereTranscriptionEngine
)


class MockTranscriptionEngine(TranscriptionEngine):
    """Mock implementation for testing"""
    
    def transcribe_chunks(self, chunks, language, punctuation=True):
        # Return mock segments
        return [
            TranscriptionSegment(
                text=f"Mock transcription {i}",
                start=chunk.start_time,
                end=chunk.end_time,
                confidence=0.95
            )
            for i, chunk in enumerate(chunks)
        ]
    
    def estimate_tokens(self, duration):
        return int(duration * 20)


def test_transcription_segment():
    """Test TranscriptionSegment dataclass"""
    seg = TranscriptionSegment(
        text="Hello world",
        start=0.0,
        end=1.5,
        confidence=0.95
    )
    
    assert seg.text == "Hello world"
    assert seg.start == 0.0
    assert seg.end == 1.5
    assert seg.confidence == 0.95


def test_transcription_chunk():
    """Test TranscriptionChunk dataclass"""
    audio = np.zeros(16000, dtype=np.float32)
    chunk = TranscriptionChunk(
        audio=audio,
        start_time=0.0,
        end_time=1.0
    )
    
    assert chunk.duration == 1.0
    assert len(chunk.audio) == 16000


def test_validate_output_valid():
    """Test output validation with valid text"""
    engine = MockTranscriptionEngine()
    
    # Valid text
    assert engine.validate_output("This is a normal sentence.") == True
    assert engine.validate_output("Đây là câu tiếng Việt bình thường.") == True


def test_validate_output_invalid():
    """Test output validation with invalid text"""
    engine = MockTranscriptionEngine()
    
    # Too short
    assert engine.validate_output("Hi") == False
    
    # Too many special chars
    assert engine.validate_output("###!!!@@@###!!!@@@###") == False
    
    # Excessive repetition
    assert engine.validate_output("word word word word word") == False


def test_calculate_max_tokens():
    """Test token calculation clamping"""
    engine = MockTranscriptionEngine()
    
    # Below minimum
    assert engine.calculate_max_tokens(100, min_tokens=200, max_tokens=256) == 200
    
    # Within range
    assert engine.calculate_max_tokens(220, min_tokens=200, max_tokens=256) == 220
    
    # Above maximum
    assert engine.calculate_max_tokens(300, min_tokens=200, max_tokens=256) == 256


def test_estimate_tokens():
    """Test token estimation"""
    engine = MockTranscriptionEngine()
    
    # 10 seconds should estimate ~200 tokens
    assert engine.estimate_tokens(10.0) == 200
    
    # 30 seconds should estimate ~600 tokens
    assert engine.estimate_tokens(30.0) == 600


def test_transcribe_chunks_mock():
    """Test transcription with mock engine"""
    engine = MockTranscriptionEngine()
    
    # Create test chunks
    chunks = [
        TranscriptionChunk(
            audio=np.zeros(16000, dtype=np.float32),
            start_time=0.0,
            end_time=1.0
        ),
        TranscriptionChunk(
            audio=np.zeros(16000, dtype=np.float32),
            start_time=1.0,
            end_time=2.0
        )
    ]
    
    # Transcribe
    segments = engine.transcribe_chunks(chunks, language="vi", punctuation=True)
    
    # Verify
    assert len(segments) == 2
    assert segments[0].text == "Mock transcription 0"
    assert segments[0].start == 0.0
    assert segments[0].end == 1.0
    assert segments[1].text == "Mock transcription 1"
    assert segments[1].start == 1.0
    assert segments[1].end == 2.0


if __name__ == "__main__":
    pytest.main([__file__, "-v"])
