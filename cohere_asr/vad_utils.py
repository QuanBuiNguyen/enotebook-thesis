"""
Silero VAD Integration
Voice Activity Detection using Silero VAD
"""

import asyncio
import threading
import logging
import sys

_TORCH_AVAILABLE = False
try:
    import torch

    _TORCH_AVAILABLE = True
except ImportError:
    torch = None
    logger = logging.getLogger(__name__)
    logger.warning("torch not available - VAD will be disabled")

from typing import Dict, List, Optional, Tuple

import numpy as np

logger = logging.getLogger(__name__)

# VAD parameters
VAD_DEFAULT_THRESHOLD = 0.38  # Balanced for Vietnamese (was 0.25, adjusted 2026-05-06)
VAD_MIN_SPEECH_DURATION_S = 0.2  # 180-250ms is sweet spot for Vietnamese
VAD_MIN_SILENCE_DURATION_S = 0.5  # Prevent cutting mid-sentence (research 2026-07: VN sweet spot 0.4-0.5s)
VAD_SAMPLING_RATE = 16000

# Speech padding - important for preserving Vietnamese tone boundaries
VAD_SPEECH_PAD_MS = 300  # 200-300ms (research 2026-07: shorter pad avoids hallucination at stream start)

# Smoothing window for stable predictions
VAD_SMOOTH_WINDOW = 5

# Silero VAD requires 512-sample chunks
SILERO_CHUNK_SIZE = 512

# Speech probability check window
SPEECH_PROB_CHECK_WINDOW_S = 1.5
SPEECH_PROB_MIN_AUDIO_S = 0.1


# Global VAD model cache with async-safe loading
_vad_model = None
_vad_utils = None
_vad_loading_lock = asyncio.Lock()


async def get_vad_model():
    """Load Silero VAD model (async-safe)"""
    global _vad_model, _vad_utils

    if _vad_model is not None:
        return _vad_model, _vad_utils

    async with _vad_loading_lock:
        if _vad_model is not None:
            return _vad_model, _vad_utils
        try:
            _vad_model, _vad_utils = torch.hub.load(
                repo_or_dir="snakers4/silero-vad",
                model="silero_vad",
                trust_repo=True,
            )
            logger.info("Silero VAD loaded")
        except Exception as e:
            logger.warning(f"Failed to load Silero VAD: {e}")
            _vad_model = None
            _vad_utils = None

    return _vad_model, _vad_utils


def get_vad_model_sync():
    """Synchronous wrapper for get_vad_model (for non-async contexts)"""
    global _vad_model, _vad_utils

    if _vad_model is not None:
        return _vad_model, _vad_utils

    try:
        _vad_model, _vad_utils = torch.hub.load(
            repo_or_dir="snakers4/silero-vad",
            model="silero_vad",
            trust_repo=True,
        )
        logger.info("Silero VAD loaded")
    except Exception as e:
        logger.warning(f"Failed to load Silero VAD: {e}")
        _vad_model = None
        _vad_utils = None

    return _vad_model, _vad_utils


# D8: mô hình Silero (TorchScript, có trạng thái RNN) được dùng chung giữa các luồng xử lý tệp
# (NUM_WORKERS=2) và phiên thời gian thực. Gọi song song làm hỏng trạng thái/bộ nhớ (lỗi
# "select(): index 1 out of range", tiến trình chết với "malloc(): unsorted double linked list
# corrupted"). Mọi lời gọi mô hình đi qua khóa này. get_speech_timestamps tự reset_states() ở
# đầu mỗi lời gọi nên tuần tự hóa không đổi kết quả của từng lời gọi.
_VAD_INFER_LOCK = threading.RLock()


def run_get_speech_timestamps(
    get_speech_timestamps, audio_tensor, model, threshold, sampling_rate,
    speech_pad_ms: int = VAD_SPEECH_PAD_MS,
):
    """Handle Silero API variants that may or may not take model arg."""
    with _VAD_INFER_LOCK:
        return _run_get_speech_timestamps(get_speech_timestamps, audio_tensor, model, threshold,
                                          sampling_rate, speech_pad_ms)


