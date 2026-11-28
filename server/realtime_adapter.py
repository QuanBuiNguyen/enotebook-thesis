"""
Realtime Adapter - Bridge between RealtimeTranscriber and WebSocket server

Bridge between RealtimeTranscriber and WebSocket server.
"""

import asyncio
import logging
import os
from abc import ABC, abstractmethod
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional, Tuple

import numpy as np

logger = logging.getLogger(__name__)


@dataclass
class TranscriptionOutput:
    """Unified transcription output"""

    committed_tokens: List[Any] = field(default_factory=list)
    buffer_text: str = ""
    speakers: Optional[List[Dict[str, Any]]] = None
    latency_ms: float = 0.0
    is_final: bool = False
    idle_break: bool = False
    auto_turn_boundary: bool = False
    auto_speaker: Optional[str] = None


class TranscriptionAdapter(ABC):
    """Abstract adapter for transcription engines"""

    @abstractmethod
    async def insert_audio(self, audio: np.ndarray, metadata: Optional[Dict] = None):
        """Insert audio chunk"""
        pass

    @abstractmethod
    async def process(self) -> TranscriptionOutput:
        """Process and return transcription output"""
        pass

    @abstractmethod
    async def finish(self) -> TranscriptionOutput:
        """Finalize transcription"""
        pass

    @abstractmethod
    async def reset(self):
        """Reset session state"""
        pass


