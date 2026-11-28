"""
Chunk Builder - Unified interface for audio chunking strategies

Supports fixed-length, VAD-based, and streaming incremental chunking.
"""

import logging
from abc import ABC, abstractmethod
from dataclasses import dataclass
from typing import List, Optional, Tuple

import numpy as np

from .vad_utils import SPEECH_PROB_CHECK_WINDOW_S, SileroVAD

logger = logging.getLogger(__name__)

SAMPLING_RATE = 16000

# Khoảng lặng ở đuôi buffer dài hơn mức này ⇒ cắt NGAY cả khi chưa gom đủ `chunk_size`,
# để một khoảng lặng dài không bị kẹp vào GIỮA khung sau (tài liệu chỉ ra im lặng giữa
# khung làm mô hình bịa chữ và bỏ sót nội dung).
LONG_PAUSE_S = 3.0

# Sàn hiệu dụng cho ngưỡng cắt ở khoảng lặng. Một lần kiểm VAD im lặng đã tương đương
# >= 1,5 giây không tiếng nói (xem `_tail_silence_lower_bound`), nên đặt sàn 0,8s để
# tham số cấu hình không đòi hỏi những khoảng lặng mà máy không thể phát hiện.
MIN_PAUSE_CUT_S = 0.8

# Khung cắt ở khoảng lặng vẫn phải dài ít nhất chừng này (phát ngôn ngắn là hợp lệ;
# cắt vụn hơn nữa mới là lỗi).
MIN_TRIMMED_CHUNK_S = 1.0

# Dung sai khi so thời lượng với trần khung (giây). Trong số thực nhị phân,
# `(start + trần) - start` có thể LỚN HƠN trần vài ulp: đo được
# 10.800000000000004 > 10.800000000000001 (lệch 3,6e-15) ⇒ khung ĐÚNG BẰNG trần bị
# từ chối ⇒ van an toàn xoá cả buffer ⇒ MẤT AUDIO âm thầm (mẫu 30: 19 lần xoá buffer,
# chỉ phủ 127s/347,8s). Mọi so sánh với trần khung đều phải có dung sai này.
DURATION_EPS = 1e-6


@dataclass
class ChunkConfig:
    """Configuration for chunking strategies"""

    chunk_size: float = 5.0  # target chunk duration (seconds) for realtime
    overlap: float = 1.0  # seconds
    silence_threshold: float = 0.8  # seconds for VAD
    min_chunk_duration: float = 3.5  # minimum chunk size - increased to prevent tiny fragments
    max_chunk_duration: float = 10.0  # maximum chunk size
    buffer_max_duration: float = 12.0  # forced flush when buffer exceeds this
    idle_break_duration: float = 10.0  # silence duration to trigger idle break
    min_rms: float = 0.0  # energy gate: reject chunks below this RMS (0.0 = disabled)


def chuan_hoa_rang_buoc(cfg: "ChunkConfig") -> "ChunkConfig":
    """Ép RÀNG BUỘC để VAN AN TOÀN không bao giờ xoá audio trước khi trần cứng kịp cắt.

    Vì sao (đo 2026-10-04): đặt `min_chunk_size=3,5` cho phiên realtime (khung 3,0s, `buffer_max_duration`
    6,0s) ⇒ **0/6 phiên ra biên bản**, cả 6 lỗi `no close frame received or sent`; trong khi 0,6 ⇒ 6/6 bình
    thường. Cơ chế: `get_ready_chunks` cắt ở trần cứng `max_chunk_duration`, nhưng đường realtime suy ra
    `max_chunk_duration = buffer_max_duration × 1,5` = 9,0s ⇒ **trần cứng nằm TRÊN ngưỡng van** (6,0s) ⇒ van
    xoá cả buffer mỗi khi buffer vượt 6,0s, audio mất âm thầm và không bao giờ có khung.
    Xem docs/sua-quy-tac-cham-va-ab-realtime-2026-10-04.md (mục 4).

    Sửa tối thiểu, không đổi hành vi bình thường: nâng ngưỡng van lên bằng trần cứng (van chỉ còn là lưới an
    toàn CUỐI) và kẹp `min_chunk_duration` không vượt trần cứng. Mọi lần kẹp đều ghi log để không âm thầm.
    """
    sua = []
    if cfg.max_chunk_duration > cfg.buffer_max_duration + 1e-9:
        sua.append(
            f"ngưỡng van buffer_max_duration {cfg.buffer_max_duration}s → {cfg.max_chunk_duration}s "
            "(ngưỡng van không được thấp hơn trần cứng)"
        )
        cfg.buffer_max_duration = cfg.max_chunk_duration
    if cfg.min_chunk_duration > cfg.max_chunk_duration + 1e-9:
        sua.append(
            f"min_chunk_duration {cfg.min_chunk_duration}s → {cfg.max_chunk_duration}s "
            "(không được lớn hơn trần cứng)"
        )
        cfg.min_chunk_duration = cfg.max_chunk_duration
    if sua:
        logger.warning("[chunk-config] ép lại ràng buộc: " + "; ".join(sua))
    return cfg