def _run_get_speech_timestamps(get_speech_timestamps, audio_tensor, model, threshold, sampling_rate,
                               speech_pad_ms):
    try:
        return get_speech_timestamps(
            audio_tensor,
            model,
            threshold=threshold,
            sampling_rate=sampling_rate,
            speech_pad_ms=speech_pad_ms,
        )
    except TypeError:
        return get_speech_timestamps(
            audio_tensor,
            threshold=threshold,
            sampling_rate=sampling_rate,
            speech_pad_ms=speech_pad_ms,
        )


class VADUnavailableError(RuntimeError):
    """VAD KHÔNG KHẢ DỤNG: thiếu model hoặc bộ dò ném lỗi.

    Cố ý tách khỏi kết quả "không phát hiện tiếng nói" (danh sách rỗng). Trước đây hai trường hợp
    này bị gộp làm một ⇒ đường tệp âm thầm giải mã CẢ TỆP khi VAD không chạy, và mô hình sinh ra chữ
    không ai nói (đo 2026-10-03: im lặng 116 từ/phút). Xem docs/ke-hoach-sua-asr-2026-10-04.md.
    """


class SileroVAD:
    """Silero VAD wrapper"""

    def __init__(
        self,
        threshold: float = VAD_DEFAULT_THRESHOLD,
        min_speech_duration: float = VAD_MIN_SPEECH_DURATION_S,
        min_silence_duration: float = VAD_MIN_SILENCE_DURATION_S,
        sampling_rate: int = VAD_SAMPLING_RATE,
    ):
        self.threshold = threshold
        self.min_speech_duration = min_speech_duration
        self.min_silence_duration = min_silence_duration
        self.sampling_rate = sampling_rate

        self.model, self.utils = get_vad_model_sync()
        if self.utils:
            self.get_speech_timestamps = self.utils[0]
            self.collect_chunks = self.utils[1]

    def __call__(self, audio: np.ndarray) -> Optional[List[Dict]]:
        """Detect speech segments"""
        if self.model is None:
            return None

        if isinstance(audio, np.ndarray):
            audio_tensor = torch.from_numpy(audio).float()
        else:
            audio_tensor = audio

        with torch.no_grad():
            speech_timestamps = run_get_speech_timestamps(
                self.get_speech_timestamps,
                audio_tensor,
                self.model,
                threshold=self.threshold,
                sampling_rate=self.sampling_rate,
                speech_pad_ms=VAD_SPEECH_PAD_MS,
            )

        return speech_timestamps

    @property
    def available(self) -> bool:
        """True nếu bộ dò thật sự chạy được (có model + có hàm lấy mốc)."""
        return self.model is not None and getattr(self, "get_speech_timestamps", None) is not None

    def detect(self, audio: np.ndarray) -> List[Dict]:
        """Như `__call__` nhưng LỖI RÕ khi VAD không khả dụng.

        Dùng hàm này ở mọi chỗ cần PHÂN BIỆT "không có tiếng nói" (trả danh sách rỗng) với
        "VAD không chạy được" (ném VADUnavailableError). `__call__` giữ nguyên hợp đồng cũ
        (trả None) cho các chỗ chỉ cần biết có/không.
        """
        if not self.available:
            raise VADUnavailableError(
                "Silero VAD không khả dụng: model chưa nạp hoặc nạp lỗi (kiểm torch + torch.hub)"
            )
        try:
            segs = self(audio)
        except Exception as e:  # lỗi của bộ dò cũng KHÔNG được coi là "không có lời"
            raise VADUnavailableError(f"Silero VAD lỗi khi chạy: {e}") from e
        if segs is None:
            raise VADUnavailableError("Silero VAD trả None dù model có mặt")
        return segs

    def has_speech(self, audio: np.ndarray) -> bool:
        """Check if audio contains speech"""
        segments = self(audio)
        return segments is not None and len(segments) > 0

    def get_speech_probability(self, audio: np.ndarray) -> float:
        """Xác suất tiếng nói LỚN NHẤT thật sự trên toàn bộ audio (chạy hết khung, không dừng sớm).

        SỬA 2026-10-04 (phép đo của chính mình bị sai): bản cũ lấy ~8 cửa sổ rời, **reset trạng thái mỗi
        cửa sổ** và **dừng ngay khi vượt threshold** ⇒ giá trị trả về bị chặn trên ở mép threshold, KHÔNG
        phải cực đại thật. Ví dụ chuỗi thật [0,39 · 0,90 · 0,10] trả 0,39 và bỏ qua 0,90. Vì vậy mọi so
        sánh p_max giữa hai loại audio (nhạc so với lời nhỏ trên nhạc) bằng hàm cũ là KHÔNG hợp lệ.
        Nay: giữ trạng thái xuyên suốt (reset một lần ở đầu, đúng cách dùng streaming của Silero), chạy
        HẾT khung 512 mẫu, trả cực đại thật.
        """
        chuoi = self.speech_prob_series(audio)
        return float(np.max(chuoi)) if len(chuoi) else 0.0

    def speech_prob_series(self, audio: np.ndarray) -> np.ndarray:
        """Chuỗi xác suất LIÊN TỤC theo từng khung 512 mẫu (dùng để chẩn đoán/phân vị).

        Trạng thái model được reset ĐÚNG MỘT LẦN ở đầu rồi giữ nguyên giữa các khung — khác bản cũ
        (reset mỗi cửa sổ) nên chuỗi này mới là phân bố xác suất thật của audio.
        """
        if self.model is None:
            return np.zeros(0, dtype=np.float32)
        if len(audio) < SILERO_CHUNK_SIZE:
            return np.zeros(0, dtype=np.float32)

        audio_tensor = torch.from_numpy(np.asarray(audio, dtype=np.float32)).float()
        num_chunks = len(audio_tensor) // SILERO_CHUNK_SIZE
        ra = np.zeros(num_chunks, dtype=np.float32)
        with _VAD_INFER_LOCK, torch.no_grad():  # D8: reset + cả chuỗi khung phải liền một mạch
            reset = getattr(self.model, "reset_states", None)
            if reset is not None:
                reset()
            for i in range(num_chunks):
                chunk = audio_tensor[i * SILERO_CHUNK_SIZE : (i + 1) * SILERO_CHUNK_SIZE]
                ra[i] = float(self.model(chunk.unsqueeze(0), self.sampling_rate).item())
        return ra


