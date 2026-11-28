"""
Realtime Transcriber - Orchestrates all components for streaming transcription

Integrates:
- StreamingSession (state management)
- StreamingVADChunkBuilder (chunking)
- TranscriptionEngine (transcription)
- DeduplicationEngine (dedup)
- TokenCommitter (commitment)
"""

import asyncio
import logging
import threading
import time
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional, Tuple

import numpy as np

from .local_agreement import LocalAgreementCommitter, SegmentSpan

logger = logging.getLogger(__name__)

SAMPLING_RATE = 16000


def format_seconds(seconds: float) -> str:
    total = max(0, int(seconds))
    return f"{total // 3600:02d}:{(total % 3600) // 60:02d}:{total % 60:02d}"


@dataclass
class TranscriptionResult:
    """Result from real-time transcription"""

    committed_text: str
    buffer_text: str
    segments: List[Any] = field(default_factory=list)
    speakers: Optional[List[Dict[str, Any]]] = None
    latency_ms: float = 0.0
    is_final: bool = False
    idle_break: bool = False
    # Auto diarization: phát hiện đổi người nói tự động. Go nhận field này để
    # đóng turn cũ + mở turn mới + chạy tóm tắt từng lượt như chế độ manual.
    auto_turn_boundary: bool = False
    auto_speaker: Optional[str] = None

    def __repr__(self):
        return f"Result(committed={len(self.committed_text)} chars, buffer={len(self.buffer_text)} chars, latency={self.latency_ms:.1f}ms)"


@dataclass
class RealtimeConfig:
    """Configuration for real-time transcription"""

    sample_rate: int = 16000
    amplify_factor: float = 0.9

    min_chunk_size: float = 0.6
    max_chunk_size: float = 1.2
    chunk_overlap: float = 0.4
    # Sàn trần khung. Mặc định 3,0s để phòng họp realtime giữ nguyên hành vi cũ; phiên nào
    # cần chữ hiện sát thời gian hơn (mic tìm kiếm) thì truyền `chunk_floor` nhỏ hơn.
    chunk_floor: float = 3.0

    use_vad: bool = True
    vad_threshold: float = 0.5
    vad_check_interval: float = 0.3
    silence_threshold: float = 0.5

    use_dedup: bool = True
    dedup_min_ngram: int = 2  # chunk_overlap=0.4s ≈ 1-2 từ; ngram>=5 không bao giờ khớp → text lặp
    dedup_max_ngram: int = 15

    use_enhancement: bool = False
    webrtc_auto_gain_dbfs: int = 3
    webrtc_noise_suppression_level: int = 2

    buffer_max_duration: float = 6.0
    min_rms: float = 0.01  # energy gate: reject chunks below this RMS (0.0 = disabled)

    confidence_threshold: float = 0.95
    commit_latency_target: float = 0.3
    force_commit_timeout: float = 2.5

    enable_diarization: bool = False
    diarization_interval: float = 8.0
    diarization_overlap: float = 6.0  # phải >= diarization_min_audio, nếu không buffer sau trim < 5s → should_run luôn False
    diarization_min_audio: float = 5.0
    diarization_max_speakers: int = 10
    min_speakers: int = 0
    max_speakers: int = 0
    enable_speaker_memory: bool = True
    speaker_memory_org_id: int = 0

    use_dual_model: bool = False
    dual_model_strategy: str = "cohere"

    # TẮT mặc định (đo 01/10/2026): vòng "tinh chỉnh" phiên âm lại cửa sổ CUỐI
    # (refinement_window_s = 25s) rồi THAY TOÀN BỘ văn bản đã chốt bằng bản của cửa sổ đó
    # (`_apply_refinement`). Chốt chặn duy nhất là "bản mới ≥ 70% số từ bản cũ", nên mọi nội
    # dung cũ hơn ~25-36 giây bị XOÁ mỗi lần chạy (mỗi 15 giây) — đúng dải mất mát đo được trên
    # đường realtime (mất 10-52% số từ so với đường tệp trên cùng audio). Chỉ bật lại khi cài
    # bản tinh chỉnh CHỈ viết lại phần đuôi tương ứng cửa sổ.
    enable_post_refinement: bool = False
    # ── LocalAgreement-2 (thử nghiệm, mặc định TẮT) ───────────────────────
    # Phiên âm lại một cửa sổ audio đang LỚN DẦN rồi chỉ chốt phần TIỀN TỐ CHUNG của hai
    # giả thuyết liên tiếp (hai lần mô hình "nhất trí" mới chốt) — điểm chốt bám theo nội
    # dung thay vì theo đồng hồ/khoảng lặng. Xem cohere_asr/local_agreement.py.
    enable_local_agreement: bool = False
    la_stride_s: float = 1.5     # cửa sổ lớn thêm ngần này giây thì phiên âm lại
    la_min_s: float = 1.2        # cửa sổ tối thiểu cho lần phiên âm đầu
    la_max_s: float = 12.0       # van xả: quá dài mà chưa đồng thuận thì chốt nốt phần chờ
    # (12s: đường tệp dùng khung 10s đã đo tốt; khung dài hơn chưa có bằng chứng an toàn)
    refinement_interval_s: float = 15.0
    refinement_min_buffer_s: float = 15.0
    refinement_window_s: float = 25.0

    process_interval: float = 0.5

    phrase_list: List[str] = field(default_factory=list)

    def validate(self) -> list[str]:
        """Validate cross-field invariants. Returns list of violations (empty = valid)."""
        errors: list[str] = []

        if self.min_chunk_size > self.max_chunk_size:
            errors.append(
                f"min_chunk_size ({self.min_chunk_size}) > max_chunk_size ({self.max_chunk_size})"
            )
        if self.chunk_overlap >= self.max_chunk_size:
            errors.append(
                f"chunk_overlap ({self.chunk_overlap}) >= max_chunk_size ({self.max_chunk_size})"
            )
        if self.buffer_max_duration < self.min_chunk_size:
            errors.append(
                f"buffer_max_duration ({self.buffer_max_duration}) < min_chunk_size ({self.min_chunk_size})"
            )
        if not 0.0 <= self.vad_threshold <= 1.0:
            errors.append(f"vad_threshold ({self.vad_threshold}) outside [0, 1]")
        if self.dedup_min_ngram > self.dedup_max_ngram:
            errors.append(
                f"dedup_min_ngram ({self.dedup_min_ngram}) > dedup_max_ngram ({self.dedup_max_ngram})"
            )
        if self.enable_diarization:
            if self.diarization_overlap < self.diarization_min_audio:
                errors.append(
                    f"diarization_overlap ({self.diarization_overlap}) < diarization_min_audio "
                    f"({self.diarization_min_audio}) — buffer sau trim < min_audio → should_run luôn False"
                )
            if self.min_speakers > 0 and self.max_speakers > 0 and self.min_speakers > self.max_speakers:
                errors.append(
                    f"min_speakers ({self.min_speakers}) > max_speakers ({self.max_speakers})"
                )
        return errors


