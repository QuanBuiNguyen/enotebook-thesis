"""
Session Manager v2 - Enhanced session lifecycle and metrics
"""

import asyncio
import time
import logging
from typing import Dict, Optional, Any, List
from dataclasses import dataclass, field
from enum import Enum

logger = logging.getLogger(__name__)


class SessionStatus(Enum):
    INITIALIZING = "initializing"
    ACTIVE = "active"
    IDLE = "idle"
    FINALIZING = "finalizing"
    CLOSED = "closed"
    ERROR = "error"


@dataclass
class SessionMetrics:
    created_at: float = field(default_factory=time.time)
    last_activity: float = field(default_factory=time.time)
    audio_duration: float = 0.0
    chunks_processed: int = 0
    tokens_generated: int = 0
    errors_count: int = 0
    latency_samples: List[float] = field(default_factory=list)
    
    def update_activity(self):
        self.last_activity = time.time()
    
    def add_latency(self, latency_ms: float):
        self.latency_samples.append(latency_ms)
        if len(self.latency_samples) > 100:
            self.latency_samples.pop(0)
    
    def get_latency_stats(self) -> Dict[str, float]:
        if not self.latency_samples:
            return {'count': 0}
        sorted_samples = sorted(self.latency_samples)
        n = len(sorted_samples)
        return {
            'count': n,
            'mean': sum(sorted_samples) / n,
            'p50': sorted_samples[int(n * 0.5)],
            'p95': sorted_samples[int(n * 0.95)] if n > 20 else sorted_samples[-1],
            'min': min(sorted_samples),
            'max': max(sorted_samples)
        }
    
    def get_uptime(self) -> float:
        return time.time() - self.created_at
    
    def get_idle_time(self) -> float:
        return time.time() - self.last_activity


@dataclass
class Session:
    session_id: str
    user_id: Optional[str]
    record_id: Optional[str]
    transcriber: Any
    ws_handler: Any
    status: SessionStatus = SessionStatus.INITIALIZING
    metrics: SessionMetrics = field(default_factory=SessionMetrics)
    
    def is_stale(self, timeout: float = 300.0) -> bool:
        if self.status == SessionStatus.CLOSED:
            return True
        return self.metrics.get_idle_time() > timeout
    
    def get_info(self) -> Dict[str, Any]:
        return {
            'session_id': self.session_id,
            'user_id': self.user_id,
            'record_id': self.record_id,
            'status': self.status.value,
            'uptime_s': self.metrics.get_uptime(),
            'idle_time_s': self.metrics.get_idle_time(),
            'audio_duration_s': self.metrics.audio_duration,
            'chunks_processed': self.metrics.chunks_processed,
            'tokens_generated': self.metrics.tokens_generated,
            'errors_count': self.metrics.errors_count,
            'latency': self.metrics.get_latency_stats()
        }


