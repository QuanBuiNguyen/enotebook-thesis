"""
WebSocket Handler v2 - Enhanced message handling with backpressure

Handles WebSocket protocol, message parsing, and flow control.
"""

import json
import struct
import asyncio
import time
import logging
from typing import Optional, Dict, Any, Tuple
from dataclasses import dataclass
from enum import Enum

import numpy as np
from fastapi import WebSocket, WebSocketDisconnect

logger = logging.getLogger(__name__)

SAMPLING_RATE = 16000


class MessageType(Enum):
    """WebSocket message types"""
    AUDIO = "audio"
    TRANSCRIPTION = "transcription"
    STATUS = "status"
    ERROR = "error"
    FLOW_CONTROL = "flow_control"


@dataclass
class AudioMessage:
    """Parsed audio message"""
    audio: np.ndarray
    metadata: Dict[str, Any]
    timestamp: float


@dataclass
class FlowControlStatus(Enum):
    """Flow control status"""
    GREEN = "green"      # Normal, send freely
    YELLOW = "yellow"   # Slow down
    RED = "red"          # Pause sending


class WSHandler:
    """
    WebSocket message handler with backpressure support.
    
    Handles:
    - Binary message parsing (metadata + audio)
    - Response formatting
    - Flow control messages
    - Error handling
    """
    
    def __init__(
        self,
        websocket: WebSocket,
        max_queue_size: int = 20,
        backpressure_threshold: int = 15,
        connection_timeout: float = 300.0,
        max_message_size: int = 10 * 1024 * 1024
    ):
        """Initialize WebSocket handler."""
        self.websocket = websocket
        self.max_queue_size = max_queue_size
        self.backpressure_threshold = backpressure_threshold
        self.connection_timeout = connection_timeout
        self.max_message_size = max_message_size
        
        self.queue_size = 0
        self.total_messages_received = 0
        self.total_messages_sent = 0
        self.connection_start = time.time()
        self.last_message_time = time.time()
        
        self.current_flow_status = FlowControlStatus.GREEN
        
        logger.info(f"WSHandler initialized: max_queue={max_queue_size}, timeout={connection_timeout}s")
    
    def _is_connected(self) -> bool:
        """Check whether the WebSocket is still connected on both sides.

        Guards against sending on an already-closed socket, which raises
        "Unexpected ASGI message 'websocket.send', after sending
        'websocket.close'" during cleanup (remove_session -> close()).
        """
        try:
            from starlette.websockets import WebSocketState
            return (
                self.websocket.client_state == WebSocketState.CONNECTED
                and self.websocket.application_state == WebSocketState.CONNECTED
            )
        except Exception:
            # If state cannot be determined, assume connected so send/close
            # attempts still happen and are caught by existing try/except.
            return True
    
    async def receive_audio_message(self) -> Optional[AudioMessage]:
        """Receive and parse audio message from WebSocket."""
        try:
            raw_bytes = await asyncio.wait_for(
                self.websocket.receive_bytes(),
                timeout=self.connection_timeout
            )
            
            self.total_messages_received += 1
            self.last_message_time = time.time()
            
            if len(raw_bytes) > self.max_message_size:
                logger.warning(f"Message too large: {len(raw_bytes)} bytes")
                await self.send_error(
                    f"Message too large: {len(raw_bytes)} bytes (max: {self.max_message_size})",
                    error_code="MESSAGE_TOO_LARGE"
                )
                return None
            
            audio_msg = self._parse_audio_message(raw_bytes)
            
            if audio_msg:
                self.queue_size += 1
                logger.debug(f"Received audio: {len(audio_msg.audio)} samples, queue_size={self.queue_size}")
            
            return audio_msg
            
        except asyncio.TimeoutError:
            logger.warning(f"Connection timeout after {self.connection_timeout}s")
            await self.send_error("Connection timeout", error_code="TIMEOUT")
            return None
        except WebSocketDisconnect:
            logger.info("WebSocket disconnected")
            return None
        except Exception as e:
            logger.error(f"Error receiving message: {e}", exc_info=True)
            await self.send_error(str(e))
            return None
    
    def _parse_audio_message(self, raw_bytes: bytes) -> Optional[AudioMessage]:
        """Parse binary audio message."""
        try:
            if len(raw_bytes) < 4:
                raise ValueError("Message too short")
            
            metadata_length = struct.unpack('<I', raw_bytes[:4])[0]
            
            # Security: Validate metadata length to prevent memory exhaustion
            if metadata_length > 1024:  # Max 1KB for metadata
                raise ValueError("Metadata too large")
            
            if len(raw_bytes) < 4 + metadata_length:
                raise ValueError("Incomplete metadata")
            
            metadata = json.loads(raw_bytes[4:4 + metadata_length].decode('utf-8'))
            
            if 'sampleRate' not in metadata:
                raise ValueError("Missing sampleRate in metadata")
            
            audio_bytes = raw_bytes[4 + metadata_length:]
            
            # Security: Validate audio size to prevent memory exhaustion
            max_audio_size = 10 * 1024 * 1024  # 10MB max
            if len(audio_bytes) > max_audio_size:
                raise ValueError(f"Audio too large: {len(audio_bytes)} bytes")
            
            audio_int16 = np.frombuffer(audio_bytes, dtype=np.int16)
            audio_float32 = audio_int16.astype(np.float32) / 32768.0
            
            return AudioMessage(
                audio=audio_float32,
                metadata=metadata,
                timestamp=time.time()
            )
            
        except Exception as e:
            logger.error(f"Failed to parse audio message: {e}")
            return None
    
    async def send_transcription(
        self,
        committed_text: str,
        buffer_text: str,
        segments: list,
        speakers: Optional[list] = None,
        latency_ms: float = 0.0
    ):
        """Send transcription result to client."""
        try:
            response = {
                'type': MessageType.TRANSCRIPTION.value,
                'committed_text': committed_text,
                'buffer_text': buffer_text,
                'segments': segments,
                'speakers': speakers or [],
                'latency_ms': round(latency_ms, 1),
                'timestamp': time.time()
            }
            
            await asyncio.wait_for(
                self.websocket.send_json(response),
                timeout=5.0
            )
            
            self.total_messages_sent += 1
            self.queue_size = max(0, self.queue_size - 1)
            
            logger.debug(f"Sent transcription: {len(committed_text)} chars, latency={latency_ms:.1f}ms")
            
        except asyncio.TimeoutError:
            logger.error(f"Timeout sending transcription (client slow to receive)")
        except Exception as e:
            logger.error(f"Failed to send transcription: {e}")
    
    async def send_status(
        self,
        status: str,
        details: Optional[Dict[str, Any]] = None
    ):
        """Send status message to client."""
        if not self._is_connected():
            logger.debug(f"Skipping status '{status}': WebSocket not connected")
            return
        try:
            response = {
                'type': MessageType.STATUS.value,
                'status': status,
                'details': details or {},
                'timestamp': time.time()
            }
            
            await asyncio.wait_for(
                self.websocket.send_json(response),
                timeout=5.0
            )
            logger.debug(f"Sent status: {status}")
            
        except asyncio.TimeoutError:
            logger.error(f"Timeout sending status (client slow to receive)")
        except Exception as e:
            logger.error(f"Failed to send status: {e}")
    
    async def send_flow_control(self, action: str, reason: str):
        """Send flow control message to client."""
        try:
            response = {
                'type': MessageType.FLOW_CONTROL.value,
                'action': action,
                'reason': reason,
                'queue_size': self.queue_size,
                'recommended_interval_ms': self._get_recommended_interval(),
                'timestamp': time.time()
            }
            
            await asyncio.wait_for(
                self.websocket.send_json(response),
                timeout=5.0
            )
            logger.info(f"Sent flow control: {action} - {reason}")
            
        except asyncio.TimeoutError:
            logger.error(f"Timeout sending flow control (client slow to receive)")
        except Exception as e:
            logger.error(f"Failed to send flow control: {e}")
    
    async def send_error(self, error_message: str, error_code: Optional[str] = None):
        """Send error message to client."""
        try:
            response = {
                'type': MessageType.ERROR.value,
                'error': error_message,
                'error_code': error_code,
                'timestamp': time.time()
            }
            
            await asyncio.wait_for(
                self.websocket.send_json(response),
                timeout=5.0
            )
            logger.error(f"Sent error: {error_message}")
            
        except asyncio.TimeoutError:
            logger.error(f"Timeout sending error (client slow to receive)")
        except Exception as e:
            logger.error(f"Failed to send error: {e}")
    
    def check_backpressure(self) -> Optional[str]:
        """Check if backpressure should be applied."""
        if self.queue_size >= self.max_queue_size:
            self.current_flow_status = FlowControlStatus.RED
            return "pause"
        elif self.queue_size >= self.backpressure_threshold:
            self.current_flow_status = FlowControlStatus.YELLOW
            return "slow_down"
        else:
            self.current_flow_status = FlowControlStatus.GREEN
            return None
    
    def _get_recommended_interval(self) -> int:
        """Get recommended send interval based on queue size."""
        if self.queue_size >= self.max_queue_size:
            return 2000
        elif self.queue_size >= self.backpressure_threshold:
            return 1000
        else:
            return 500
    
    async def close(self, reason: str = "completed"):
        """Close WebSocket connection."""
        if not self._is_connected():
            logger.info(f"WebSocket already closed, skipping close: {reason}")
            return
        try:
            await self.send_status("closing", {"reason": reason})
            await self.websocket.close()
            duration = time.time() - self.connection_start
            logger.info(f"WebSocket closed: {reason}, duration={duration:.1f}s")
        except Exception as e:
            logger.error(f"Error closing WebSocket: {e}")
    
    def get_stats(self) -> Dict[str, Any]:
        """Get handler statistics."""
        return {
            'connection_duration_s': time.time() - self.connection_start,
            'messages_received': self.total_messages_received,
            'messages_sent': self.total_messages_sent,
            'current_queue_size': self.queue_size,
            'flow_status': self.current_flow_status.value,
            'last_message_age_s': time.time() - self.last_message_time
        }