class AudioChunk:
    """Represents an audio chunk with metadata"""
    def __init__(self, audio: np.ndarray, start_time: float, end_time: float):
        self.audio = audio
        self.start_time = start_time
        self.end_time = end_time

    @property
    def duration(self) -> float:
        return self.end_time - self.start_time

    @property
    def sample_count(self) -> int:
        return len(self.audio)

    def __repr__(self):
        return f"AudioChunk({self.start_time:.2f}s-{self.end_time:.2f}s, {self.duration:.2f}s, {self.sample_count} samples)"


class ChunkBuilder(ABC):
    """
    Abstract base class for audio chunking strategies.

    Provides unified interface for different chunking approaches:
    - Fixed-length chunking (simple, predictable)
    - VAD-based chunking (speech-aware, better quality)
    - Streaming chunking (incremental, for real-time)
    """

    def __init__(self, config: Optional[ChunkConfig] = None):
        self.config = chuan_hoa_rang_buoc(config or ChunkConfig())

    @abstractmethod
    def build(self, audio: np.ndarray) -> List[AudioChunk]:
        """
        Build chunks from complete audio.

        Args:
            audio: Complete audio array

        Returns:
            List of audio chunks
        """
        pass

    def validate_chunk(self, chunk: AudioChunk, min_duration: Optional[float] = None) -> bool:
        """
        Validate chunk meets minimum requirements.

        `min_duration`: ngưỡng thời lượng tối thiểu ghi đè — dùng cho khung đã cắt
        ở khoảng lặng (phát ngôn ngắn hợp lệ), mặc định vẫn là `min_chunk_duration`.
        """
        floor = self.config.min_chunk_duration if min_duration is None else min_duration
        if chunk.duration < floor:
            return False
        if chunk.duration > self.config.max_chunk_duration + DURATION_EPS:
            return False
        if chunk.sample_count == 0:
            return False
        # Energy gate: seq2seq ASR hallucinates text on near-silent audio
        if self.config.min_rms > 0:
            rms = float(np.sqrt(np.mean(np.square(chunk.audio.astype(np.float64)))))
            if rms < self.config.min_rms:
                logger.info(
                    f"Rejected chunk {chunk.start_time:.2f}s-{chunk.end_time:.2f}s: "
                    f"RMS {rms:.5f} < min_rms {self.config.min_rms} (silence/noise gate)"
                )
                return False
        return True


class FixedChunkBuilder(ChunkBuilder):
    """
    Fixed-length chunking with optional overlap.

    Simple and predictable, good for batch processing.
    """

    def build(self, audio: np.ndarray) -> List[AudioChunk]:
        """Build fixed-length chunks with overlap."""
        chunk_size_samples = int(self.config.chunk_size * SAMPLING_RATE)
        overlap_samples = int(self.config.overlap * SAMPLING_RATE)
        step_size = chunk_size_samples - overlap_samples

        chunks = []
        total_samples = len(audio)

        for start_idx in range(0, total_samples, step_size):
            end_idx = min(start_idx + chunk_size_samples, total_samples)

            if end_idx <= start_idx:
                continue

            chunk_audio = audio[start_idx:end_idx]
            start_time = start_idx / SAMPLING_RATE
            end_time = end_idx / SAMPLING_RATE

            chunk = AudioChunk(chunk_audio, start_time, end_time)

            if self.validate_chunk(chunk):
                chunks.append(chunk)

        logger.debug(
            f"FixedChunkBuilder: built {len(chunks)} chunks from {total_samples / SAMPLING_RATE:.1f}s audio"
        )
        return chunks


