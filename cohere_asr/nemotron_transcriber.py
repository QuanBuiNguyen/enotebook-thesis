"""Bộ phiên âm xem trực tiếp bằng model STREAMING Nemotron 3.5 (sherpa-onnx) — thay tầng xem trực tiếp.

Vì sao: đường xem trực tiếp hiện tại (Cohere chia khung 3s) đo được WER 18,86% trên tệp 104 phút, còn
model streaming Nemotron đo 13,64% trên cùng bộ tham chiếu; và vì luồng liền mạch nên **không sinh mảnh
lặp** (độ phủ 111,7% của cách cũ là do các mảnh chồng nhau).

Thiết kế:
- Audio vào theo khung 0,1s từ WebSocket; nạp thẳng vào một luồng sherpa-onnx duy nhất của cả phiên.
- Khi model tự ngắt lượt (`is_endpoint`), chốt đoạn vừa xong thành một "segment" có text + mốc thời gian,
  rồi `reset` luồng. Mốc tuyệt đối = `recognizer.start_time(stream) + timestamp tương đối`.
- `process_iter()` chỉ trả về các đoạn **mới chốt kể từ lần gọi trước** — đúng hợp đồng của adapter cũ.

Đo được (02/10/2026, image cohere-asr:v2.0.0, khung 0,1s): RTF giải mã **0,047** ⇒ thừa sức chạy thời gian thực.
"""
from __future__ import annotations

import glob
import logging
import os
import time
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional

import numpy as np

logger = logging.getLogger(__name__)

SAMPLE_RATE = 16000


@dataclass
class NemotronSegment:
    """Một đoạn văn bản đã chốt — cùng hình dạng với segment của bộ phiên âm cũ."""

    text: str
    start: float
    end: float
    speaker: str = ""

    def __repr__(self) -> str:  # pragma: no cover - chỉ để log gọn
        return f"NemotronSegment({self.start:.2f}-{self.end:.2f}, {self.text[:40]!r})"


@dataclass
class NemotronResult:
    """Kết quả một vòng xử lý — khớp các trường adapter/server đang đọc."""

    segments: List[NemotronSegment] = field(default_factory=list)
    buffer_text: str = ""
    speakers: Optional[List[Dict[str, Any]]] = None
    latency_ms: float = 0.0
    idle_break: bool = False
    auto_turn_boundary: bool = False
    auto_speaker: Optional[str] = None


def _find(model_dir: str, pattern: str) -> Optional[str]:
    hits = sorted(glob.glob(os.path.join(model_dir, pattern)))
    return hits[0] if hits else None


# Model dùng chung giữa các phiên: sherpa-onnx cho phép nhiều luồng trên cùng một recognizer, nên nạp
# MỘT LẦN là đủ. Nếu nạp theo từng phiên thì mỗi phiên mất thêm ~5-8 giây đầu (audio dồn lại chờ model).
_SHARED_RECOGNIZERS: Dict[Any, Any] = {}


def _shared_recognizer(model_dir: str, num_threads: int, rule1: float, rule2: float):
    key = (model_dir, int(num_threads), float(rule1), float(rule2))
    rec = _SHARED_RECOGNIZERS.get(key)
    if rec is None:
        import sherpa_onnx

        tokens = _find(model_dir, "tokens.txt")
        encoder = _find(model_dir, "encoder*.onnx")
        decoder = _find(model_dir, "decoder*.onnx")
        joiner = _find(model_dir, "joiner*.onnx")
        missing = [n for n, v in (("tokens.txt", tokens), ("encoder", encoder), ("decoder", decoder), ("joiner", joiner)) if not v]
        if missing:
            raise RuntimeError(f"Thiếu tệp model: {', '.join(missing)} (trong {model_dir})")
        logger.info("Nạp model Nemotron streaming (dùng chung): %s", os.path.basename(model_dir.rstrip("/")))
        rec = sherpa_onnx.OnlineRecognizer.from_transducer(
            tokens=tokens, encoder=encoder, decoder=decoder, joiner=joiner,
            num_threads=num_threads, sample_rate=SAMPLE_RATE, feature_dim=80,
            decoding_method="greedy_search", enable_endpoint_detection=True,
            rule1_min_trailing_silence=rule1, rule2_min_trailing_silence=rule2,
        )
        _SHARED_RECOGNIZERS[key] = rec
    return rec


