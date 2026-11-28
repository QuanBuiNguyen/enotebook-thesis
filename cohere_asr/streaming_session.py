"""
Streaming Session - State management for real-time transcription

Manages audio buffer, token buffer, and session lifecycle for streaming transcription.
"""

import asyncio
from dataclasses import dataclass, field
from typing import Optional, List, Dict, Any
from enum import Enum
import numpy as np
import time
import logging

logger = logging.getLogger(__name__)

SAMPLING_RATE = 16000


class SessionState(Enum):
    """Session lifecycle states"""
    INITIALIZING = "initializing"
    ACTIVE = "active"
    PAUSED = "paused"
    FINALIZING = "finalizing"
    CLOSED = "closed"


@dataclass
class SessionMetadata:
    """Metadata for streaming session"""
    session_id: str
    user_id: Optional[str] = None
    record_id: Optional[str] = None
    language: str = "vi"
    sample_rate: int = 16000
    created_at: float = field(default_factory=time.time)
    last_activity: float = field(default_factory=time.time)


@dataclass
class AudioBuffer:
    """Sliding window audio buffer"""
    data: np.ndarray = field(default_factory=lambda: np.array([], dtype=np.float32))
    start_time: float = 0.0
    max_duration: float = 15.0  # Keep last 15 seconds

    def add(self, audio_chunk: np.ndarray):
        """Add audio to buffer"""
        self.data = np.append(self.data, audio_chunk)

    def trim(self, keep_duration: float):
        """Trim buffer to keep only recent audio"""
        current_duration = len(self.data) / SAMPLING_RATE

        if current_duration > keep_duration:
            # Calculate samples to keep
            samples_to_keep = int(keep_duration * SAMPLING_RATE)
            samples_to_remove = len(self.data) - samples_to_keep

            # Trim from start
            self.data = self.data[samples_to_remove:]
            self.start_time += samples_to_remove / SAMPLING_RATE

            logger.debug(f"Trimmed buffer: {samples_to_remove} samples removed, {len(self.data)} remaining")

    def get_duration(self) -> float:
        """Get current buffer duration in seconds"""
        return len(self.data) / SAMPLING_RATE

    def clear(self):
        """Clear buffer"""
        self.data = np.array([], dtype=np.float32)
        self.start_time = 0.0


@dataclass
class TokenBuffer:
    """Buffer for transcription tokens"""
    committed: List[str] = field(default_factory=list)  # Finalized tokens
    pending: List[str] = field(default_factory=list)  # Awaiting confirmation
    new: List[str] = field(default_factory=list)  # Just transcribed

    def commit(self, tokens: List[str]):
        """Commit tokens as finalized"""
        self.committed.extend(tokens)
        logger.debug(f"Committed {len(tokens)} tokens, total: {len(self.committed)}")

    def update_pending(self, tokens: List[str]):
        """Update pending tokens"""
        self.pending = tokens

    def update_new(self, tokens: List[str]):
        """Update new tokens"""
        self.new = tokens

    def get_all_text(self) -> str:
        """Get all text (committed + pending + new)"""
        all_tokens = self.committed + self.pending + self.new
        return ' '.join(all_tokens)

    def get_committed_text(self) -> str:
        """Get only committed text"""
        return ' '.join(self.committed)

    def get_buffer_text(self) -> str:
        """Get pending + new text"""
        buffer_tokens = self.pending + self.new
        return ' '.join(buffer_tokens)

    def clear_pending(self):
        """Clear pending tokens"""
        self.pending.clear()

    def clear_new(self):
        """Clear new tokens"""
        self.new.clear()