class VADIterator:
    """Streaming VAD iterator with state management"""

    def __init__(
        self,
        threshold: float = VAD_DEFAULT_THRESHOLD,
        min_speech_duration: float = VAD_MIN_SPEECH_DURATION_S,
        min_silence_duration: float = VAD_MIN_SILENCE_DURATION_S,
        sampling_rate: int = VAD_SAMPLING_RATE,
    ):
        self.threshold = threshold
        self.min_speech_duration = min_speech_duration
        self.min_silence_duration = min_silence_duration
        self.sampling_rate = sampling_rate

        self.model, self.utils = get_vad_model_sync()
        if self.utils:
            self.get_speech_timestamps = self.utils[0]
        self.reset_states()

    def reset_states(self):
        """Reset VAD states"""
        self.prev_speech_end = 0.0
        self.current_position = 0.0

    def __call__(self, audio: np.ndarray) -> Optional[Dict]:
        """Process audio chunk, return speech segment if detected"""
        if self.model is None:
            return None

        if isinstance(audio, np.ndarray):
            audio_tensor = torch.from_numpy(audio).float()
        else:
            audio_tensor = audio

        # Get speech timestamps (same API handling as SileroVAD.__call__)
        speech_timestamps = run_get_speech_timestamps(
            self.get_speech_timestamps,
            audio_tensor,
            self.model,
            threshold=self.threshold,
            sampling_rate=self.sampling_rate,
        )

        if not speech_timestamps:
            return None

        # Get first speech segment
        segment = speech_timestamps[0]

        start_time = segment.get("start", 0) / self.sampling_rate
        end_time = segment.get("end", 0) / self.sampling_rate

        # Filter short segments
        duration = end_time - start_time
        if duration >= self.min_speech_duration:
            return {"start": start_time, "end": end_time}

        return None

    def finalize(self) -> Optional[Dict]:
        """Finalize and return remaining segment"""
        if hasattr(self, "prev_speech_end") and self.prev_speech_end > 0:
            return {"start": 0, "end": self.prev_speech_end}
        return None


