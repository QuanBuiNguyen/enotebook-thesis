"""
Session Manager for Cohere WebSocket Server
"""

import asyncio
import time
from typing import Dict, Optional, Any
from dataclasses import dataclass, field


@dataclass
class SharedState:
    """Shared state for a session"""
    tokens: list = field(default_factory=list)
    new_committed_tokens: list = field(default_factory=list)
    buffer_transcription: str = ""
    full_transcription: str = ""
    end_buffer: float = 0.0
    end_attributed_speaker: float = 0.0
    lock: asyncio.Lock = field(default_factory=asyncio.Lock)
    beg_loop: float = field(default_factory=time.time)
    sep: str = " "
    last_response_content: str = ""
    user_id: str = ""
    record_id: str = ""
    speaker_segments: list = field(default_factory=list)
    
    async def update_transcription(self, new_tokens, buffer, end_buffer, full_transcription, sep):
        async with self.lock:
            self.tokens.extend(new_tokens)
            self.new_committed_tokens = new_tokens
            self.buffer_transcription = buffer
            self.end_buffer = end_buffer
            self.full_transcription = full_transcription
            self.sep = sep
    
    async def get_current_state(self) -> Dict[str, Any]:
        async with self.lock:
            current = time.time()
            remaining = 0.0
            
            if self.end_buffer > 0:
                remaining = max(0, round(current - self.beg_loop - self.end_buffer, 2))
            
            return {
                "tokens": self.tokens.copy(),
                "new_committed_tokens": self.new_committed_tokens.copy(),
                "buffer_transcription": self.buffer_transcription,
                "end_buffer": self.end_buffer,
                "sep": self.sep,
                "remaining_time_transcription": remaining,
                "user_id": self.user_id,
                "record_id": self.record_id,
                "speaker_segments": self.speaker_segments.copy(),
            }
    
    async def reset(self):
        async with self.lock:
            self.tokens = []
            self.new_committed_tokens = []
            self.buffer_transcription = ""
            self.end_buffer = 0.0
            self.full_transcription = ""
            self.beg_loop = time.time()
            self.last_response_content = ""
            self.user_id = ""
            self.record_id = ""
            self.speaker_segments = []
    
    async def update_id(self, user_id, record_id):
        async with self.lock:
            self.user_id = user_id
            self.record_id = record_id
    
    async def update_speakers(self, speaker_segments):
        async with self.lock:
            self.speaker_segments = speaker_segments


@dataclass
class StoredState:
    """Stored state for a record"""
    shared_state: SharedState = field(default_factory=SharedState)
    pcm_buffer: bytearray = field(default_factory=bytearray)
    transcription_queue: asyncio.Queue = field(default_factory=asyncio.Queue)
    online: Any = None


class SessionManager:
    """Manages multiple sessions"""
    
    def __init__(self, max_concurrent: int = 4):
        self.sessions: Dict[str, StoredState] = {}
        self.max_concurrent = max_concurrent
        self.gpu_semaphore = asyncio.Semaphore(max_concurrent)
        self.lock = asyncio.Lock()
    
    async def create_session(self, record_id: str, online: Any) -> StoredState:
        async with self.lock:
            if record_id in self.sessions:
                return self.sessions[record_id]
            
            shared = SharedState()
            stored = StoredState(online=online, shared_state=shared)
            self.sessions[record_id] = stored
            
            return stored
    
    async def get_session(self, record_id: str) -> Optional[StoredState]:
        async with self.lock:
            return self.sessions.get(record_id)
    
    async def remove_session(self, record_id: str):
        async with self.lock:
            if record_id in self.sessions:
                await self.sessions[record_id].shared_state.reset()
                del self.sessions[record_id]
    
    async def clear_all(self):
        async with self.lock:
            for stored in self.sessions.values():
                await stored.shared_state.reset()
            self.sessions.clear()


_session_manager: Optional[SessionManager] = None


def get_session_manager() -> SessionManager:
    global _session_manager
    if _session_manager is None:
        _session_manager = SessionManager()
    return _session_manager


def set_session_manager(manager: SessionManager):
    global _session_manager
    _session_manager = manager