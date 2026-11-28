"""Adapter nối bộ phiên âm streaming Nemotron vào server WebSocket.

Chọn bằng biến môi trường `ENOTEBOOK_ASR_ENGINE=nemotron` (mặc định `cohere` = giữ nguyên đường cũ),
hoặc bằng tham số `engine` truyền từ phiên (metadata khung đầu).

Hợp đồng giữ nguyên như adapter cũ: `insert_audio` / `process` / `finish` / `reset`, và thuộc tính
`.transcriber` để server dùng cho việc chuyển lượt thủ công (`flush_pending_audio`, `force_commit_turn`,
`token_committer.seed_context`).
"""
from __future__ import annotations

import logging
import os
from typing import Any, Dict, Optional

import numpy as np

from cohere_asr.nemotron_transcriber import NemotronStreamingTranscriber
from server.realtime_adapter import TranscriptionAdapter, TranscriptionOutput

logger = logging.getLogger(__name__)


class NemotronStreamingAdapter(TranscriptionAdapter):
    """Bọc `NemotronStreamingTranscriber` theo đúng hợp đồng `TranscriptionAdapter`."""

    def __init__(
        self,
        session_id: str,
        user_id: Optional[str] = None,
        record_id: Optional[str] = None,
        org_id: int = 0,
        language: str = "vi",
        model_dir: Optional[str] = None,
        num_threads: int = 8,
        **kwargs: Any,
    ) -> None:
        self.session_id = session_id
        self.user_id = user_id
        self.record_id = record_id
        self.org_id = org_id
        self.language = language or "vi"
        self.transcriber = NemotronStreamingTranscriber(
            model_dir=model_dir or os.environ.get("SHERPA_MODEL_DIR", ""),
            language=self.language,
            num_threads=num_threads,
        )
        self.last_buffer_text = ""
        self._finished = False
        logger.info(
            "NemotronStreamingAdapter khởi tạo: phiên=%s model=%s ngôn ngữ=%s",
            session_id, self.transcriber.model_dir, self.language,
        )

    async def insert_audio(self, audio: np.ndarray, metadata: Optional[Dict] = None) -> None:
        self.transcriber.insert_audio(audio, metadata)

    async def process(self) -> TranscriptionOutput:
        try:
            result = await self.transcriber.process_iter()
            if result is None:
                return TranscriptionOutput(
                    committed_tokens=[], buffer_text=self.last_buffer_text, speakers=None,
                    latency_ms=0.0, is_final=False, idle_break=False,
                )
            idle_break = bool(getattr(result, "idle_break", False))
            buffer_text = getattr(result, "buffer_text", "") or ""
            self.last_buffer_text = "" if idle_break else buffer_text
            return TranscriptionOutput(
                committed_tokens=getattr(result, "segments", []) or [],
                buffer_text=buffer_text,
                speakers=getattr(result, "speakers", None),
                latency_ms=getattr(result, "latency_ms", 0.0),
                is_final=False,
                idle_break=idle_break,
                auto_turn_boundary=getattr(result, "auto_turn_boundary", False),
                auto_speaker=getattr(result, "auto_speaker", None),
            )
        except Exception as exc:  # không để một lỗi nhỏ giết cả phiên
            logger.error("Lỗi xử lý Nemotron: %s", exc)
            return TranscriptionOutput(
                committed_tokens=[], buffer_text="", speakers=None,
                latency_ms=0.0, is_final=False, idle_break=False,
            )

    async def finish(self) -> TranscriptionOutput:
        if self._finished:
            return TranscriptionOutput(committed_tokens=[], buffer_text="", speakers=None, latency_ms=0.0, is_final=True)
        self._finished = True
        try:
            result = await self.transcriber.finish()
            return TranscriptionOutput(
                committed_tokens=getattr(result, "segments", []) or [],
                buffer_text=getattr(result, "buffer_text", "") or "",
                speakers=getattr(result, "speakers", None),
                latency_ms=0.0,
                is_final=True,
            )
        except Exception as exc:
            logger.error("Lỗi chốt phiên Nemotron: %s", exc)
            return TranscriptionOutput(committed_tokens=[], buffer_text="", speakers=None, latency_ms=0.0, is_final=True)

    async def reset(self) -> None:
        try:
            self.transcriber.reset()
            self.last_buffer_text = ""
        except Exception as exc:
            logger.error("Lỗi đặt lại phiên Nemotron: %s", exc)