class FixedVADIterator:
    """Streaming VAD iterator with internal buffer for arbitrary audio lengths.

    Silero VAD requires 512-sample chunks. This class buffers incoming audio
    and feeds it in proper-sized chunks to handle arbitrary audio lengths.

    Improvements (2026-05-06):
    - Added speech_pad_ms to preserve sentence boundaries
    - Added probability smoothing for stability
    - Added global model caching
    """

    def __init__(
        self,
        threshold: float = VAD_DEFAULT_THRESHOLD,
        min_speech_duration: float = VAD_MIN_SPEECH_DURATION_S,
        sampling_rate: int = VAD_SAMPLING_RATE,
        speech_pad_ms: int = 400,
        smooth_window: int = 5,
    ):
        self.threshold = threshold
        self.min_speech_duration = min_speech_duration
        self.sampling_rate = sampling_rate
        self.chunk_size = SILERO_CHUNK_SIZE  # Silero requires 512 samples

        # Speech padding - preserve sentence boundaries (important for Vietnamese)
        self.speech_pad_ms = speech_pad_ms
        self.speech_pad_samples = int(speech_pad_ms * sampling_rate / 1000)

        # Probability smoothing - reduce flicker at boundaries
        self.smooth_window = smooth_window
        self.prob_history = []

        # Global model cache
        self.model = None
        self.utils = None
        self.get_speech_timestamps = None
        self.buffer = np.array([], dtype=np.float32)
        self.prev_speech_end = 0.0
        self._loaded = False

    @classmethod
    def get_model(cls):
        """Get cached model - ensures model loads only once"""
        if not hasattr(cls, "_cached_model"):
            try:
                import torch.hub

                cls._cached_model, cls._cached_utils = torch.hub.load(
                    repo_or_dir="snakers4/silero-vad",
                    model="silero_vad",
                    trust_repo=True,
                )
            except Exception as e:
                logger.warning(f"Failed to load Silero VAD: {e}")
                cls._cached_model = None
                cls._cached_utils = None
        return cls._cached_model, cls._cached_utils

    def load(self):
        """Load VAD model using cache"""
        if self._loaded:
            return
        self.model, self.utils = self.get_model()
        if self.utils:
            self.get_speech_timestamps = self.utils[0]
        self._loaded = True

    def __call__(self, audio: np.ndarray) -> Optional[Dict]:
        """Process audio chunk, buffer and return speech segments"""
        if self.model is None:
            self.load()

        self.buffer = np.concatenate([self.buffer, audio])

        while len(self.buffer) >= self.chunk_size:
            chunk = self.buffer[: self.chunk_size]
            self.buffer = self.buffer[self.chunk_size :]

            chunk_tensor = torch.from_numpy(chunk).float().unsqueeze(0)

            with torch.no_grad():
                speech_timestamps = run_get_speech_timestamps(
                    self.get_speech_timestamps,
                    chunk_tensor.squeeze(0),
                    self.model,
                    threshold=self.threshold,
                    sampling_rate=self.sampling_rate,
                )

            # Probability smoothing - use window of recent predictions
            has_speech = len(speech_timestamps) > 0
            self.prob_history.append(1.0 if has_speech else 0.0)
            if len(self.prob_history) > self.smooth_window:
                self.prob_history.pop(0)

            # Use smoothed prediction
            avg_prob = sum(self.prob_history) / len(self.prob_history)
            use_speech = avg_prob >= (
                self.threshold * 0.7
            )  # Lower threshold for smoothed

            if speech_timestamps and use_speech:
                for seg in speech_timestamps:
                    start_sample = seg.get("start", 0)
                    end_sample = seg.get("end", 0)

                    duration = (end_sample - start_sample) / self.sampling_rate
                    if duration >= self.min_speech_duration:
                        # Apply speech padding (before start, after end)
                        actual_start = self.prev_speech_end + max(
                            0,
                            (start_sample / self.sampling_rate)
                            - (self.speech_pad_ms / 1000),
                        )
                        actual_end = (
                            self.prev_speech_end
                            + (end_sample / self.sampling_rate)
                            + (self.speech_pad_ms / 1000)
                        )
                        self.prev_speech_end = actual_end

                        return {"start": actual_start, "end": actual_end}
            elif speech_timestamps and not use_speech:
                # Clear history if we have a long silence after speech
                if len(self.prob_history) > self.smooth_window:
                    self.prob_history = []

        return None

    def finalize(self) -> Optional[Dict]:
        """Return any remaining speech segment"""
        if self.prev_speech_end > 0:
            return {"start": 0, "end": self.prev_speech_end}
        return None

    def reset(self):
        """Reset state for new session"""
        self.buffer = np.array([], dtype=np.float32)
        self.prev_speech_end = 0.0
        self.prob_history = []