class RealtimeTranscriberAdapter(TranscriptionAdapter):
    """Adapter for new RealtimeTranscriber engine"""

    def __init__(
        self,
        asr_backend,
        session_id: str,
        user_id: Optional[str] = None,
        record_id: Optional[str] = None,
        org_id: int = 0,
        language: str = "vi",
        enable_diarization: bool = False,
        use_vad: bool = True,
        use_dedup: bool = True,
        use_enhancement: bool = False,
        use_postprocess: bool = False,
        postprocess_model: str = "tourmii",
        vad_threshold: float = 0.38,
        chunk_size: float = 3.0,
    chunk_floor: float = 3.0,
        min_chunk_size: float = 0.6,
        buffer_max_duration: float = 6.0,
        chunk_overlap: float = 0.4,
        silence_threshold: float = 0.5,
        force_commit_timeout: float = 2.5,
        use_dual_model: bool = False,
        gipformer_backend=None,
        dual_model_strategy: str = "cohere",
        diarization_interval: float = 8.0,
        diarization_min_audio: float = 5.0,
        diarization_overlap: float = 6.0,
        min_speakers: int = 0,
        max_speakers: int = 0,
        dedup_min_ngram: int = 2,
        dedup_max_ngram: int = 15,
        dedup_overlap: float = 0.5,
        diarization_processor=None,
        phrase_list: Optional[List[str]] = None,
    ):
        """Initialize adapter with RealtimeTranscriber"""
        from cohere_asr.realtime_transcriber import RealtimeConfig, RealtimeTranscriber

        self.session_id = session_id
        self.user_id = user_id
        self.record_id = record_id
        self.org_id = org_id
        self.language = language
        self.use_postprocess = use_postprocess
        self.postprocess_model = postprocess_model

        config = RealtimeConfig(
            enable_diarization=enable_diarization,
            diarization_interval=diarization_interval,
            diarization_min_audio=diarization_min_audio,
            diarization_overlap=diarization_overlap,
            min_speakers=min_speakers,
            max_speakers=max_speakers,
            dedup_min_ngram=dedup_min_ngram,
            dedup_max_ngram=dedup_max_ngram,
            speaker_memory_org_id=org_id,
            use_vad=use_vad,
            use_dedup=use_dedup,
            use_enhancement=use_enhancement,
            vad_threshold=vad_threshold,
            max_chunk_size=chunk_size,
            chunk_floor=float(chunk_floor) if chunk_floor else 3.0,
            min_chunk_size=min_chunk_size,
            chunk_overlap=chunk_overlap,
            silence_threshold=silence_threshold,
            buffer_max_duration=buffer_max_duration,
            force_commit_timeout=force_commit_timeout,
            phrase_list=phrase_list or [],
        )

        # Realtime uses a single model; legacy dual strategies forced to cohere
        transcription_engine = None
        if use_dual_model and gipformer_backend is not None:
            from cohere_asr.transcription_engine import DualModelTranscriptionEngine
            from cohere_asr.dual_model_engine import STRATEGIES
            if dual_model_strategy not in STRATEGIES:
                dual_model_strategy = "cohere"
            if dual_model_strategy.startswith("dual_"):
                logger.info(f"Realtime uses single model; forcing strategy {dual_model_strategy!r} → 'cohere'")
                dual_model_strategy = "cohere"
            transcription_engine = DualModelTranscriptionEngine(
                cohere_backend=asr_backend,
                gipformer_backend=gipformer_backend,
                strategy=dual_model_strategy,
            )
            logger.info(f"DualModelTranscriptionEngine enabled for session {session_id} (strategy={dual_model_strategy})")

        self.transcriber = RealtimeTranscriber(
            asr_backend=asr_backend,
            session_id=session_id,
            config=config,
            user_id=user_id,
            record_id=record_id,
            language=language,
            transcription_engine=transcription_engine,
            diarization_processor=diarization_processor,
        )

        self.last_committed_text = ""
        self.last_buffer_text = ""
        self._finished = False
        self._refinement_started = False

        logger.info(
            f"RealtimeTranscriberAdapter initialized: {session_id}, "
            f"chunk_size={chunk_size}s, min_chunk={min_chunk_size}s, "
            f"overlap={chunk_overlap}s, buffer_max={buffer_max_duration}s, "
            f"vad={vad_threshold}, timeout={force_commit_timeout}s, "
            f"use_vad={use_vad}, use_dedup={use_dedup}"
        )

    async def insert_audio(self, audio: np.ndarray, metadata: Optional[Dict] = None):
        """Insert audio chunk into transcriber"""
        try:
            self.transcriber.insert_audio(audio, metadata)
            if not self._refinement_started:
                self._refinement_started = True
                await self.transcriber.start_refinement_loop()
        except Exception as e:
            logger.error(f"Error inserting audio: {e}")
            raise

    async def process(self) -> TranscriptionOutput:
        """Process audio and return transcription"""
        try:
            result = await self.transcriber.process_iter()

            if result is None:
                return TranscriptionOutput(
                    committed_tokens=[],
                    buffer_text=self.last_buffer_text,
                    speakers=None,
                    latency_ms=0.0,
                    is_final=False,
                    idle_break=False,
                )

            # Extract committed tokens
            committed_tokens = result.segments if hasattr(result, "segments") else []
            buffer_text = result.buffer_text if hasattr(result, "buffer_text") else ""
            speakers = result.speakers if hasattr(result, "speakers") else None
            latency_ms = result.latency_ms if hasattr(result, "latency_ms") else 0.0
            idle_break = result.idle_break if hasattr(result, "idle_break") else False
            auto_turn_boundary = result.auto_turn_boundary if hasattr(result, "auto_turn_boundary") else False
            auto_speaker = result.auto_speaker if hasattr(result, "auto_speaker") else None

            # Update last state
            self.last_buffer_text = "" if idle_break else buffer_text

            return TranscriptionOutput(
                committed_tokens=committed_tokens,
                buffer_text=buffer_text,
                speakers=speakers,
                latency_ms=latency_ms,
                is_final=False,
                idle_break=idle_break,
                auto_turn_boundary=auto_turn_boundary,
                auto_speaker=auto_speaker,
            )
        except Exception as e:
            logger.error(f"Error processing audio: {e}")
            return TranscriptionOutput(
                committed_tokens=[],
                buffer_text="",
                speakers=None,
                latency_ms=0.0,
                is_final=False,
                idle_break=False,
            )

    async def finish(self) -> TranscriptionOutput:
        """Finalize transcription"""
        if self._finished:
            # Already finalized (e.g. explicit finalized flag + remove_session
            # cleanup both calling finish) — return empty final output instead
            # of re-running on a reset transcriber.
            return TranscriptionOutput(
                committed_tokens=[],
                buffer_text="",
                speakers=None,
                latency_ms=0.0,
                is_final=True,
            )
        self._finished = True
        try:
            await self.transcriber.stop_refinement_loop()
            result = await self.transcriber.finish()

            committed_tokens = result.segments if hasattr(result, "segments") else []
            buffer_text = result.buffer_text if hasattr(result, "buffer_text") else ""
            speakers = result.speakers if hasattr(result, "speakers") else None

            return TranscriptionOutput(
                committed_tokens=committed_tokens,
                buffer_text=buffer_text,
                speakers=speakers,
                latency_ms=0.0,
                is_final=True,
            )
        except Exception as e:
            logger.error(f"Error finishing transcription: {e}")
            return TranscriptionOutput(
                committed_tokens=[],
                buffer_text="",
                speakers=None,
                latency_ms=0.0,
                is_final=True,
            )

    async def reset(self):
        """Reset session"""
        try:
            self.transcriber.reset()
            self.last_committed_text = ""
            self.last_buffer_text = ""
        except Exception as e:
            logger.error(f"Error resetting session: {e}")


