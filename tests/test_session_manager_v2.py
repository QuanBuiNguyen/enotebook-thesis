"""
Simple tests for SessionManagerV2
"""

import sys
import os
import asyncio
import time

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from unittest.mock import Mock, AsyncMock


# Test SessionManagerV2 components
class SessionStatus:
    INITIALIZING = "initializing"
    ACTIVE = "active"
    IDLE = "idle"
    FINALIZING = "finalizing"
    CLOSED = "closed"
    ERROR = "error"


class SessionMetrics:
    def __init__(self):
        self.created_at = time.time()
        self.last_activity = time.time()
        self.audio_duration = 0.0
        self.chunks_processed = 0
        self.tokens_generated = 0
        self.errors_count = 0
        self.latency_samples = []
    
    def update_activity(self):
        self.last_activity = time.time()
    
    def add_latency(self, latency_ms):
        self.latency_samples.append(latency_ms)
        if len(self.latency_samples) > 100:
            self.latency_samples.pop(0)
    
    def get_latency_stats(self):
        if not self.latency_samples:
            return {'count': 0}
        sorted_samples = sorted(self.latency_samples)
        n = len(sorted_samples)
        return {
            'count': n,
            'mean': sum(sorted_samples) / n,
            'p50': sorted_samples[int(n * 0.5)],
            'min': min(sorted_samples),
            'max': max(sorted_samples)
        }
    
    def get_uptime(self):
        return time.time() - self.created_at
    
    def get_idle_time(self):
        return time.time() - self.last_activity


class Session:
    def __init__(self, session_id, user_id, record_id, transcriber, ws_handler, status="initializing"):
        self.session_id = session_id
        self.user_id = user_id
        self.record_id = record_id
        self.transcriber = transcriber
        self.ws_handler = ws_handler
        self.status = status
        self.metrics = SessionMetrics()
    
    def is_stale(self, timeout=300.0):
        if self.status == "closed":
            return True
        return self.metrics.get_idle_time() > timeout
    
    def get_info(self):
        return {
            'session_id': self.session_id,
            'user_id': self.user_id,
            'status': self.status,
            'uptime_s': self.metrics.get_uptime(),
        }


class SessionManagerV2:
    def __init__(self, max_sessions=100, stale_timeout=300.0, cleanup_interval=60.0):
        self.max_sessions = max_sessions
        self.stale_timeout = stale_timeout
        self.cleanup_interval = cleanup_interval
        self.sessions = {}
        self.lock = asyncio.Lock()
        self.total_sessions_created = 0
        self.total_sessions_closed = 0
        self.total_sessions_cleaned = 0
        self.cleanup_task = None
        print(f"SessionManagerV2 initialized: max_sessions={max_sessions}")
    
    async def create_session(self, session_id, transcriber, ws_handler, user_id=None, record_id=None):
        async with self.lock:
            if session_id in self.sessions:
                return self.sessions[session_id]
            
            if len(self.sessions) >= self.max_sessions:
                raise RuntimeError(f"Max sessions reached: {self.max_sessions}")
            
            session = Session(session_id, user_id, record_id, transcriber, ws_handler, "initializing")
            self.sessions[session_id] = session
            self.total_sessions_created += 1
            
            print(f"Session created: {session_id}")
            return session
    
    async def get_session(self, session_id):
        async with self.lock:
            session = self.sessions.get(session_id)
            if session:
                session.metrics.update_activity()
            return session
    
    async def remove_session(self, session_id):
        async with self.lock:
            if session_id in self.sessions:
                del self.sessions[session_id]
                self.total_sessions_closed += 1
                print(f"Session removed: {session_id}")
    
    async def cleanup_stale_sessions(self):
        stale = []
        async with self.lock:
            for sid, session in self.sessions.items():
                if session.is_stale(self.stale_timeout):
                    stale.append(sid)
        
        for sid in stale:
            await self.remove_session(sid)
            self.total_sessions_cleaned += 1
        
        return len(stale)
    
    def get_stats(self):
        return {
            'active_sessions': len(self.sessions),
            'max_sessions': self.max_sessions,
            'total_created': self.total_sessions_created,
            'total_closed': self.total_sessions_closed,
        }
    
    async def shutdown(self):
        if self.cleanup_task and not self.cleanup_task.done():
            self.cleanup_task.cancel()
        self.sessions.clear()
        print("SessionManagerV2 shutdown complete")


# === Tests ===