class RealtimeTranscriber:
    """
    Real-time transcription orchestrator.

    Manages the complete pipeline:
    1. Audio buffering (StreamingSession)
    2. VAD-based chunking (StreamingVADChunkBuilder)
    3. Transcription (CohereTranscriptionEngine)
    4. Deduplication (StreamingDeduplicator)
    5. Token commitment (TokenCommitter)
    """

    def __init__(
        self,
        asr_backend,
        session_id: str,
        config: Optional[RealtimeConfig] = None,
        user_id: Optional[str] = None,
        record_id: Optional[str] = None,
        language: str = "vi",
        transcription_engine: Optional[Any] = None,
        gipformer_backend: Optional[Any] = None,
        diarization_processor: Optional[Any] = None,
    ):
        """Initialize real-time transcriber."""
        self.config = config or RealtimeConfig()
        violations = self.config.validate()
        if violations:
            raise ValueError(
                "Invalid RealtimeConfig: " + "; ".join(violations)
            )
        self.language = language
        self.asr_backend = asr_backend
        self.gipformer_backend = gipformer_backend
        self.diarization_processor = diarization_processor
        self.noise_gain = None

        self.session_id = session_id
        self.user_id = user_id
        self.record_id = record_id

        self.state = "initializing"
        self.audio_buffer = np.array([], dtype=np.float32)
        self.buffer_start_time = 0.0
        # Manual speaker turn: tên thật do host chọn (None/"" = chế độ tự động)
        self.speaker_override = None
        # Auto diarization turn tracking: speaker_id gần nhất để phát hiện
        # ranh giới lượt nói tự động (không cần host bấm chuyển mic).
        self.last_auto_speaker = None

        if self.config.use_enhancement:
            from .noise_gain import maybe_create_noise_gain

            self.noise_gain = maybe_create_noise_gain(
                enabled=True,
                auto_gain_dbfs=self.config.webrtc_auto_gain_dbfs,
                noise_suppression_level=self.config.webrtc_noise_suppression_level,
                sample_rate=self.config.sample_rate,
            )

        from .chunk_builder import ChunkConfig, StreamingVADChunkBuilder

        chunk_config = ChunkConfig(
            chunk_size=self.config.max_chunk_size,
            overlap=self.config.chunk_overlap,
            silence_threshold=self.config.silence_threshold,
            min_chunk_duration=self.config.min_chunk_size,
            # Trần khung phải bám `chunk_size`, KHÔNG bám `buffer_max_duration`: đo 01/10/2026
            # trên audio liền mạch (không có khoảng lặng ≥ 0,8s) — trần 18s khiến model sinh rất
            # ít chữ và lặp câu (mẫu 8: 6 khung 18s → 223 từ) trong khi khung 3s cho 467 từ trên
            # cùng audio. Trần cũ (buffer_max × 1,5 = 18s) bỏ qua `chunk_size` của cấu hình.
            max_chunk_duration=max(self.config.max_chunk_size, self.config.chunk_floor),
            buffer_max_duration=self.config.buffer_max_duration,
            min_rms=self.config.min_rms,
        )

        # use_vad có thể là None/0/false từ metadata lỗi — chỉ Fixed builder
        # khi client THẬT SỰ tắt VAD; mọi giá trị falsy lạ (None) → VAD on.
        # Fixed builder phải có đủ attribute mà pipeline đụng tới.
        use_vad = self.config.use_vad
        if use_vad is None or use_vad is True:
            self.chunk_builder = StreamingVADChunkBuilder(
                config=chunk_config, vad_threshold=self.config.vad_threshold
            )
        else:
            from .chunk_builder import StreamingFixedChunkBuilder
            self.chunk_builder = StreamingFixedChunkBuilder(config=chunk_config)

        if transcription_engine is not None:
            self.transcription_engine = transcription_engine
        else:
            from .transcription_engine import CohereTranscriptionEngine, DualModelTranscriptionEngine
            
            # Use dual-model engine if enabled and gipformer available
            if config.use_dual_model and hasattr(self, 'gipformer_backend') and self.gipformer_backend:
                try:
                    self.transcription_engine = DualModelTranscriptionEngine(
                        cohere_backend=asr_backend,
                        gipformer_backend=self.gipformer_backend,
                        strategy=config.dual_model_strategy or "dual_cohere"
                    )
                    logger.info(f"DualModelTranscriptionEngine initialized: {config.dual_model_strategy}")
                except Exception as e:
                    logger.warning(f"Failed to initialize DualModelTranscriptionEngine: {e}, falling back to Cohere")
                    self.transcription_engine = CohereTranscriptionEngine(asr_backend)
            else:
                self.transcription_engine = CohereTranscriptionEngine(asr_backend)

        from .deduplication import StreamingDeduplicator

        self.deduplicator = StreamingDeduplicator(
            min_ngram=self.config.dedup_min_ngram, max_ngram=self.config.dedup_max_ngram
        )

        from .token_committer import Token, TokenCommitter

        self.token_committer = TokenCommitter(
            confidence_threshold=self.config.confidence_threshold,
            commit_latency_target=self.config.commit_latency_target,
            force_commit_timeout=self.config.force_commit_timeout,
        )

        # Initialize diarization if enabled
        self.diarization = None
        # Tách người nói chạy ở LUỒNG RIÊNG (xem _run_diarization_worker):
        # chạy đồng bộ trong vòng xử lý audio làm độ trễ chốt câu vọt lên.
        self._diarization_thread = None
        self._diarization_speakers = None
        self._diarization_latest_label = None
        self._diarization_lock = threading.Lock()
        if self.config.enable_diarization:
            try:
                from .streaming_diarization import StreamingDiarization

                diar_model = self.diarization_processor
                self.diarization = StreamingDiarization(
                    diarization_model=diar_model,
                    interval=self.config.diarization_interval,
                    min_audio_duration=self.config.diarization_min_audio,
                    min_speakers=self.config.min_speakers,
                    max_speakers=self.config.max_speakers or self.config.diarization_max_speakers,
                    enable_speaker_memory=self.config.enable_speaker_memory,
                    org_id=self.config.speaker_memory_org_id,
                )
                if diar_model is not None:
                    logger.info(f"Diarization using PyAnnote processor for session {session_id}")
                logger.info(f"Diarization enabled for session {session_id}")
            except Exception as e:
                logger.warning(f"Failed to initialize diarization: {e}")
                self.diarization = None

        self.pending_segments = []

        self.last_process_time = 0.0
        self.total_chunks_processed = 0
        self.last_diarization_time = 0.0

        self.enable_post_refinement = getattr(config, 'enable_post_refinement', True)
        # LocalAgreement-2: cờ bật/tắt + trạng thái cửa sổ.
        self.enable_local_agreement = bool(getattr(config, 'enable_local_agreement', False))
        import os as _os
        _env_la = _os.environ.get("ENOTEBOOK_LA")
        if _env_la in ("0", "1"):
            self.enable_local_agreement = _env_la == "1"
        # Bản vá 3: ghi vết văn bản theo TỪNG TẦNG — mặc định TẮT (ENOTEBOOK_RT_TRACE=1 để bật).
        from . import realtime_trace as _trace
        if _trace.mo():
            logger.info(
                f"[rt-trace] BẬT ghi vết từng tầng cho phiên {session_id} → "
                f"{_os.environ.get('ENOTEBOOK_RT_TRACE_DIR', '/app/logs/rt_trace')}"
            )
        self._la = LocalAgreementCommitter()
        self._la_audio = np.array([], dtype=np.float32)
        self._la_offset = 0.0        # mốc BẮT ĐẦU cửa sổ trên trục phiên (giây)
        self._la_last_tx_end = 0.0   # mốc KẾT THÚC cửa sổ ở lần phiên âm gần nhất
        self.refinement_interval_s = getattr(config, 'refinement_interval_s', 15.0)
        self.refinement_min_buffer_s = getattr(config, 'refinement_min_buffer_s', 15.0)
        self.refinement_window_s = getattr(config, 'refinement_window_s', 25.0)
        self.last_refinement_time = 0.0
        self._refinement_task = None
        self._committed_text_snapshot = ""

        self.state = "active"

        logger.info(
            f"RealtimeTranscriber initialized: session={session_id}, language={language}, "
            f"post_refinement={self.enable_post_refinement}"
        )

    def insert_audio(
        self, audio_chunk: np.ndarray, metadata: Optional[Dict[str, Any]] = None
    ):
        """Insert audio chunk into transcriber."""
        if self.state == "closed":
            raise ValueError("Session is not active")

        if self.state == "initializing":
            self.state = "active"

        if self.config.amplify_factor != 1.0:
            audio_chunk = audio_chunk * self.config.amplify_factor
        if self.noise_gain is not None:
            audio_chunk = self.noise_gain.process_float32(audio_chunk)

        self.audio_buffer = np.append(self.audio_buffer, audio_chunk)

        if self.enable_local_agreement:
            self._la_audio = np.append(self._la_audio, audio_chunk)

        self.chunk_builder.add_audio(audio_chunk)

        buffer_duration = len(self.audio_buffer) / SAMPLING_RATE
        # Debug VAD (every 0.5s). Fixed builder không có vad_history — dùng
        # getattr để không crash khi use_vad=False.
        is_speech = self.chunk_builder.check_speech()
        vad_hist = getattr(self.chunk_builder, "vad_history", None)
        last_prob = vad_hist[-1] if vad_hist else None
        logger.debug(
            f"VAD check: {is_speech}, buffer: {buffer_duration:.2f}s, last_history: {last_prob}"
        )

        logger.debug(
            f"Inserted {len(audio_chunk)} samples, buffer: {buffer_duration:.2f}s"
        )

    async def process_iter(self) -> Optional[TranscriptionResult]:
        """Process iteration - check for ready chunks and transcribe."""
        import asyncio

        start_time = time.time()

        if start_time - self.last_process_time < self.config.process_interval:
            return None

        self.last_process_time = start_time

        if self.enable_local_agreement:
            la_result = self._process_iter_local_agreement()
            if la_result is not None:
                la_result.latency_ms = (time.time() - start_time) * 1000
            return la_result

        ready_chunks = self.chunk_builder.get_ready_chunks()
        has_idle_break = getattr(self.chunk_builder, 'idle_break_detected', False)
        if has_idle_break:
            self.chunk_builder.idle_break_detected = False  # consume flag
        logger.debug(f"[DIAG] process_iter: {len(ready_chunks)} ready chunks, idle_break={has_idle_break}, pending_tokens={len(self.token_committer.pending_tokens)}")

        if not ready_chunks:
            if has_idle_break:
                # Idle break with no more pending tokens
                return TranscriptionResult(
                    committed_text=self.token_committer.get_committed_text(),
                    buffer_text="",
                    segments=[],
                    latency_ms=(time.time() - start_time) * 1000,
                    idle_break=True,
                )
            if self.token_committer.pending_tokens:
                return TranscriptionResult(
                    committed_text=self.token_committer.get_committed_text(),
                    buffer_text=self.token_committer.get_buffer_text(),
                    segments=[],
                    latency_ms=(time.time() - start_time) * 1000,
                )
            return None

        try:
            result = self._process_chunks(ready_chunks)
        except Exception as e:
            logger.error(f"Process error: {e}", exc_info=True)
            return None

        if has_idle_break:
            result.idle_break = True

        latency = (time.time() - start_time) * 1000
        result.latency_ms = latency

        logger.debug(f"Processed {len(ready_chunks)} chunks: {result}")

        return result

    def _diarization_info(self):
        """Chạy/đọc tách người nói. Manual speaker mode (host đang chọn người nói) bỏ qua compute
        diarization — nặng nhất pipeline realtime; bật lại tự động khi host quay về auto (None)."""
        speakers = None
        auto_turn_boundary = False
        auto_speaker = None
        if self.diarization and not self.speaker_override:
            try:
                buffer_duration = len(self.audio_buffer) / SAMPLING_RATE
                with self._diarization_lock:
                    if self._diarization_thread is None and self.diarization.should_run(buffer_duration):
                        # Chụp bản sao buffer rồi giao cho luồng riêng: pyannote ngốn
                        # ~1-2 giây mỗi cửa sổ, chạy ngay tại đây sẽ chặn vòng xử lý
                        # audio ⇒ độ trễ chốt câu vọt lên ~1,9 giây mỗi 15 giây.
                        snapshot = self.audio_buffer.copy()
                        start_time = self.buffer_start_time
                        self._diarization_thread = threading.Thread(
                            target=self._run_diarization_worker,
                            args=(snapshot, start_time),
                            name="enote-diarization",
                            daemon=True,
                        )
                        self._diarization_thread.start()
                    # Dùng kết quả mới nhất đã xong (nhãn người nói đổi chậm nên trễ
                    # vài giây không ảnh hưởng; bù lại không chặn luồng audio).
                    if self._diarization_speakers:
                        speakers = list(self._diarization_speakers)
                        latest_label = self._diarization_latest_label
                        if latest_label:
                            if self.last_auto_speaker is None:
                                self.last_auto_speaker = latest_label
                            elif latest_label != self.last_auto_speaker:
                                auto_turn_boundary = True
                                auto_speaker = latest_label
                                self.last_auto_speaker = latest_label
            except Exception as e:
                logger.warning(f"Diarization error: {e}")
        return speakers, auto_turn_boundary, auto_speaker

    def _la_segments(self) -> List[Any]:
        """Đoạn VỪA chốt dạng (text, start, end) cho hợp đồng WS.

        server/cohere_server.py đọc .text/.start/.end của từng phần tử rồi cắt theo mốc người nói
        để dựng `lines`; trả rỗng nghĩa là UI không nhận được chữ nào.
        """
        from .transcription_engine import TranscriptionSegment

        lc = self._la.state.last_commit
        if not lc:
            return []
        text, start, end = lc
        if not text:
            return []
        return [TranscriptionSegment(text=text, start=float(start), end=float(end))]

    def _process_iter_local_agreement(self) -> Optional[TranscriptionResult]:
        """Một vòng xử lý theo chính sách LocalAgreement-2.

        Thay vì chốt theo khung/khoảng lặng: giữ cửa sổ audio lớn dần từ mốc chốt cuối, phiên âm
        lại khi cửa sổ lớn thêm `la_stride_s`, rồi chỉ CHỐT phần tiền tố chung của hai giả thuyết
        liên tiếp. Audio đã chốt được cắt khỏi cửa sổ (lùi 0,4s an toàn — xem `cut_plan`).
        """
        from .transcription_engine import TranscriptionChunk

        sr = SAMPLING_RATE
        win_dur = len(self._la_audio) / sr
        if win_dur < getattr(self.config, "la_min_s", 1.2):
            return None
        if (self._la_offset + win_dur) - self._la_last_tx_end < getattr(self.config, "la_stride_s", 1.5):
            return None

        # Chunk builder chạy song song chỉ để giữ VAD/idle-break: xả bỏ audio nó đã cắt.
        idle_break = False
        try:
            self.chunk_builder.get_ready_chunks()
            idle_break = getattr(self.chunk_builder, "idle_break_detected", False)
            if idle_break:
                self.chunk_builder.idle_break_detected = False
        except Exception:
            pass

        forced = win_dur >= getattr(self.config, "la_max_s", 20.0)

        chunk = TranscriptionChunk(
            audio=self._la_audio.copy(),
            start_time=self._la_offset,
            end_time=self._la_offset + win_dur,
        )
        try:
            segments = self.transcription_engine.transcribe_chunks(
                [chunk], language=self.language, punctuation=True
            )
        except Exception as e:
            logger.error(f"LA transcription error: {e}")
            return None
        self._la_last_tx_end = self._la_offset + win_dur
        self.total_chunks_processed += 1

        # Hậu xử lý nhẹ y hệt đường cũ (dấu câu + cụm từ ưu tiên).
        try:
            from .text_postprocess import restore_basic_sentence_punctuation, apply_punctuation_hotfix, apply_phrase_list
            for seg in segments:
                if hasattr(seg, "text") and seg.text:
                    seg.text = apply_punctuation_hotfix(seg.text)
                    if self.config.phrase_list:
                        seg.text = apply_phrase_list(seg.text, self.config.phrase_list)
                    seg.text = restore_basic_sentence_punctuation(seg.text)
        except Exception as e:
            logger.warning(f"LA postprocess error (non-fatal): {e}")

        spans = [
            SegmentSpan(
                text=seg.text,
                start=float(getattr(seg, "start", self._la_offset)),
                end=float(getattr(seg, "end", self._la_offset + win_dur)),
            )
            for seg in segments
            if getattr(seg, "text", "")
        ]
        new_committed, pending = self._la.update(spans)

        if forced:
            # Van xả: chốt nốt phần đang chờ rồi mở cửa sổ mới để độ trễ có trần.
            tail = self._la.force_commit_pending()
            if tail:
                new_committed = (new_committed + " " + tail).strip()
            if spans:
                self._la.state.committed_until = max(self._la.state.committed_until, spans[-1].end)
            logger.info(f"[LA] van xả: cửa sổ {win_dur:.1f}s chưa đồng thuận hết — chốt nốt phần chờ")

        if new_committed or forced:
            cut, kept = self._la.cut_plan(spans)
            if cut > 0.05:
                # `cut` nằm trên TRỤC PHIÊN (mốc segment của model), còn `_la_audio` chỉ chứa
                # audio CỦA CỬA SỔ HIỆN TẠI ⇒ phải chuyển về chỉ số TƯƠNG ĐỐI. Dùng thẳng cut
                # (đã gặp lỗi thật: sau lần cắt đầu, chỉ số vượt xa cửa sổ nên nuốt mất audio).
                rel = cut - self._la_offset
                drop = int(rel * sr)
                if drop > 0 and drop <= len(self._la_audio):
                    self._la_audio = self._la_audio[drop:]
                    self._la_offset = cut
                    self._la_last_tx_end = max(self._la_offset, self._la_last_tx_end)
                    self._la.start_new_window(kept)
                elif drop > len(self._la_audio):
                    logger.warning(f"[LA] bỏ qua cắt: rel={rel:.2f}s > cửa sổ {len(self._la_audio)/sr:.2f}s")

        speakers, auto_turn_boundary, auto_speaker = self._diarization_info()

        return TranscriptionResult(
            committed_text=self._la.state.committed,
            buffer_text=self._la.state.pending,
            segments=self._la_segments(),
            speakers=speakers,
            idle_break=idle_break,
            auto_turn_boundary=auto_turn_boundary,
            auto_speaker=auto_speaker,
        )

    def _process_chunks(self, chunks: List[Any]) -> TranscriptionResult:
        """Process audio chunks through transcription pipeline."""
        from .transcription_engine import TranscriptionChunk

        transcription_chunks = [
            TranscriptionChunk(
                audio=chunk.audio, start_time=chunk.start_time, end_time=chunk.end_time
            )
            for chunk in chunks
        ]

        try:
            segments = self.transcription_engine.transcribe_chunks(
                transcription_chunks, language=self.language, punctuation=True
            )
        except Exception as e:
            logger.error(f"Transcription error: {e}")
            segments = []

        self.total_chunks_processed += len(chunks)

        # ── Ghi vết từng tầng (bản vá 3, mặc định TẮT) ─────────────────────────────────────
        # Ghi NGAY sau khi mô hình trả về và TRƯỚC mọi phép sửa tại chỗ, để bản ghi của tầng trước
        # không bị tầng sau viết đè.
        from . import realtime_trace as _trace

        _phien = getattr(self, "session_id", None) or "?"
        _trace.ghi("1_mo_hinh_tho", phien=_phien, chunks=chunks, segs=segments)

        deduplicated_segments = []
        for seg in segments:
            if hasattr(seg, "text") and seg.text:
                if self.config.use_dedup:
                    deduped = self.deduplicator.process_segment(seg)
                    if deduped:
                        deduplicated_segments.append(deduped)
                else:
                    deduplicated_segments.append(seg)

        _trace.ghi("2_sau_khu_trung_lap", phien=_phien, segs=deduplicated_segments,
                   them={"vao": len(segments), "ra": len(deduplicated_segments)})

        # Lightweight Vietnamese postprocess: punctuation + capitalization (regex-only, <5ms)
        try:
            from .text_postprocess import restore_basic_sentence_punctuation, apply_punctuation_hotfix, apply_phrase_list
            for seg in deduplicated_segments:
                if hasattr(seg, "text") and seg.text:
                    seg.text = apply_punctuation_hotfix(seg.text)
                    if self.config.phrase_list:
                        seg.text = apply_phrase_list(seg.text, self.config.phrase_list)
                    seg.text = restore_basic_sentence_punctuation(seg.text)
        except Exception as e:
            logger.warning(f"Lightweight postprocess error (non-fatal): {e}")

        _trace.ghi("3_sau_hau_xu_ly", phien=_phien, segs=deduplicated_segments)

        new_tokens = self._segments_to_tokens(deduplicated_segments)

        committed, pending = self.token_committer.commit_batch(new_tokens)

        if committed:
            self._trim_buffer()

        _trace.ghi(
            "4_sau_chot_token", phien=_phien,
            van_ban=self.token_committer.get_committed_text(),
            them={
                "chot_moi": len(committed) if hasattr(committed, "__len__") else committed,
                "cho_chot": len(pending) if hasattr(pending, "__len__") else pending,
                "dem_token_moi": len(new_tokens),
            },
        )

        # Run diarization if enabled (dùng chung với nhánh LocalAgreement).
        speakers, auto_turn_boundary, auto_speaker = self._diarization_info()

        result = TranscriptionResult(
            committed_text=self.token_committer.get_committed_text(),
            buffer_text=self.token_committer.get_buffer_text(),
            segments=deduplicated_segments,
            speakers=speakers,
            auto_turn_boundary=auto_turn_boundary,
            auto_speaker=auto_speaker,
        )

        return result

    def _segments_to_tokens(self, segments: List[Any]) -> List[Any]:
        """Convert transcription segments to tokens."""
        from .token_committer import Token

        tokens = []
        for seg in segments:
            if hasattr(seg, "text"):
                words = seg.text.split()
                for word in words:
                    token = Token(
                        text=word,
                        confidence=getattr(seg, "confidence", 0.9),
                        timestamp=getattr(seg, "start", None),
                    )
                    tokens.append(token)

        return tokens

    def _run_diarization_worker(self, audio: np.ndarray, audio_start_time: float) -> None:
        """Chạy tách người nói ở luồng riêng; chỉ ghi lại KẾT QUẢ, không đụng luồng audio."""
        try:
            diarization_result = self.diarization.run(audio, audio_start_time=audio_start_time)
            if not diarization_result or not diarization_result.segments:
                return
            speakers = [
                {
                    "speaker": f"SPEAKER_{seg.speaker_id}",
                    "start": seg.start,
                    "end": seg.end,
                    "embedding": seg.embedding,
                }
                for seg in diarization_result.segments
            ]
            with self._diarization_lock:
                self._diarization_speakers = speakers
                self._diarization_latest_label = f"SPEAKER_{diarization_result.segments[-1].speaker_id}"
        except Exception as e:
            logger.warning(f"Diarization worker error: {e}")
        finally:
            with self._diarization_lock:
                self._diarization_thread = None

    def _trim_buffer(self):
        """Trim audio buffer after commit."""
        buffer_duration = len(self.audio_buffer) / SAMPLING_RATE
        # Keep enough trailing audio for diarization continuity. Trimming down
        # to chunk_overlap (~0.4-1.0s) makes every diarization run re-cluster
        # almost-fresh audio, resetting speaker labels between runs. Retaining
        # the diarization overlap gives pyannote an overlapping window so the
        # speaker memory can map labels across consecutive runs.
        retain_seconds = max(self.config.chunk_overlap, self.config.diarization_overlap)
        # Bộ tách người nói cần cửa sổ audio tối thiểu mới kích hoạt được
        # (pyannote community-1: 10 giây). Cắt buffer ngắn hơn ngưỡng đó thì
        # tách người nói KHÔNG BAO GIỜ chạy trong phiên thật: nhãn giữ nguyên
        # SPEAKER_1 và không có vector để nhận diện giọng mẫu.
        if self.diarization is not None:
            retain_seconds = max(retain_seconds, float(self.diarization.min_audio_duration))
        retain_samples = int(retain_seconds * SAMPLING_RATE)

        if len(self.audio_buffer) > retain_samples:
            self.audio_buffer = self.audio_buffer[-retain_samples:]
            self.buffer_start_time += buffer_duration - retain_seconds
        # KHÔNG xoá buffer khi nó ngắn hơn ngưỡng giữ: nhánh xoá cũ làm buffer
        # luôn về 0 giữa các lần commit (commit dày hơn ngưỡng giữ) nên tách
        # người nói không bao giờ đủ audio để chạy — nhãn mãi là SPEAKER_1 và
        # gói tin không có vector cho nhận diện giọng mẫu. Giữ lại, cắt sau.

    async def finish(self) -> TranscriptionResult:
        """Finalize transcription session."""
        logger.info(f"Finalizing session: {self.session_id}")

        if self.enable_local_agreement:
            self._la.force_commit_pending()
            self.state = "closed"
            return TranscriptionResult(
                committed_text=self._la.state.committed,
                buffer_text="",
                segments=self._la_segments(),
                is_final=True,
            )

        final_chunk = self.chunk_builder.force_chunk()

        if final_chunk:
            result = self._process_chunks([final_chunk])
        else:
            result = TranscriptionResult(
                committed_text=self.token_committer.get_committed_text(),
                buffer_text=self.token_committer.get_buffer_text(),
                segments=[],
            )

        if self.token_committer.pending_tokens:
            self.token_committer.commit_batch(
                self.token_committer.pending_tokens, flush=True
            )

        committed_final = self.token_committer.get_committed_text()
        
        # Apply lightweight postprocess to final committed text
        try:
            from .text_postprocess import restore_basic_sentence_punctuation, apply_punctuation_hotfix
            committed_final = apply_punctuation_hotfix(committed_final)
            committed_final = restore_basic_sentence_punctuation(committed_final)
        except Exception as e:
            logger.warning(f"Final postprocess error (non-fatal): {e}")
        
        result.committed_text = committed_final
        result.buffer_text = ""
        result.is_final = True

        self.state = "closed"

        logger.info(
            f"Session finalized: {self.total_chunks_processed} chunks processed"
        )

        return result

    def force_commit_turn(self, speaker_name: str) -> TranscriptionResult:
        """Chuyển mic thủ công: flush toàn bộ pending text NGAY (không kết thúc
        phiên) và gắn speaker_override — các line sinh ra sau đó được tag bằng
        tên thật thay vì diarization label, cho tới lần đổi tiếp theo."""
        logger.info(f"Manual speaker turn -> {speaker_name!r}")
        self.speaker_override = speaker_name

        if self.enable_local_agreement:
            # LA không dùng token committer: chốt nốt phần đang chờ để chữ của người trước
            # không bị treo, rồi trả đoạn có mốc thời gian như hợp đồng WS.
            self._la.force_commit_pending()
            return TranscriptionResult(
                committed_text=self._la.state.committed,
                buffer_text="",
                segments=self._la_segments(),
            )

        # Force-commit toàn bộ pending tokens nhưng giữ phiên active
        if self.token_committer.pending_tokens:
            self.token_committer.commit_batch(
                self.token_committer.pending_tokens, flush=True
            )

        committed = self.token_committer.get_committed_text()
        return TranscriptionResult(
            committed_text=committed,
            buffer_text="",  # pending đã flush hết
            segments=[],
        )

    def flush_pending_audio(self) -> Optional[TranscriptionResult]:
        """Force-chunk audio đang buffer dở (chưa đủ min/max chunk) rồi xử lý
        ngay — dùng khi host chuyển mic để text của người cũ không bị treo
        chờ chunk kế tiếp mới ra."""
        if self.enable_local_agreement:
            # LA không dùng chunk builder; chữ đã chốt theo đồng thuận, không có khung chờ.
            return None
        try:
            pending = self.chunk_builder.force_chunk()
        except Exception as e:
            logger.warning(f"flush_pending_audio force_chunk error: {e}")
            pending = None
        if not pending:
            return None
        try:
            result = self._process_chunks([pending])
            return result
        except Exception as e:
            logger.error(f"flush_pending_audio process error: {e}")
            return None

    def get_stats(self) -> Dict[str, Any]:
        """Get transcription statistics."""
        return {
            "session_id": self.session_id,
            "state": self.state,
            "chunks_processed": self.total_chunks_processed,
            "buffer_duration": len(self.audio_buffer) / SAMPLING_RATE,
            "chunk_builder": {
                "pending_duration": self.chunk_builder.get_pending_duration(),
                "speech_ratio": self.chunk_builder.get_speech_ratio(),
            },
            "deduplicator": self.deduplicator.get_stats(),
            "committer": self.token_committer.get_stats(),
            "post_refinement": {
                "enabled": self.enable_post_refinement,
                "last_refinement_time": self.last_refinement_time,
            },
        }

    # ── Post-stream refinement (Azure-like second pass) ──────────────────

    async def start_refinement_loop(self):
        """Start background refinement task if enabled."""
        if not self.enable_post_refinement:
            return
        import asyncio
        self._refinement_task = asyncio.create_task(self._refinement_loop())
        logger.info(f"Post-refinement loop started: interval={self.refinement_interval_s}s")

    async def stop_refinement_loop(self):
        """Cancel the background refinement task."""
        if self._refinement_task and not self._refinement_task.done():
            self._refinement_task.cancel()
            try:
                await self._refinement_task
            except asyncio.CancelledError:
                pass
        self._refinement_task = None

    async def _refinement_loop(self):
        """Background loop: runs maybe_refine periodically."""
        import asyncio
        while self.state != "closed":
            await asyncio.sleep(self.refinement_interval_s)
            if self.state == "closed":
                break
            await self.maybe_refine()

    async def maybe_refine(self):
        """Re-transcribe recent audio in background thread, patch committed text if better."""
        import asyncio

        now = time.time()
        buffer_dur = len(self.audio_buffer) / SAMPLING_RATE

        # Guard: enough audio and cooldown
        if buffer_dur < self.refinement_min_buffer_s:
            return
        if (now - self.last_refinement_time) < (self.refinement_interval_s * 0.8):
            return

        # Snapshot current state BEFORE dispatching to thread
        committed_text = self.token_committer.get_committed_text()
        if not committed_text.strip():
            return

        # Take a snapshot of the audio buffer (copy, safe for thread)
        window_samples = int(self.refinement_window_s * SAMPLING_RATE)
        audio_snapshot = self.audio_buffer[-window_samples:].copy()
        audio_offset = max(0.0, len(self.audio_buffer) / SAMPLING_RATE - self.refinement_window_s)

        self.last_refinement_time = now
        lang = self.language

        try:
            refined_text = await asyncio.to_thread(
                self._run_refinement, audio_snapshot, audio_offset, lang
            )
            if refined_text is None:
                return

            # Compare with committed text
            if self._texts_diverge(committed_text, refined_text):
                logger.info(
                    f"Post-refinement: before={committed_text[:80]!r} "
                    f"after={refined_text[:80]!r} "
                    f"diff={self._text_diff_len(committed_text, refined_text)}"
                )
                self._apply_refinement(refined_text)
        except asyncio.CancelledError:
            return
        except Exception as e:
            logger.warning(f"Post-refinement error: {e}")

    def _run_refinement(self, audio: np.ndarray, offset: float, lang: str) -> Optional[str]:
        """Blocking: batch transcribe a single large chunk (runs in thread)."""
        from .transcription_engine import TranscriptionChunk

        if len(audio) < SAMPLING_RATE:  # <1s
            return None

        chunk = TranscriptionChunk(audio=audio, start_time=offset, end_time=offset + len(audio) / SAMPLING_RATE)
        segments = self.transcription_engine.transcribe_chunks(
            [chunk], language=lang, punctuation=True
        )
        if not segments:
            return None

        text = " ".join(s.text for s in segments).strip()
        if not text:
            return None

        try:
            from .text_postprocess import restore_basic_sentence_punctuation, apply_punctuation_hotfix
            text = apply_punctuation_hotfix(text)
            text = restore_basic_sentence_punctuation(text)
        except Exception:
            pass

        return text

    @staticmethod
    def _texts_diverge(original: str, refined: str) -> bool:
        """Check if refined text meaningfully differs from original.
        
        Use character-level similarity: replace if >5% chars differ.
        Pure Python, no dependencies, fast enough for occasional comparison.
        """
        if not original or not refined:
            return False
        # Quick check: same string → no diff
        if original == refined:
            return False
        # Word-level Jaccard for speed
        orig_words = set(original.split())
        ref_words = set(refined.split())
        if not orig_words and not ref_words:
            return False
        intersection = orig_words & ref_words
        union = orig_words | ref_words
        similarity = len(intersection) / len(union) if union else 1.0
        return similarity < 0.95

    @staticmethod
    def _text_diff_len(original: str, refined: str) -> str:
        orig_words = len(original.split())
        ref_words = len(refined.split())
        return f"{orig_words}w->{ref_words}w"

    def _apply_refinement(self, refined_text: str):
        """Replace committed tokens with refined text.

        Guard: reject if refined text is significantly shorter than original
        (would mean it only covers a portion of the session, not the full text).
        """
        from .token_committer import Token

        current_text = self.token_committer.get_committed_text()
        orig_words = len(current_text.split())
        ref_words = len(refined_text.split())

        if orig_words > 10 and ref_words < orig_words * 0.7:
            logger.debug(
                f"Post-refinement rejected: {orig_words}w → {ref_words}w "
                f"(< 70% of original, likely partial)"
            )
            return

        refined_tokens = [
            Token(text=w, confidence=0.99, timestamp=None)
            for w in refined_text.split()
        ]
        if refined_tokens:
            self.token_committer.committed_tokens = refined_tokens
            self.token_committer.pending_tokens = []
            self._committed_text_snapshot = refined_text

    def reset(self):
        """Reset transcriber state."""
        self.chunk_builder.reset()
        self.deduplicator.reset()
        self.token_committer.reset()

        self.audio_buffer = np.array([], dtype=np.float32)
        self._la = LocalAgreementCommitter()
        self._la_audio = np.array([], dtype=np.float32)
        self._la_offset = 0.0
        self._la_last_tx_end = 0.0
        self.buffer_start_time = 0.0
        self.speaker_override = None
        self.last_auto_speaker = None

        self.last_process_time = 0.0
        self.total_chunks_processed = 0
        self.last_diarization_time = 0.0
        self.last_refinement_time = 0.0
        self._committed_text_snapshot = ""

        logger.info("RealtimeTranscriber reset")

    def is_active(self) -> bool:
        """Check if session is active."""
        return self.state == "active"

    def get_audio_buffer_duration(self) -> float:
        """Get current audio buffer duration."""
        return len(self.audio_buffer) / SAMPLING_RATE