class SessionManagerV2:
    def __init__(
        self,
        max_sessions: int = 12,
        stale_timeout: float = 300.0,
        cleanup_interval: float = 60.0
    ):
        self.max_sessions = max_sessions
        self.stale_timeout = stale_timeout
        self.cleanup_interval = cleanup_interval
        
        self.sessions: Dict[str, Session] = {}
        self.lock = asyncio.Lock()
        
        self.gpu_semaphore = asyncio.Semaphore(max_sessions)
        
        self.cleanup_task: Optional[asyncio.Task] = None
        
        self.total_sessions_created = 0
        self.total_sessions_closed = 0
        self.total_sessions_cleaned = 0
        
        logger.info(f"SessionManagerV2 initialized: max_sessions={max_sessions}")
    
    async def create_session(
        self,
        session_id: str,
        transcriber: Any,
        ws_handler: Any,
        user_id: Optional[str] = None,
        record_id: Optional[str] = None
    ) -> Session:
        async with self.lock:
            if session_id in self.sessions:
                logger.warning(f"Session already exists: {session_id}")
                return self.sessions[session_id]
            
            if len(self.sessions) >= self.max_sessions:
                raise RuntimeError(f"Max sessions reached: {self.max_sessions}")
            
            session = Session(
                session_id=session_id,
                user_id=user_id,
                record_id=record_id,
                transcriber=transcriber,
                ws_handler=ws_handler,
                status=SessionStatus.INITIALIZING
            )
            
            self.sessions[session_id] = session
            self.total_sessions_created += 1
            
            logger.info(f"Session created: {session_id}")
            
            if self.cleanup_task is None or self.cleanup_task.done():
                self.cleanup_task = asyncio.create_task(self._cleanup_loop())
            
            return session
    
    async def get_session(self, session_id: str) -> Optional[Session]:
        async with self.lock:
            session = self.sessions.get(session_id)
            if session:
                session.metrics.update_activity()
            return session
    
    async def remove_session(self, session_id: str):
        async with self.lock:
            if session_id in self.sessions:
                session = self.sessions[session_id]
                
                try:
                    if session.transcriber is not None:
                        await session.transcriber.finish()
                except Exception as e:
                    logger.error(f"Error finishing transcriber: {e}")
                
                try:
                    await session.ws_handler.close("session_removed")
                except Exception as e:
                    logger.error(f"Error closing WebSocket: {e}")
                
                del self.sessions[session_id]
                self.total_sessions_closed += 1
                
                logger.info(f"Session removed: {session_id}")
    
    async def update_session_status(self, session_id: str, status: SessionStatus):
        async with self.lock:
            if session_id in self.sessions:
                self.sessions[session_id].status = status
                self.sessions[session_id].metrics.update_activity()
    
    async def cleanup_stale_sessions(self) -> int:
        stale_sessions = []
        
        async with self.lock:
            for session_id, session in self.sessions.items():
                if session.is_stale(self.stale_timeout):
                    stale_sessions.append(session_id)
        
        for session_id in stale_sessions:
            logger.warning(f"Cleaning up stale session: {session_id}")
            await self.remove_session(session_id)
            self.total_sessions_cleaned += 1
        
        if stale_sessions:
            logger.info(f"Cleaned up {len(stale_sessions)} stale sessions")
        
        return len(stale_sessions)
    
    async def _cleanup_loop(self):
        logger.info("Cleanup loop started")
        
        try:
            while True:
                await asyncio.sleep(self.cleanup_interval)
                
                if not self.sessions:
                    continue
                
                cleaned = await self.cleanup_stale_sessions()
                
                if cleaned > 0:
                    logger.info(f"Cleanup cycle: {cleaned} sessions cleaned")
                
        except asyncio.CancelledError:
            logger.info("Cleanup loop cancelled")
        except Exception as e:
            logger.error(f"Cleanup loop error: {e}")
    
    async def get_all_sessions(self) -> List[Dict[str, Any]]:
        async with self.lock:
            return [session.get_info() for session in self.sessions.values()]
    
    def get_stats(self) -> Dict[str, Any]:
        return {
            'active_sessions': len(self.sessions),
            'max_sessions': self.max_sessions,
            'total_created': self.total_sessions_created,
            'total_closed': self.total_sessions_closed,
            'total_cleaned': self.total_sessions_cleaned,
            'utilization': len(self.sessions) / self.max_sessions if self.max_sessions > 0 else 0
        }
    
    async def shutdown(self):
        logger.info("Shutting down SessionManagerV2...")
        
        if self.cleanup_task and not self.cleanup_task.done():
            self.cleanup_task.cancel()
            try:
                await asyncio.wait_for(self.cleanup_task, timeout=5.0)
            except asyncio.TimeoutError:
                logger.warning("Cleanup task did not finish in time")
            except asyncio.CancelledError:
                logger.info("Cleanup task cancelled")
        
        session_ids = list(self.sessions.keys())
        for session_id in session_ids:
            try:
                await asyncio.wait_for(
                    self.remove_session(session_id),
                    timeout=5.0
                )
            except asyncio.TimeoutError:
                logger.warning(f"Session {session_id} removal timeout")
            except Exception as e:
                logger.error(f"Error removing session {session_id}: {e}")
        
        logger.info("SessionManagerV2 shutdown complete")


_session_manager_v2: Optional[SessionManagerV2] = None


def get_session_manager_v2() -> SessionManagerV2:
    global _session_manager_v2
    if _session_manager_v2 is None:
        _session_manager_v2 = SessionManagerV2()
    return _session_manager_v2


def set_session_manager_v2(manager: SessionManagerV2):
    global _session_manager_v2
    _session_manager_v2 = manager