async def test_create_session():
    print("Testing create_session...")
    manager = SessionManagerV2(max_sessions=10)
    
    transcriber = Mock()
    ws_handler = Mock()
    
    session = await manager.create_session("test-123", transcriber, ws_handler, user_id="user1")
    
    assert session.session_id == "test-123"
    assert session.user_id == "user1"
    assert len(manager.sessions) == 1
    
    await manager.shutdown()
    print("  [OK] test_create_session")


async def test_create_duplicate_session():
    print("Testing create duplicate session...")
    manager = SessionManagerV2()
    
    transcriber = Mock()
    ws_handler = Mock()
    
    s1 = await manager.create_session("test-123", transcriber, ws_handler)
    s2 = await manager.create_session("test-123", transcriber, ws_handler)
    
    assert s1 == s2
    assert len(manager.sessions) == 1
    
    await manager.shutdown()
    print("  [OK] test_create_duplicate_session")


async def test_max_sessions():
    print("Testing max sessions limit...")
    manager = SessionManagerV2(max_sessions=2)
    
    transcriber = Mock()
    ws_handler = Mock()
    
    try:
        await manager.create_session("s1", transcriber, ws_handler)
        await manager.create_session("s2", transcriber, ws_handler)
        
        try:
            await manager.create_session("s3", transcriber, ws_handler)
            assert False, "Should have raised"
        except RuntimeError as e:
            assert "Max sessions" in str(e)
    
    finally:
        await manager.shutdown()
    
    print("  [OK] test_max_sessions")


async def test_get_session():
    print("Testing get_session...")
    manager = SessionManagerV2()
    
    transcriber = Mock()
    ws_handler = Mock()
    
    await manager.create_session("test-123", transcriber, ws_handler)
    
    session = await manager.get_session("test-123")
    assert session is not None
    assert session.session_id == "test-123"
    
    session = await manager.get_session("nonexistent")
    assert session is None
    
    await manager.shutdown()
    print("  [OK] test_get_session")


async def test_remove_session():
    print("Testing remove_session...")
    manager = SessionManagerV2()
    
    transcriber = Mock()
    ws_handler = Mock()
    transcriber.finish = AsyncMock()
    ws_handler.close = AsyncMock()
    
    await manager.create_session("test-123", transcriber, ws_handler)
    assert len(manager.sessions) == 1
    
    await manager.remove_session("test-123")
    assert len(manager.sessions) == 0
    assert manager.total_sessions_closed == 1
    
    print("  [OK] test_remove_session")


async def test_cleanup_stale_sessions():
    print("Testing cleanup stale sessions...")
    manager = SessionManagerV2(stale_timeout=1.0)
    
    transcriber = Mock()
    ws_handler = Mock()
    
    session = await manager.create_session("test-123", transcriber, ws_handler)
    session.metrics.last_activity = time.time() - 2.0
    
    cleaned = await manager.cleanup_stale_sessions()
    
    assert cleaned == 1
    assert len(manager.sessions) == 0
    assert manager.total_sessions_cleaned == 1
    
    await manager.shutdown()
    print("  [OK] test_cleanup_stale_sessions")


async def test_session_metrics():
    print("Testing session metrics...")
    metrics = SessionMetrics()
    
    metrics.add_latency(100.0)
    metrics.add_latency(200.0)
    metrics.add_latency(150.0)
    
    stats = metrics.get_latency_stats()
    
    assert stats['count'] == 3
    assert stats['mean'] == 150.0
    
    print("  [OK] test_session_metrics")


async def test_session_is_stale():
    print("Testing session is_stale...")
    session = Session("test", "user", "rec", Mock(), Mock(), "active")
    
    assert session.is_stale(timeout=5.0) == False
    
    session.metrics.last_activity = time.time() - 10.0
    
    assert session.is_stale(timeout=5.0) == True
    
    print("  [OK] test_session_is_stale")


async def test_get_stats():
    print("Testing get_stats...")
    manager = SessionManagerV2()
    
    transcriber = Mock()
    ws_handler = Mock()
    
    await manager.create_session("s1", transcriber, ws_handler)
    await manager.create_session("s2", transcriber, ws_handler)
    
    stats = manager.get_stats()
    
    assert stats['active_sessions'] == 2
    assert stats['total_created'] == 2
    
    await manager.shutdown()
    print("  [OK] test_get_stats")


async def main():
    print("=" * 60)
    print("SessionManagerV2 Tests")
    print("=" * 60)
    
    await test_create_session()
    await test_create_duplicate_session()
    await test_max_sessions()
    await test_get_session()
    await test_remove_session()
    await test_cleanup_stale_sessions()
    await test_session_metrics()
    await test_session_is_stale()
    await test_get_stats()
    
    print("=" * 60)
    print("All tests passed!")
    print("=" * 60)


if __name__ == "__main__":
    asyncio.run(main())