class StreamingSession:
    """
    Manages state for a real-time transcription session.

    Handles:
    - Audio buffering with sliding window
    - Token buffering (committed/pending/new)
    - Session metadata and lifecycle
    - Timestamps and offsets
    """

    def __init__(
            self,
            session_id: str,
            user_id: Optional[str] = None,
            record_id: Optional[str] = None,
            language: str = "vi",
            sample_rate: int = 16000,
            buffer_max_duration: float = 15.0
    ):
        """
        Initialize streaming session.

        Args:
            session_id: Unique session identifier
            user_id: Optional user identifier
            record_id: Optional recording identifier
            language: Language code (default: Vietnamese)
            sample_rate: Audio sample rate
            buffer_max_duration: Maximum audio buffer duration in seconds
        """
        self.metadata = SessionMetadata(
            session_id=session_id,
            user_id=user_id,
            record_id=record_id,
            language=language,
            sample_rate=sample_rate
        )

        self.audio_buffer = AudioBuffer(max_duration=buffer_max_duration)
        self.token_buffer = TokenBuffer()

        self.state = SessionState.INITIALIZING
        self.buffer_offset = 0.0
        self.last_commit_time = 0.0
        self.total_audio_duration = 0.0

        self._lock = asyncio.Lock()

        logger.info(f"StreamingSession created: {session_id}")

    async def add_audio_chunk(self, audio: np.ndarray, metadata: Optional[Dict[str, Any]] = None):
        """
        Add audio chunk to session.

        Args:
            audio: Audio samples (float32, mono)
            metadata: Optional metadata (sample_rate, finalized, etc.)
        """
        async with self._lock:
            if self.state == SessionState.CLOSED:
                raise ValueError("Cannot add audio to closed session")

            if self.state == SessionState.INITIALIZING:
                self.state = SessionState.ACTIVE

            if metadata and metadata.get('sample_rate', SAMPLING_RATE) != SAMPLING_RATE:
                audio = self._resample(audio, metadata['sample_rate'], SAMPLING_RATE)

            self.audio_buffer.add(audio)

            chunk_duration = len(audio) / SAMPLING_RATE
            self.total_audio_duration += chunk_duration
            self.metadata.last_activity = time.time()

            logger.debug(f"Added {chunk_duration:.2f}s audio, buffer: {self.audio_buffer.get_duration():.2f}s")

    def get_audio_for_transcription(self) -> Optional[np.ndarray]:
        """
        Get audio ready for transcription.

        Returns:
            Audio array or None if not enough audio
        """
        if self.audio_buffer.get_duration() < 1.0:  # Need at least 1s
            return None

        return self.audio_buffer.data.copy()

    async def commit_tokens(self, tokens: List[str], trim_buffer: bool = True):
        """
        Commit tokens as finalized.

        Args:
            tokens: Tokens to commit
            trim_buffer: Whether to trim audio buffer after commit
        """
        async with self._lock:
            self.token_buffer.commit(tokens)
            self.last_commit_time = time.time()

            if trim_buffer:
                self.audio_buffer.trim(self.audio_buffer.max_duration)

    def update_buffer_tokens(self, pending: List[str], new: List[str]):
        """
        Update pending and new tokens.

        Args:
            pending: Pending tokens (from previous transcription)
            new: New tokens (from current transcription)
        """
        self.token_buffer.update_pending(pending)
        self.token_buffer.update_new(new)

    def get_state(self) -> Dict[str, Any]:
        """
        Get current session state.

        Returns:
            Dictionary with session state information
        """
        return {
            'session_id': self.metadata.session_id,
            'state': self.state.value,
            'audio_buffer_duration': self.audio_buffer.get_duration(),
            'total_audio_duration': self.total_audio_duration,
            'committed_tokens': len(self.token_buffer.committed),
            'pending_tokens': len(self.token_buffer.pending),
            'new_tokens': len(self.token_buffer.new),
            'last_activity': self.metadata.last_activity,
            'uptime': time.time() - self.metadata.created_at
        }

    def reset(self):
        """Reset session state (keep metadata)"""
        self.audio_buffer.clear()
        self.token_buffer = TokenBuffer()
        self.state = SessionState.INITIALIZING
        self.buffer_offset = 0.0
        self.last_commit_time = 0.0
        self.total_audio_duration = 0.0

        logger.info(f"Session reset: {self.metadata.session_id}")

    def close(self):
        """Close session and free resources"""
        self.state = SessionState.CLOSED
        self.audio_buffer.clear()

        logger.info(f"Session closed: {self.metadata.session_id}")

    def is_active(self) -> bool:
        """Check if session is active"""
        return self.state in [SessionState.ACTIVE, SessionState.INITIALIZING]

    def is_stale(self, timeout: float = 300.0) -> bool:
        """
        Check if session is stale (inactive for too long).

        Args:
            timeout: Timeout in seconds (default: 5 minutes)

        Returns:
            True if stale, False otherwise
        """
        if self.state == SessionState.CLOSED:
            return True

        inactive_duration = time.time() - self.metadata.last_activity
        return inactive_duration > timeout

    def _resample(self, audio: np.ndarray, from_rate: int, to_rate: int) -> np.ndarray:
        """
        Resample audio to target sample rate.

        Simple linear interpolation for now.
        For production, use librosa or scipy.signal.resample.
        """
        if from_rate == to_rate:
            return audio

        # Calculate new length
        duration = len(audio) / from_rate
        new_length = int(duration * to_rate)

        # Simple linear interpolation
        indices = np.linspace(0, len(audio) - 1, new_length)
        resampled = np.interp(indices, np.arange(len(audio)), audio)

        return resampled.astype(np.float32)