class VADChunkBuilder(ChunkBuilder):
    """
    VAD-based chunking with silence detection.

    Splits audio at silence gaps for better transcription quality.
    """

    def __init__(
        self, config: Optional[ChunkConfig] = None, vad_threshold: float = 0.25
    ):
        super().__init__(config)
        self.vad = SileroVAD(threshold=vad_threshold)

    def build(self, audio: np.ndarray) -> List[AudioChunk]:
        """Build chunks based on VAD speech segments.

        HỢP ĐỒNG: không còn rơi về chia khung CỐ ĐỊNH. VAD chạy được mà không thấy tiếng nói ⇒ trả
        rỗng (không giải mã audio không lời); VAD hỏng ⇒ VADUnavailableError (không chia khung mù).
        Xem docs/ke-hoach-sua-asr-2026-10-04.md.
        """
        # Get speech timestamps from VAD
        speech_timestamps = self.vad.detect(audio)
        if not speech_timestamps:
            logger.info("VAD detected no speech - returning no chunks (không giải mã)")
            return []

        # Build chunks from speech segments
        chunks = self._build_from_vad_segments(audio, speech_timestamps)

        logger.debug(
            f"VADChunkBuilder: built {len(chunks)} chunks from {len(speech_timestamps)} speech segments"
        )
        return chunks

    def _build_from_vad_segments(
        self, audio: np.ndarray, speech_timestamps: List[dict]
    ) -> List[AudioChunk]:
        """
        Build chunks from VAD speech timestamps.

        Merges segments until reaching target chunk size or silence gap.
        """
        chunks = []
        chunk_start_time = None
        chunk_end_time = None

        for seg in speech_timestamps:
            # VAD returns samples, convert to seconds
            seg_start = seg["start"] / SAMPLING_RATE
            seg_end = seg["end"] / SAMPLING_RATE

            # Initialize first chunk
            if chunk_start_time is None:
                chunk_start_time = seg_start
                chunk_end_time = seg_end
                continue

            # Calculate gap and potential duration
            gap = seg_start - chunk_end_time
            potential_duration = seg_end - chunk_start_time

            # Decide whether to split
            should_split = (
                gap > self.config.silence_threshold
                or potential_duration >= self.config.chunk_size
            )

            if should_split:
                # Save current chunk
                chunk = self._extract_chunk(audio, chunk_start_time, chunk_end_time)
                if chunk and self.validate_chunk(chunk):
                    chunks.append(chunk)

                # Start new chunk
                chunk_start_time = seg_start

            # Extend chunk end
            chunk_end_time = seg_end

        # Save last chunk
        if chunk_start_time is not None and chunk_end_time > chunk_start_time:
            chunk = self._extract_chunk(audio, chunk_start_time, chunk_end_time)
            if chunk and self.validate_chunk(chunk):
                chunks.append(chunk)

        return chunks

    def _extract_chunk(
        self, audio: np.ndarray, start_time: float, end_time: float
    ) -> Optional[AudioChunk]:
        """Extract audio chunk from time range."""
        start_idx = int(start_time * SAMPLING_RATE)
        end_idx = int(end_time * SAMPLING_RATE)

        if end_idx <= start_idx or start_idx >= len(audio):
            return None

        end_idx = min(end_idx, len(audio))
        chunk_audio = audio[start_idx:end_idx]

        return AudioChunk(chunk_audio, start_time, end_time)