def create_adapter(
    asr_backend,
    session_id: str,
    user_id: Optional[str] = None,
    record_id: Optional[str] = None,
    org_id: int = 0,
    language: str = "vi",
    enable_diarization: bool = False,
    use_vad: bool = True,
    use_dedup: bool = True,
    use_enhancement: bool = False,
    use_postprocess: bool = False,
    postprocess_model: str = "tourmii",
    vad_threshold: float = 0.38,
    chunk_size: float = 3.0,
    chunk_floor: float = 3.0,
    min_chunk_size: float = 0.6,
    buffer_max_duration: float = 6.0,
    chunk_overlap: float = 0.4,
    silence_threshold: float = 0.5,
    force_commit_timeout: float = 2.5,
    use_dual_model: bool = False,
    gipformer_backend=None,
    dual_model_strategy: str = "cohere",
    diarization_interval: float = 8.0,
    diarization_min_audio: float = 5.0,
    diarization_overlap: float = 6.0,
    min_speakers: int = 0,
    max_speakers: int = 0,
    dedup_min_ngram: int = 2,
    dedup_max_ngram: int = 15,
    dedup_overlap: float = 0.5,
    diarization_processor=None,
    phrase_list: Optional[List[str]] = None,
    engine: Optional[str] = None,
) -> TranscriptionAdapter:
    """
    Factory function to create RealtimeTranscriberAdapter.

    Args:
        asr_backend: ASR model backend
        session_id: Session identifier
        user_id: User identifier
        record_id: Record identifier
        language: Language code
        enable_diarization: Enable speaker diarization
        use_vad: Enable Voice Activity Detection
        use_dedup: Enable Deduplication
        use_enhancement: Enable Audio Enhancement
        use_postprocess: Enable post-processing (ViBert/Tourmii)
        postprocess_model: Post-processing model ("tourmii" or "tourmii")
        vad_threshold: VAD sensitivity
        chunk_size: Target chunk duration
        min_chunk_size: Minimum chunk duration
        buffer_max_duration: Max audio buffer before forced flush
        chunk_overlap: Overlap between consecutive chunks
        silence_threshold: Silence gap threshold for VAD chunking
        force_commit_timeout: Max pending token hold time
        diarization_interval: Seconds between diarization runs
        diarization_min_audio: Minimum audio duration before first diarization

    Returns:
        TranscriptionAdapter instance
    """
    # Chọn tầng xem trực tiếp: mặc định giữ đường cũ (cohere), bật Nemotron bằng biến môi trường
    # ENOTEBOOK_ASR_ENGINE=nemotron hoặc tham số engine của phiên (metadata khung đầu gửi lên).
    selected = (engine or os.environ.get("ENOTEBOOK_ASR_ENGINE", "cohere") or "cohere").strip().lower()
    engine = selected
    if selected in ("nemotron", "nemotron-streaming", "sherpa"):
        from server.nemotron_adapter import NemotronStreamingAdapter

        return NemotronStreamingAdapter(
            session_id=session_id,
            user_id=user_id,
            record_id=record_id,
            org_id=org_id,
            language=language,
            model_dir=os.environ.get("SHERPA_MODEL_DIR") or None,
        )

    return RealtimeTranscriberAdapter(
        asr_backend=asr_backend,
        session_id=session_id,
        user_id=user_id,
        record_id=record_id,
        org_id=org_id,
        language=language,
        enable_diarization=enable_diarization,
        use_vad=use_vad,
        use_dedup=use_dedup,
        use_enhancement=use_enhancement,
        use_postprocess=use_postprocess,
        postprocess_model=postprocess_model,
        vad_threshold=vad_threshold,
        chunk_size=chunk_size,
        min_chunk_size=min_chunk_size,
        buffer_max_duration=buffer_max_duration,
        chunk_overlap=chunk_overlap,
        silence_threshold=silence_threshold,
        force_commit_timeout=force_commit_timeout,
        use_dual_model=use_dual_model,
        gipformer_backend=gipformer_backend,
        dual_model_strategy=dual_model_strategy,
        diarization_interval=diarization_interval,
        diarization_min_audio=diarization_min_audio,
        diarization_overlap=diarization_overlap,
        min_speakers=min_speakers,
        max_speakers=max_speakers,
        dedup_min_ngram=dedup_min_ngram,
        dedup_max_ngram=dedup_max_ngram,
        dedup_overlap=dedup_overlap,
        diarization_processor=diarization_processor,
        phrase_list=phrase_list,
    )
