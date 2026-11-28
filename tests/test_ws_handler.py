"""
Unit tests for WSHandler
"""

import pytest
import json
import struct
import asyncio
import numpy as np
from unittest.mock import Mock, AsyncMock
from fastapi import WebSocket

from server.ws_handler import (
    WSHandler,
    AudioMessage,
    MessageType,
    FlowControlStatus
)


@pytest.fixture
def mock_websocket():
    """Create mock WebSocket"""
    ws = Mock(spec=WebSocket)
    ws.receive_bytes = AsyncMock()
    ws.send_json = AsyncMock()
    ws.close = AsyncMock()
    return ws


def create_audio_message_bytes(audio: np.ndarray, metadata: dict) -> bytes:
    """Helper to create binary audio message"""
    metadata_json = json.dumps(metadata).encode('utf-8')
    metadata_length = len(metadata_json)
    
    audio_int16 = (audio * 32768).astype(np.int16)
    audio_bytes = audio_int16.tobytes()
    
    return struct.pack('<I', metadata_length) + metadata_json + audio_bytes


def test_ws_handler_initialization(mock_websocket):
    """Test WSHandler initialization"""
    handler = WSHandler(mock_websocket, max_queue_size=20)
    
    assert handler.websocket == mock_websocket
    assert handler.max_queue_size == 20
    assert handler.queue_size == 0
    assert handler.current_flow_status == FlowControlStatus.GREEN


@pytest.mark.asyncio
async def test_receive_audio_message(mock_websocket):
    """Test receiving audio message"""
    handler = WSHandler(mock_websocket)
    
    audio = np.random.randn(1600).astype(np.float32) * 0.1
    metadata = {'sampleRate': 16000, 'record_id': 'test-123'}
    message_bytes = create_audio_message_bytes(audio, metadata)
    
    mock_websocket.receive_bytes.return_value = message_bytes
    
    audio_msg = await handler.receive_audio_message()
    
    assert audio_msg is not None
    assert isinstance(audio_msg, AudioMessage)
    assert len(audio_msg.audio) == 1600
    assert audio_msg.metadata['sampleRate'] == 16000
    assert handler.queue_size == 1


@pytest.mark.asyncio
async def test_receive_audio_message_invalid(mock_websocket):
    """Test receiving invalid audio message"""
    handler = WSHandler(mock_websocket)
    
    mock_websocket.receive_bytes.return_value = b'short'
    
    audio_msg = await handler.receive_audio_message()
    
    assert audio_msg is None
    assert mock_websocket.send_json.called


@pytest.mark.asyncio
async def test_send_transcription(mock_websocket):
    """Test sending transcription result"""
    handler = WSHandler(mock_websocket)
    handler.queue_size = 5
    
    await handler.send_transcription(
        committed_text="hello world",
        buffer_text="test",
        segments=[],
        speakers=None,
        latency_ms=123.4
    )
    
    assert mock_websocket.send_json.called
    call_args = mock_websocket.send_json.call_args[0][0]
    
    assert call_args['type'] == 'transcription'
    assert call_args['committed_text'] == "hello world"
    assert call_args['latency_ms'] == 123.4
    assert handler.queue_size == 4


@pytest.mark.asyncio
async def test_send_status(mock_websocket):
    """Test sending status message"""
    handler = WSHandler(mock_websocket)
    
    await handler.send_status("processing", {"progress": 50})
    
    assert mock_websocket.send_json.called
    call_args = mock_websocket.send_json.call_args[0][0]
    assert call_args['status'] == "processing"


@pytest.mark.asyncio
async def test_send_flow_control(mock_websocket):
    """Test sending flow control message"""
    handler = WSHandler(mock_websocket)
    handler.queue_size = 18
    
    await handler.send_flow_control("slow_down", "queue filling up")
    
    assert mock_websocket.send_json.called
    call_args = mock_websocket.send_json.call_args[0][0]
    assert call_args['action'] == "slow_down"


@pytest.mark.asyncio
async def test_send_error(mock_websocket):
    """Test sending error message"""
    handler = WSHandler(mock_websocket)
    
    await handler.send_error("Test error", error_code="TEST_ERROR")
    
    assert mock_websocket.send_json.called
    call_args = mock_websocket.send_json.call_args[0][0]
    assert call_args['error'] == "Test error"


def test_check_backpressure_green(mock_websocket):
    """Test backpressure green"""
    handler = WSHandler(mock_websocket, max_queue_size=20, backpressure_threshold=15)
    handler.queue_size = 10
    
    action = handler.check_backpressure()
    
    assert action is None
    assert handler.current_flow_status == FlowControlStatus.GREEN


def test_check_backpressure_yellow(mock_websocket):
    """Test backpressure yellow"""
    handler = WSHandler(mock_websocket, max_queue_size=20, backpressure_threshold=15)
    handler.queue_size = 16
    
    action = handler.check_backpressure()
    
    assert action == "slow_down"
    assert handler.current_flow_status == FlowControlStatus.YELLOW


def test_check_backpressure_red(mock_websocket):
    """Test backpressure red"""
    handler = WSHandler(mock_websocket, max_queue_size=20, backpressure_threshold=15)
    handler.queue_size = 21
    
    action = handler.check_backpressure()
    
    assert action == "pause"
    assert handler.current_flow_status == FlowControlStatus.RED


def test_get_recommended_interval(mock_websocket):
    """Test recommended interval"""
    handler = WSHandler(mock_websocket, max_queue_size=20, backpressure_threshold=15)
    
    handler.queue_size = 10
    assert handler._get_recommended_interval() == 500
    
    handler.queue_size = 16
    assert handler._get_recommended_interval() == 1000
    
    handler.queue_size = 21
    assert handler._get_recommended_interval() == 2000


@pytest.mark.asyncio
async def test_close(mock_websocket):
    """Test closing"""
    handler = WSHandler(mock_websocket)
    
    await handler.close("test completed")
    
    assert mock_websocket.send_json.called
    assert mock_websocket.close.called


def test_get_stats(mock_websocket):
    """Test getting stats"""
    handler = WSHandler(mock_websocket)
    handler.total_messages_received = 100
    handler.total_messages_sent = 95
    
    stats = handler.get_stats()
    
    assert stats['messages_received'] == 100
    assert stats['messages_sent'] == 95
    assert 'flow_status' in stats


if __name__ == "__main__":
    pytest.main([__file__, "-v"])