class StreamingVADChunkBuilder(ChunkBuilder):
    """
    Incremental VAD-based chunking for real-time streaming.

    Processes audio incrementally without needing complete audio upfront.
    Enhanced for production use with adaptive thresholds and better state management.
    """

    def __init__(
        self, config: Optional[ChunkConfig] = None, vad_threshold: float = 0.25
    ):
        super().__init__(config)
        self.vad = SileroVAD(threshold=vad_threshold)

        # Streaming state
        self.audio_buffer = np.array([], dtype=np.float32)
        self.buffer_start_time = 0.0
        self.speech_start_time = None
        self.last_speech_end_time = 0.0
        self.vad_history = []  # Track speech probabilities
        self.vad_check_interval = 0.5  # Check VAD every 0.5s
        self.last_vad_check_time = 0.0

        # Adaptive thresholds
        self.silence_gap_threshold = config.silence_threshold if config else 0.8
        self.min_speech_duration = 0.5  # Minimum speech duration to consider
        self.last_speech_prob = 0.0  # Most recent VAD probability (for diagnostics)

        # Mốc thời gian tuyệt đối của lần kiểm VAD gần nhất CÒN nghe thấy tiếng nói.
        # Không có nó thì chỉ biết "vừa mất tiếng nói", không biết đã im lặng bao lâu.
        self.last_speech_check_time_abs = 0.0

        # Kết quả lần kiểm VAD gần nhất: None = chưa kiểm lần nào. Chỉ khi đã kiểm và
        # KHÔNG có tiếng nói thì mới được phép bỏ bớt audio ở đầu buffer — bỏ audio
        # chưa kiểm là có thể bỏ mất tiếng nói.
        self.last_check_had_speech = None

        # Idle break tracking
        self.idle_break_detected = False

        logger.debug(
            f"StreamingVADChunkBuilder initialized: vad_threshold={vad_threshold}, silence_gap={self.silence_gap_threshold}"
        )

    def build(self, audio: np.ndarray) -> List[AudioChunk]:
        """Not used for streaming - use add_audio() and get_ready_chunks() instead."""
        raise NotImplementedError(
            "Use add_audio() and get_ready_chunks() for streaming"
        )

    def add_audio(self, audio_chunk: np.ndarray):
        """
        Add audio chunk to buffer.

        Args:
            audio_chunk: New audio samples to add
        """
        self.audio_buffer = np.append(self.audio_buffer, audio_chunk)

    def check_speech(self) -> bool:
        """
        Check if current buffer contains speech.

        Uses adaptive checking to reduce VAD overhead.

        Returns:
            True if speech detected, False otherwise
        """
        buffer_duration = self.get_pending_duration()

        # Need minimum audio for VAD
        if buffer_duration < self.min_speech_duration:
            return False

        # Adaptive VAD checking (don't check too frequently).
        # Mốc thời gian dùng trục TUYỆT ĐỐI của phiên: buffer có thể NGẮN LẠI (cắt khung,
        # trượt cửa sổ lúc chờ tiếng nói), nên so theo độ dài buffer sẽ ra hiệu số âm
        # và rơi mãi vào nhánh "dùng kết quả cũ" — kiểm VAD không bao giờ chạy lại.
        current_time = self._absolute_time()
        if current_time - self.last_vad_check_time < self.vad_check_interval:
            # Use last result
            cached = (
                len(self.vad_history) > 0 and self.vad_history[-1] > self.vad.threshold
            )
            self.last_check_had_speech = cached
            return cached

        try:
            # Check the last ~1.5s window (get_speech_probability samples
            # multiple 512-sample windows inside it, so short pauses don't
            # cause false negatives)
            check_window = int(SPEECH_PROB_CHECK_WINDOW_S * SAMPLING_RATE)
            if len(self.audio_buffer) < 512:
                return False

            audio_to_check = self.audio_buffer[-check_window:]

            speech_prob = self.vad.get_speech_probability(audio_to_check)
            self.last_speech_prob = speech_prob
            self.vad_history.append(speech_prob)
            self.last_vad_check_time = current_time

            # Keep only recent history (last 20 checks)
            if len(self.vad_history) > 20:
                self.vad_history.pop(0)

            is_speech = speech_prob > self.vad.threshold
            self.last_check_had_speech = is_speech
            if is_speech:
                # Mốc thời gian TUYỆT ĐỐI (trục thời gian phiên) của lần kiểm còn nghe
                # thấy tiếng nói — cơ sở để đo khoảng lặng ở đuôi buffer.
                self.last_speech_check_time_abs = current_time
            logger.debug(f"VAD check: prob={speech_prob:.3f}, is_speech={is_speech}")

            return is_speech

        except Exception as e:
            logger.error(f"VAD check error: {e}")
            return False

    def get_ready_chunks(self) -> List[AudioChunk]:
        """
        Get chunks that are ready for transcription.

        Uses adaptive strategy:
        - Chunk on silence gaps (speech-aware)
        - Chunk on max duration (prevent too long chunks)
        - Keep overlap for deduplication

        Returns:
            List of ready chunks (may be empty)
        """
        chunks = []
        buffer_duration = self.get_pending_duration()

        # Kiểm VAD chạy TRƯỚC ngưỡng `min_chunk_duration`. Ngưỡng đó chỉ để chặn CẮT
        # khung quá ngắn, không phải để chặn NGHE: nếu để sau ngưỡng, buffer phải tích
        # tới 3,5 giây mới được kiểm ⇒ khung sau mang theo tới 3,5 giây im lặng ở đầu,
        # và tiếng nói mới chỉ được nhận ra muộn hơn cần thiết.
        has_speech = self.check_speech()

        # Dọn phần audio ĐÃ KIỂM & chắc chắn KHÔNG có tiếng nói ở đầu buffer (xem
        # `_slide_idle_window`). Không dọn khi còn câu đang dở, và không dọn khi lần kiểm
        # gần nhất còn thấy tiếng nói — bỏ audio như vậy là bỏ mất nội dung.
        if self.speech_start_time is None and self.last_check_had_speech is False:
            self._slide_idle_window()
            buffer_duration = self.get_pending_duration()

        # Need minimum audio
        if buffer_duration < self.config.min_chunk_duration:
            logger.debug(
                f"[DIAG] get_ready_chunks: buffer={buffer_duration:.2f}s < min_chunk={self.config.min_chunk_duration}s → too short"
            )
            return chunks

        if len(self.audio_buffer) > 0:
            rms = float(np.sqrt(np.mean(np.square(self.audio_buffer.astype(np.float64)))))
        else:
            rms = 0.0
        silence_lb = self._tail_silence_lower_bound()
        logger.debug(
            f"[DIAG] get_ready_chunks: buffer={buffer_duration:.2f}s has_speech={has_speech} "
            f"speech_prob={self.last_speech_prob:.3f} rms={rms:.4f} "
            f"speech_start={self.speech_start_time} silence_lb={silence_lb:.2f}s"
        )

        # Chưa từng có tiếng nói trong buffer này (im lặng từ đầu phiên, hoặc ngay sau
        # khi cắt khung): giữ buffer ở dạng cửa sổ trượt ngắn, và bỏ hẳn khi khoảng lặng
        # đã đủ dài. Không trượt thì khoảng lặng dài sẽ nằm GIỮA khung sau.
        if not has_speech and self.speech_start_time is None:
            if silence_lb >= self.config.idle_break_duration:
                logger.debug(
                    f"[DIAG] Idle break: silence={silence_lb:.2f}s >= "
                    f"idle_break={self.config.idle_break_duration}s → new segment"
                )
                now = self._absolute_time()
                self.audio_buffer = np.array([], dtype=np.float32)
                self.buffer_start_time = now
                self.vad_history.clear()
                self.last_speech_check_time_abs = 0.0
                self.idle_break_detected = True
            return chunks

        # Has speech
        if self.speech_start_time is None:
            # Mark speech start
            self.speech_start_time = self.buffer_start_time

        # Trần cứng của MỘT khung. Không khung nào được dài hơn `max_chunk_duration`:
        # `validate_chunk` sẽ từ chối, và ta mất trắng đoạn audio đó. Vì vậy người nói
        # liền không ngắt thì cắt tại trần khung, PHẦN CÒN LẠI vẫn ở trong buffer.
        over_max = buffer_duration >= self.config.max_chunk_duration
        # Van an toàn: buffer phình quá `buffer_max_duration` mà vẫn không cắt được gì
        # (khung bị chốt an toàn từ chối) ⇒ dọn để không kẹt cứng.
        safety_drop = buffer_duration >= self.config.buffer_max_duration

        # Cắt theo ĐỒNG HỒ (buffer_duration >= chunk_size) chính là LỖI CŨ: mọi khung
        # đều đúng `chunk_size` giây bất kể điểm cắt nằm giữa câu ⇒ đo được mất ~43%
        # nội dung. Nay chỉ cắt ở điểm AN TOÀN: đuôi buffer đã im lặng thật sự, hoặc
        # chạm trần khung. `chunk_size` lùi về đúng vai trò MỤC TIÊU: khoảng lặng ngắn
        # chỉ cắt khi đã gom đủ mục tiêu; khoảng lặng dài (>= LONG_PAUSE_S) cắt ngay.
        pause_long = silence_lb >= LONG_PAUSE_S
        cut_floor = (
            self.config.min_chunk_duration
            if pause_long
            else max(self.config.chunk_size, self.config.min_chunk_duration)
        )
        silence_cut = (
            self.speech_start_time is not None
            and silence_lb >= max(MIN_PAUSE_CUT_S, self.config.silence_threshold)
            and buffer_duration >= cut_floor
        )

        logger.debug(
            f"[DIAG] Has speech: silence_lb={silence_lb:.2f}s pause_long={pause_long} "
            f"over_max={over_max} cut_floor={cut_floor:.2f}s "
            f"buffer={buffer_duration:.2f}s → silence_cut={silence_cut}"
        )

        if not (silence_cut or over_max):
            return chunks

        cut_time = None
        if silence_cut:
            # Khung kết thúc tại chỗ tiếng nói đã dứt. `last_speech_check_time_abs` là lần
            # kiểm CUỐI còn nghe thấy tiếng nói; lần kiểm im lặng kế tiếp (cách một nhịp)
            # cho biết tiếng nói đã dứt TRƯỚC `T_s - (cửa sổ kiểm - nhịp kiểm)`, nên
            # `T_s - nhịp kiểm` chắc chắn KHÔNG cắt vào tiếng nói, mà cũng không giữ lại
            # quá nửa giây im lặng.
            estimate = self.last_speech_check_time_abs - max(self.vad_check_interval, 0.1)
            if estimate - self.buffer_start_time >= MIN_TRIMMED_CHUNK_S:
                cut_time = estimate
        elif over_max:
            cut_time = self.buffer_start_time + self.config.max_chunk_duration

        chunk = self._create_chunk_from_buffer(cut_time)
        if chunk:
            chunks.append(chunk)
            # KHÔNG truyền `cut_time` xuống đây: buffer phải giữ MẠCH LIÊN TỤC thời gian
            # (chỉ bỏ bớt audio ở ĐẦU và cập nhật `buffer_start_time` tương ứng). Cắt bỏ
            # audio ở giữa/đuôi buffer sẽ tạo khoảng trống giữa mẫu cũ và audio mới ⇒ mọi
            # mốc thời gian sau đó lệch dần.
            self._reset_buffer_state()
        elif safety_drop:
            logger.warning(
                f"[DIAG] Safety drop: khung bị từ chối và buffer vượt "
                f"{self.config.buffer_max_duration}s → BỎ {buffer_duration:.2f}s audio"
            )
            now = self._absolute_time()
            self.audio_buffer = np.array([], dtype=np.float32)
            self.buffer_start_time = now

        return chunks

    def _create_chunk_from_buffer(self, cut_time: Optional[float] = None) -> Optional[AudioChunk]:
        """
        Create chunk from current buffer.

        `cut_time` (tuỳ chọn): thời điểm KẾT THÚC khung. Dùng khi cắt ở khoảng lặng để
        khung không kéo theo khoảng lặng thừa ở đuôi; phần audio sau `cut_time` bị bỏ
        (xem `_reset_buffer_state`).
        """
        buffer_duration = self.get_pending_duration()
        buffer_end = self.buffer_start_time + buffer_duration

        end_time = buffer_end if cut_time is None else min(cut_time, buffer_end)
        duration = end_time - self.buffer_start_time

        # Khung cắt ở khoảng lặng có thể ngắn hơn `min_chunk_duration` — đó là một
        # phát ngôn ngắn HỢP LỆ; chỉ giữ sàn an toàn MIN_TRIMMED_CHUNK_S để không cắt vụn.
        floor = self.config.min_chunk_duration if cut_time is None else MIN_TRIMMED_CHUNK_S
        if duration < floor:
            return None

        end_idx = int(max(0.0, duration) * SAMPLING_RATE)
        if cut_time is not None:
            # Trần khung tính theo SỐ MẪU (số nguyên) — khung không thể vượt trần vì
            # lý do biểu diễn số thực; phần vượt (nếu có) ở lại buffer cho khung sau.
            end_idx = min(
                end_idx, int(self.config.max_chunk_duration * SAMPLING_RATE + 0.5)
            )
        # Chốt thời lượng theo số mẫu: `chunk.duration` trở thành giá trị biểu diễn được
        # chính xác, không sinh ra giá trị lớn hơn trần một cách giả tạo.
        duration = end_idx / SAMPLING_RATE
        end_time = self.buffer_start_time + duration
        chunk = AudioChunk(
            audio=self.audio_buffer[:end_idx].copy(),
            start_time=self.buffer_start_time,
            end_time=end_time,
        )

        if not self.validate_chunk(chunk, min_duration=floor):
            logger.debug(f"Invalid chunk: {chunk}")
            return None

        logger.info(f"Created chunk: {chunk}")
        return chunk

    def _reset_buffer_state(self):
        """
        Reset buffer state after creating chunk.

        Giữ `overlap` giây CUỐI buffer làm ngữ cảnh cho khung sau (phục vụ khử trùng lặp),
        và nâng `buffer_start_time` đúng bằng phần đã bỏ ⇒ buffer luôn là một đoạn audio
        LIÊN TỤC theo thời gian (không có khoảng trống giữa mẫu cũ và audio mới).
        """
        buffer_duration = self.get_pending_duration()

        overlap_samples = int(self.config.overlap * SAMPLING_RATE)
        if len(self.audio_buffer) > overlap_samples:
            self.audio_buffer = self.audio_buffer[-overlap_samples:].copy()
            self.buffer_start_time += buffer_duration - self.config.overlap
        else:
            self.audio_buffer = np.array([], dtype=np.float32)
            self.buffer_start_time += buffer_duration

        # Reset speech tracking
        self.speech_start_time = None
        self.vad_history.clear()
        self.last_vad_check_time = 0.0
        self.idle_break_detected = False

        logger.debug(f"Buffer reset: kept {len(self.audio_buffer)} samples for overlap")

    def _absolute_time(self) -> float:
        """Thời điểm kết thúc audio hiện có, trên trục thời gian của cả phiên."""
        return self.buffer_start_time + self.get_pending_duration()

    def _tail_silence_lower_bound(self) -> float:
        """
        CẬN DƯỚI độ dài khoảng lặng ở đuôi buffer (giây); 0.0 nếu đang có tiếng nói.

        Mỗi lần kiểm VAD lấy MAX xác suất trên các cửa sổ 32ms rải khắp
        `SPEECH_PROB_CHECK_WINDOW_S` giây cuối ⇒ "dưới ngưỡng" nghĩa là gần như chắc
        chắn không có tiếng nói trong cả cửa sổ đó. Nếu lần kiểm CUỐI còn nghe thấy
        tiếng nói tại thời điểm T, tiếng nói nằm trong [T - window, T]; lần kiểm im lặng
        kế tiếp (cách T một nhịp `interval`) lại phủ [T + interval - window, T + interval]
        ⇒ tiếng nói đã dứt trong [T - window, T - window + interval]. Vậy mốc SỚM NHẤT
        có thể đã hết tiếng nói là `T - (window - interval)`; khoảng lặng tính từ mốc đó
        là cận dưới an toàn (không bao giờ cắt vào chỗ còn tiếng nói).

        Ghi chú: hàm `_detect_silence_gap` cũ đã bị bỏ. Nó duyệt `vad_history` từ cuối
        lên và dừng ngay ở phần tử mới nhất, mà nó chỉ được gọi khi `has_speech == True`
        — tức phần tử mới nhất LUÔN trên ngưỡng ⇒ hàm đó KHÔNG BAO GIỜ trả về True
        (mã chết). Nay dùng mốc thời gian của lần kiểm còn tiếng nói.
        """
        if self.last_speech_check_time_abs <= 0.0:
            return 0.0
        if self.vad_history and self.vad_history[-1] > self.vad.threshold:
            return 0.0  # lần kiểm mới nhất vẫn còn tiếng nói
        window = SPEECH_PROB_CHECK_WINDOW_S - max(self.vad_check_interval, 0.1)
        return max(0.0, self._absolute_time() - self.last_speech_check_time_abs + window)

    def _slide_idle_window(self):
        """
        Bỏ phần audio ĐÃ ĐƯỢC KIỂM VAD và đã xử lý ở ĐẦU buffer.

        Chỉ bỏ tới mốc `lần kiểm VAD cuối - cửa sổ kiểm`: phần sau mốc đó là audio
        CHƯA được kiểm, phải giữ nguyên. Nhờ vậy:
        - khoảng lặng không tích tụ rồi lọt vào giữa khung sau;
        - buffer vẫn luôn đủ dài để lớn dần và được kiểm tiếp (không kẹt cứng);
        - không bao giờ bỏ audio chưa kiểm (có thể là tiếng nói).
        """
        if self.last_vad_check_time <= 0.0:
            return
        keep_from = self.last_vad_check_time - SPEECH_PROB_CHECK_WINDOW_S
        if keep_from <= self.buffer_start_time:
            return
        drop_samples = int((keep_from - self.buffer_start_time) * SAMPLING_RATE)
        if drop_samples <= 0:
            return
        self.audio_buffer = self.audio_buffer[drop_samples:].copy()
        self.buffer_start_time = keep_from
        logger.debug(
            f"Idle slide: dropped {drop_samples / SAMPLING_RATE:.2f}s of already-checked audio"
        )

    def force_chunk(self) -> Optional[AudioChunk]:
        """
        Force create chunk from current buffer (for finalization).

        Returns:
            Chunk or None if buffer empty
        """
        if len(self.audio_buffer) == 0:
            return None

        chunk = self._create_chunk_from_buffer()
        if chunk:
            self.audio_buffer = np.array([], dtype=np.float32)
            self.buffer_start_time += chunk.duration
            self.speech_start_time = None
            self.vad_history.clear()

        return chunk

    def has_pending(self) -> bool:
        """Check if there's pending audio in buffer."""
        return len(self.audio_buffer) > 0

    def get_pending_duration(self) -> float:
        """Get duration of pending audio in buffer."""
        return len(self.audio_buffer) / SAMPLING_RATE

    def get_speech_ratio(self) -> float:
        """
        Get ratio of speech in recent VAD history.

        Returns:
            Ratio between 0.0 and 1.0
        """
        if not self.vad_history:
            return 0.0

        speech_count = sum(1 for prob in self.vad_history if prob > self.vad.threshold)
        return speech_count / len(self.vad_history)

    def reset(self):
        """Reset streaming state."""
        self.audio_buffer = np.array([], dtype=np.float32)
        self.buffer_start_time = 0.0
        self.speech_start_time = None
        self.last_speech_end_time = 0.0
        self.vad_history.clear()
        self.last_vad_check_time = 0.0
        self.idle_break_detected = False

        logger.debug("StreamingVADChunkBuilder reset")