class NemotronStreamingTranscriber:
    """Bọc sherpa-onnx `OnlineRecognizer` theo hợp đồng của `RealtimeTranscriber` (phần dùng thật)."""

    def __init__(
        self,
        model_dir: Optional[str] = None,
        language: str = "vi",
        num_threads: int = 8,
        rule1_min_trailing_silence: float = 2.4,
        rule2_min_trailing_silence: float = 1.2,
        frame_samples: int = 1600,
        idle_silence_seconds: float = 3.0,
        idle_rms_threshold: float = 0.0035,
        **kwargs: Any,
    ) -> None:
        self.model_dir = model_dir or os.environ.get("SHERPA_MODEL_DIR", "")
        self.language = language or "vi"
        self.num_threads = int(num_threads)
        self.rule1 = float(rule1_min_trailing_silence)
        self.rule2 = float(rule2_min_trailing_silence)
        self.frame_samples = int(frame_samples)
        self.idle_silence_seconds = float(idle_silence_seconds)
        self.idle_rms_threshold = float(idle_rms_threshold)

        self._recognizer = None
        self._stream = None
        self._pending: List[np.ndarray] = []          # audio chưa nạp vào luồng (float32, 16k)
        self._pending_samples = 0
        self._silence_run = 0.0                        # số giây im lặng liên tục
        self._committed: List[NemotronSegment] = []    # chờ gửi cho client (process_iter lấy ra)
        self._sent_upto = 0                            # chỉ số đã gửi, tránh lặp
        self._session_samples = 0                      # tổng mẫu đã nhận (trục thời gian phiên)
        self._total_segments = 0
        self._total_words = 0
        self._last_buffer_text = ""

        class _TokenCommitterStub:
            """Bộ phiên âm cũ bơm ngữ cảnh chống lặp câu; luồng thật không cần."""

            def __init__(self) -> None:
                self.context = ""

            def seed_context(self, text: str) -> None:
                self.context = text or ""

        self.token_committer = _TokenCommitterStub()

    # ── nạp model ────────────────────────────────────────────────────────────────
    def _ensure_recognizer(self):
        if self._recognizer is not None:
            return self._recognizer
        if not self.model_dir or not os.path.isdir(self.model_dir):
            raise RuntimeError(f"Không thấy thư mục model Nemotron: {self.model_dir!r}")
        self._recognizer = _shared_recognizer(self.model_dir, self.num_threads, self.rule1, self.rule2)
        self._new_stream()
        return self._recognizer

    def _new_stream(self) -> None:
        self._stream = self._recognizer.create_stream()
        try:
            self._stream.set_option("language", self.language)
        except Exception:
            logger.debug("Luồng không nhận tuỳ chọn language=%s (bản model này có thể đơn ngữ)", self.language)

    # ── audio vào ────────────────────────────────────────────────────────────────
    def insert_audio(self, audio: np.ndarray, metadata: Optional[Dict] = None) -> None:
        self._ensure_recognizer()
        samples = np.asarray(audio, dtype=np.float32).reshape(-1)
        if samples.size == 0:
            return
        peak = float(np.max(np.abs(samples)))

        self._pending.append(samples)
        self._pending_samples += int(samples.size)
        self._session_samples += int(samples.size)

        rms = float(np.sqrt(np.mean(np.square(samples))))
        seconds = samples.size / SAMPLE_RATE
        if rms < self.idle_rms_threshold:
            self._silence_run += seconds
        else:
            self._silence_run = 0.0

    def _feed_pending(self) -> None:
        """Nạp audio đang chờ vào luồng và giải mã; chốt đoạn mỗi khi model ngắt lượt."""
        if not self._pending:
            return
        buf = np.concatenate(self._pending) if len(self._pending) > 1 else self._pending[0]
        self._pending = []
        self._pending_samples = 0

        rec, stream = self._recognizer, self._stream
        started = time.time()
        for offset in range(0, buf.size, self.frame_samples):
            stream.accept_waveform(SAMPLE_RATE, buf[offset:offset + self.frame_samples])
            while rec.is_ready(stream):
                rec.decode_stream(stream)
            if rec.is_endpoint(stream):
                self._commit_current(rec, stream, final=False)
        self._last_decode_ms = (time.time() - started) * 1000.0

    def _commit_current(self, rec, stream, final: bool) -> None:
        """Chốt đoạn đang dở thành segment với mốc tuyệt đối, rồi reset luồng."""
        try:
            result = rec.get_result_all(stream)
        except Exception as exc:
            logger.debug("Không lấy được kết quả (bỏ qua): %s", exc)
            return
        text = (getattr(result, "text", "") or "").strip()
        base = float(rec.start_time(stream) or 0.0)
        stamps = [float(t) for t in (getattr(result, "timestamps", None) or [])]

        if text:
            start = base + (min(stamps) if stamps else 0.0)
            end = base + (max(stamps) if stamps else 0.0)
            if end < start:
                start, end = end, start
            seg = NemotronSegment(text=text, start=start, end=end, speaker="")
            self._committed.append(seg)
            self._total_segments += 1
            self._total_words += len(text.split())

        if final:
            self._new_stream()
        else:
            rec.reset(stream)

        if final:
            self._silence_run = 0.0

    # ── vòng xử lý ───────────────────────────────────────────────────────────────
    async def process_iter(self) -> Optional[NemotronResult]:
        self._ensure_recognizer()
        self._feed_pending()

        idle = False
        if self._silence_run >= self.idle_silence_seconds:
            idle = True
            self._silence_run = 0.0

        new_segments = self._committed[self._sent_upto:]
        if not new_segments and not idle:
            return None
        self._sent_upto = len(self._committed)

        latency_ms = getattr(self, "_last_decode_ms", 0.0)
        return NemotronResult(
            segments=new_segments,
            buffer_text="",
            speakers=[],
            latency_ms=latency_ms,
            idle_break=idle,
        )

    # ── chốt phần đang dở ───────────────────────────────────────────────────────
    PAD_SILENCE_SECONDS = 1.2

    def _pad_silence(self) -> None:
        """Đệm khoảng lặng trước khi chốt.

        Model chỉ ngắt lượt khi thấy đủ im lặng; nếu chốt ngay giữa câu thì đoạn cuối bị cụt hoặc mất.
        Phép đo trên tệp tĩnh đã đệm 1s lặng trước khi kết thúc — bản chạy trực tiếp phải làm y vậy,
        nếu không sẽ hụt ~10-13% nội dung ở cuối phiên.
        """
        pad = np.zeros(int(SAMPLE_RATE * self.PAD_SILENCE_SECONDS), dtype=np.float32)
        self._pending.append(pad)
        self._pending_samples += int(pad.size)

    def _finalize_current(self) -> None:
        self._pad_silence()
        self._feed_pending()
        self._commit_current(self._recognizer, self._stream, final=True)

    async def finish(self) -> NemotronResult:
        self._ensure_recognizer()
        self._finalize_current()
        new_segments = self._committed[self._sent_upto:]
        self._sent_upto = len(self._committed)
        return NemotronResult(segments=new_segments, buffer_text="", speakers=[], latency_ms=0.0)

    def flush_pending_audio(self) -> NemotronResult:
        """Chốt ngay phần đang dở (dùng khi client chuyển lượt thủ công)."""
        self._finalize_current()
        new_segments = self._committed[self._sent_upto:]
        self._sent_upto = len(self._committed)
        return NemotronResult(segments=new_segments, buffer_text="", speakers=[])

    def force_commit_turn(self, speaker_name: str) -> NemotronResult:
        return self.flush_pending_audio()

    async def start_refinement_loop(self) -> None:
        return None

    async def stop_refinement_loop(self) -> None:
        return None

    def reset(self) -> None:
        if self._recognizer is not None:
            try:
                self._recognizer.reset(self._stream)
            except Exception:
                pass
        self._pending = []
        self._pending_samples = 0
        self._silence_run = 0.0
        self._committed = []
        self._sent_upto = 0
        self._session_samples = 0
        self._total_segments = 0
        self._total_words = 0