class StreamingFixedChunkBuilder(ChunkBuilder):
    """
    Incremental fixed-length chunking for real-time streaming.
    Does not use VAD, just chunks based on time.
    """

    def __init__(self, config: Optional[ChunkConfig] = None):
        super().__init__(config)
        self.audio_buffer = np.array([], dtype=np.float32)
        self.buffer_start_time = 0.0
        # Pipeline (realtime_transcriber) đọc các attribute này trên builder
        # bất kể loại — giữ interface đồng nhất để không AttributeError.
        self.vad_history = []
        self.idle_break_detected = False

    def build(self, audio: np.ndarray) -> List[AudioChunk]:
        """Not used for streaming - use add_audio() and get_ready_chunks() instead."""
        raise NotImplementedError(
            "Use add_audio() and get_ready_chunks() for streaming"
        )

    def add_audio(self, audio_chunk: np.ndarray):
        """Add audio chunk to buffer."""
        self.audio_buffer = np.append(self.audio_buffer, audio_chunk)

    def check_speech(self) -> bool:
        """Always returns True as VAD is disabled."""
        return True

    def get_ready_chunks(self) -> List[AudioChunk]:
        """Get chunks ready for transcription based on time."""
        chunks = []
        buffer_duration = len(self.audio_buffer) / SAMPLING_RATE

        if buffer_duration >= self.config.chunk_size:
            chunk = AudioChunk(
                audio=self.audio_buffer.copy(),
                start_time=self.buffer_start_time,
                end_time=self.buffer_start_time + buffer_duration,
            )
            chunks.append(chunk)
            self._reset_buffer_state()

        return chunks

    def _reset_buffer_state(self):
        """Reset buffer state after creating chunk, keeping overlap."""
        buffer_duration = len(self.audio_buffer) / SAMPLING_RATE
        overlap_samples = int(self.config.overlap * SAMPLING_RATE)

        if len(self.audio_buffer) > overlap_samples:
            self.audio_buffer = self.audio_buffer[-overlap_samples:]
            self.buffer_start_time += buffer_duration - self.config.overlap
        else:
            self.audio_buffer = np.array([], dtype=np.float32)
            self.buffer_start_time += buffer_duration

    def force_chunk(self) -> Optional[AudioChunk]:
        """Force create chunk from current buffer."""
        if len(self.audio_buffer) == 0:
            return None

        buffer_duration = len(self.audio_buffer) / SAMPLING_RATE
        chunk = AudioChunk(
            audio=self.audio_buffer.copy(),
            start_time=self.buffer_start_time,
            end_time=self.buffer_start_time + buffer_duration,
        )
        self.audio_buffer = np.array([], dtype=np.float32)
        self.buffer_start_time += buffer_duration
        return chunk

    def has_pending(self) -> bool:
        return len(self.audio_buffer) > 0

    def get_pending_duration(self) -> float:
        return len(self.audio_buffer) / SAMPLING_RATE

    def get_speech_ratio(self) -> float:
        return 1.0

    def reset(self):
        """Reset streaming state."""
        self.audio_buffer = np.array([], dtype=np.float32)
        self.buffer_start_time = 0.0
