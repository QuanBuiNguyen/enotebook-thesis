"""
Cohere Transcribe WebSocket Server

Realtime ASR server using CohereLabs/cohere-transcribe-03-2026
With Silero VAD and PyAnnote Diarization
"""

import argparse
import asyncio
import ipaddress
import json
import jwt
import logging
import math
import os
import struct
import sys
import tempfile
import warnings
from contextlib import asynccontextmanager
import datetime
from datetime import datetime, timedelta, timezone
try:
    from datetime import UTC
except ImportError:
    UTC = timezone.utc
from time import time
from typing import Dict, List, Optional, Tuple
from uuid import uuid4

import numpy as np

# Try to import torch - may not be available
try:
    import torch
except ImportError:
    torch = None

from fastapi import FastAPI, File, Form, UploadFile, WebSocket, WebSocketDisconnect
from fastapi.middleware.cors import CORSMiddleware
from fastapi.responses import HTMLResponse, JSONResponse
from fastapi.staticfiles import StaticFiles

# Suppress harmless warnings for cleaner logs
warnings.filterwarnings("ignore", message="torchcodec is not installed correctly")
warnings.filterwarnings("ignore", message="std\\(\\): degrees of freedom is <= 0")

# Add project root to path
_project_root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
if _project_root not in sys.path:
    sys.path.insert(0, _project_root)

from cohere_asr.cohere_backend import backend_factory
# Bản vá 1 (2026-10-04): phân biệt "VAD không thấy tiếng nói" với "VAD không chạy được".
from cohere_asr.vad_utils import VADUnavailableError


def _loi_cau_hinh_realtime(e):
    """Trả khung JSON báo lỗi CẤU HÌNH để gửi cho client, hoặc None nếu không phải lỗi cấu hình.

    Vì sao (đo 2026-10-04): cấu hình realtime sai (ví dụ `min_chunk_size` 3,5 > `max_chunk_size` 3,0) làm
    `RealtimeTranscriber.__init__` ném ValueError; endpoint WS chỉ ghi log rồi đóng socket **không kèm
    close frame** ⇒ giao diện không biết vì sao phiên chết (đo được: phiên sống 0,1s, 0/6 lượt ra biên bản).
    Lỗi cấu hình phải báo RÕ cho người dùng thay vì im lặng.
    """
    msg = str(e)
    if "Invalid RealtimeConfig" in msg or "invalid_config" in msg.lower():
        return {"error": msg, "code": "INVALID_REALTIME_CONFIG", "fatal": True}
    return None


def _ghi_vet_ws(lines, session_id, latency_ms):
    """Bản vá 3: ghi vết đúng các DÒNG ĐÃ GỬI ra WebSocket (tầng cuối trong dịch vụ ASR).

    Cần thiết vì biên bản trong CSDL do phía Go dựng từ chính các dòng này — muốn quy trách nhiệm
    "chữ thêm do đâu" thì phải so được văn bản trước và sau ranh giới dịch vụ.
    Không bao giờ ném lỗi: chẩn đoán không được làm hỏng phiên.
    """
    try:
        from cohere_asr import realtime_trace as _trace
        _trace.ghi(
            "5_gui_websocket", phien=session_id,
            van_ban=" ".join(str(l.get("text", "")) for l in (lines or [])),
            them={"so_dong": len(lines or []), "latency_ms": latency_ms},
        )
    except Exception:
        pass

from cohere_asr.text_postprocess import postprocess_text, PostProcessor, apply_phrase_list
from server.feature_flags import get_feature_flag_manager
from server.realtime_adapter import TranscriptionAdapter, create_adapter
from server.session_manager_v2 import SessionManagerV2, SessionStatus
from server.ws_handler import WSHandler
from utils.logger import log_message, setup_loggers, get_logger
logger = get_logger(__name__)

SAMPLE_RATE = 16000
CHANNELS = 1
BYTES_PER_SAMPLE = 2
BYTES_PER_SEC = SAMPLE_RATE * BYTES_PER_SAMPLE
MAX_BYTES_PER_SEC = 32000 * 10

# Rate limiting
MAX_FILE_SIZE_MB = 100
MAX_FILE_SIZE_BYTES = MAX_FILE_SIZE_MB * 1024 * 1024
_rate_limit_store: dict = {}


##### ARGS #####
parser = argparse.ArgumentParser(description="Cohere Transcribe Server")


def _env_int(name: str) -> Optional[int]:
    """Read an int env var, returning None when unset/invalid."""
    raw = os.getenv(name)
    if raw is None or raw.strip() == "":
        return None
    try:
        return int(raw)
    except ValueError:
        return None

parser.add_argument("--host", type=str, default="localhost")
parser.add_argument("--port", type=int, default=2001)

# Model
parser.add_argument("--model", type=str, default="CohereLabs/cohere-transcribe-03-2026")
parser.add_argument("--language", type=str, default="vi")

# Processing
parser.add_argument("--min-chunk-size", type=float, default=3.5)
parser.add_argument("--buffer_trimming_sec", type=float, default=15.0)
parser.add_argument("--vad-threshold", type=float, default=0.38)

# Device
parser.add_argument("--device", type=str, default=None)

# Diarization
parser.add_argument("--use-diarization", action="store_true", default=True)
parser.add_argument("--diarization-interval", type=float, default=8.0)
parser.add_argument("--diarization-min-audio", type=float, default=5.0)
parser.add_argument("--hf-token", type=str, default=os.getenv("HF_TOKEN"))
parser.add_argument("--diarization-model", type=str, default=None)
parser.add_argument("--min-speakers", type=int, default=_env_int("DIARIZATION_MIN_SPEAKERS"))
parser.add_argument("--max-speakers", type=int, default=_env_int("DIARIZATION_MAX_SPEAKERS"))

# Audio Enhancement (new)
parser.add_argument(
    "--use-enhancement",
    action="store_true",
    default=False,
    help="Enable audio enhancement (spectral gating)",
)

# VAD-based chunking (new)
parser.add_argument(
    "--use-vad-chunking",
    action="store_true",
    default=False,
    help="Use VAD-based chunking instead of automatic",
)
parser.add_argument(
    "--chunk-size",
    type=float,
    default=3.0,
    help="Chunk size in seconds for VAD chunking",
)
parser.add_argument(
    "--chunk-overlap", type=float, default=0.4, help="Overlap between chunks in seconds"
)
parser.add_argument(
    "--silence-threshold",
    type=float,
    default=0.6,
    help="Silence threshold in seconds for chunking",
)

# Deduplication (new)
parser.add_argument(
    "--use-dedup",
    action="store_true",
    default=True,
    help="Deduplicate overlapping chunks",
)
parser.add_argument(
    "--dedup-overlap", type=float, default=0.5, help="Overlap for dedup in seconds"
)

# Dual-model (Cohere + Gipformer)
parser.add_argument(
    "--use-dual-model",
    action="store_true",
    default=False,
    help="Enable Dual-Model Engine (Cohere + Gipformer-65M)",
)
parser.add_argument(
    "--gipformer-model-dir",
    type=str,
    default=None,
    help="Path to Gipformer model directory",
)

# Transcript storage (new)
parser.add_argument(
    "--transcript-storage", type=str, default=None, help="Path to save transcripts"
)

# Logging
parser.add_argument("--log-level", type=str, default="INFO")

# Audio
parser.add_argument("--amplify-factor", type=float, default=0.9)

# SSL/HTTPS
parser.add_argument("--ssl", action="store_true", default=False)
parser.add_argument("--ssl-certfile", type=str, default=None)
parser.add_argument("--ssl-keyfile", type=str, default=None)

args = parser.parse_args()
if isinstance(args.hf_token, str) and args.hf_token.strip() == "":
    args.hf_token = None

# Lazy global post-processor for nom-vn/dragonSwing (only loaded when ENABLE_NOMVN=true)
_postprocessor = None
_postprocessor_model = None


def get_postprocessor(model="tourmii", hf_token=None, device=None) -> PostProcessor:
    global _postprocessor, _postprocessor_model
    if _postprocessor is None or _postprocessor_model != model:
        log_message(f"Initializing postprocessor with model: {model}")
        _postprocessor = PostProcessor(model=model, hf_token=hf_token, device=device)
        _postprocessor_model = model
    return _postprocessor


def format_time(seconds):
    return str(timedelta(seconds=int(seconds)))


async def load_and_normalize_audio(
    file: UploadFile, amplify_factor: float = 0.9
) -> Tuple[np.ndarray, str]:
    """Load uploaded file and normalize audio

    Returns:
        (audio_array, temp_file_path)
    """
    temp_dir = tempfile.mkdtemp()
    ext = os.path.splitext(file.filename)[1].lower()
    temp_path = os.path.join(temp_dir, f"upload{ext}")

    content = await file.read()
    with open(temp_path, "wb") as f:
        f.write(content)

    import librosa

    audio, sr = librosa.load(temp_path, sr=16000, mono=True)
    peak = np.max(np.abs(audio))
    if peak > 0:
        audio = (audio / peak) * amplify_factor

    return audio, temp_path


def load_audio_from_path(file_path: str, amplify_factor: float = 0.9) -> np.ndarray:
    """Load audio from local file path and normalize

    Returns:
        audio_array
    """
    import librosa

    audio, sr = librosa.load(file_path, sr=16000, mono=True)
    peak = np.max(np.abs(audio))
    if peak > 0:
        audio = (audio / peak) * amplify_factor
    return audio


##### ASYNC FILE TRANSCRIPTION #####
class TranscriptionTask:
    """Represents a transcription task"""

    def __init__(self, task_id: str, file_name: str, status: str = "pending"):
        self.task_id = task_id
        self.file_name = file_name
        self.status = status  # pending, processing, completed, failed
        self.progress = 0.0  # 0-100
        self.result = None
        self.error = None
        self.created_at = time()
        self.completed_at = None

    def to_dict(self):
        return {
            "task_id": self.task_id,
            "file_name": self.file_name,
            "status": self.status,
            "progress": self.progress,
            "result": self.result,
            "error": self.error,
            "created_at": self.created_at,
            "completed_at": self.completed_at,
        }


def _json_safe(obj):
    """Recursively replace NaN/Inf floats với None — json.dumps mặc định
    raise ValueError('Out of range float values') khiến /transcription_tasks
    trả 500 khi VAD không tìm thấy speech (mean của slice rỗng = NaN)."""
    if isinstance(obj, float):
        return obj if math.isfinite(obj) else None
    if isinstance(obj, dict):
        return {k: _json_safe(v) for k, v in obj.items()}
    if isinstance(obj, (list, tuple)):
        return [_json_safe(v) for v in obj]
    return obj


# Global transcription tasks
transcription_tasks: Dict[str, TranscriptionTask] = {}
task_store = None
task_queue = asyncio.Queue()


def _normalize_language(lang: Optional[str]) -> str:
    """Resolve frontend 'auto' to the server-configured default language."""
    if not lang or lang.strip().lower() == "auto":
        return args.language
    return lang


def _parse_phrase_list(raw) -> List[str]:
    """Chuỗi "A, B, C" -> ["A", "B", "C"] cho cụm từ ưu tiên của đơn vị."""
    if raw is None:
        return []
    return [p.strip() for p in str(raw).split(",") if p.strip()]


def _apply_phrase_list_all(texts, phrases):
    """Áp cụm từ ưu tiên cho từng đoạn (đường tải tệp lên)."""
    return [apply_phrase_list(t, phrases) for t in texts]


async def process_transcription_task(
    task: TranscriptionTask,
    audio_path: str,
    lang: str,
    use_diarization: bool,
    punctuation: bool = True,
    use_vad: bool = True,
    use_dedup: bool = True,
    use_enhancement: bool = False,
    use_postprocess: bool = False,
    postprocess_model: str = "tourmii",
    chunk_size: float = 3.0,
    min_chunk_size: float = None,
    chunk_overlap: float = 0.4,
    silence_threshold: float = 0.8,
    dedup_overlap: float = 0.5,
    vad_threshold: float = 0.30,
    use_dual_model: bool = False,
    dual_model_strategy: str = "dual_cohere",
    phrase_list: List[str] = None,
):
    """
    Background worker to process transcription tasks.
    CPU/GPU-bound work is offloaded to a thread pool via
    ``asyncio.to_thread`` so the event loop stays free for
    health checks and task-status polling.
    """
    import librosa
    import functools

    task.status = "processing"
    task.progress = 10.0

    try:
        # ---------- load audio (CPU-bound I/O) ----------
        audio, sr = await asyncio.to_thread(
            librosa.load, audio_path, sr=16000, mono=True,
        )
        duration = len(audio) / 16000.0
        task.progress = 30.0

        # ---------- normalise (fast) ----------
        peak = np.max(np.abs(audio))
        if peak > 0:
            audio = (audio / peak) * args.amplify_factor

        # Bản audio TRƯỚC khi lọc phổ, dành riêng cho tách giọng: lọc phổ giúp phiên âm
        # nhưng làm hỏng vân giọng — đo 20 clip VoxConverse 2026-10-03: lượt nói
        # 7,6% → 9,6% DER, lẫn người 2,5% → 4,4%.
        # Xem docs/der-voxconverse-2026-10-03.md
        audio_pre_enhance = audio.copy()

        # ---------- optional enhancement (CPU-bound) ----------
        if use_enhancement:
            from cohere_asr.cohere_backend import enhance_audio_spectral_gating
            log_message(f"Task {task.task_id}: Applying audio enhancement...")
            audio = await asyncio.to_thread(enhance_audio_spectral_gating, audio)
        # Tiến trình đồng hồ cát sau enhancement
        task.progress = 50.0

        # ---------- transcribe (GPU-bound — offload to thread) ----------
        async with session_manager.gpu_semaphore:
            khong_loi = False
            # Cổng bảo vệ "không có tiếng nói" cho nhánh KHÔNG dùng VAD-chunking — cùng quyết định
            # như tuyến đồng bộ. Người dùng đã chủ động tắt VAD ⇒ VAD hỏng ở đây chỉ ghi cảnh báo
            # rồi chạy đường cũ, không làm hỏng yêu cầu của họ.
            chan_nhanh_thuong = False
            if not use_vad and os.environ.get("ENOTEBOOK_NO_SPEECH_GATE", "1") != "0":
                try:
                    chan_nhanh_thuong = not await asyncio.to_thread(
                        asr.co_phat_hien_tieng_noi, audio, vad_threshold
                    )
                except VADUnavailableError as e:
                    log_message(
                        f"Task {task.task_id}: cổng không lời bỏ qua "
                        f"(VAD không khả dụng, use_vad=false): {e}"
                    )
            if use_vad:
                log_message(f"Task {task.task_id}: Using VAD chunking")
                segments = await asyncio.to_thread(
                    asr.transcribe_vad_chunked, audio,
                    language=lang, punctuation=punctuation,
                    use_dedup=use_dedup,
                    chunk_size_s=chunk_size,
                    vad_threshold=vad_threshold,
                    dedup_overlap_s=dedup_overlap,
                    silence_threshold_s=silence_threshold,
                    overlap_s=chunk_overlap,
                    # Ứng dụng đã gửi `min_chunk_size` từ lâu nhưng trước đây không được
                    # truyền xuống ⇒ tham số chết, khung ngắn cứ thế đưa cho mô hình.
                    min_chunk_s=(
                        min_chunk_size if min_chunk_size is not None else args.min_chunk_size
                    ),
                    trace_phien=os.path.basename(audio_path),
                )
                # Bản vá 1: VAD chạy được mà không thấy tiếng nói ⇒ không giải mã (mã cũ tự tạo một
                # lượt nói phủ cả tệp ⇒ sinh chữ bịa; đo 2026-10-03: im lặng 116 từ/phút).
                khong_loi = not segments
            elif chan_nhanh_thuong:
                log_message(
                    f"Task {task.task_id}: VAD không thấy tiếng nói ⇒ trả rỗng, KHÔNG giải mã"
                )
                segments, khong_loi = [], True
            else:
                log_message(f"Task {task.task_id}: Using standard transcription")
                segments = await asyncio.to_thread(
                    asr.transcribe, audio,
                    language=lang, return_timestamps=True, punctuation=punctuation,
                )
        task.progress = 80.0
        full_transcript = ""

        # ---------- optional dual-model comparison ----------
        # Bản vá 1: tệp không có tiếng nói (segments rỗng) KHÔNG được chạy dual-model — nó giải mã
        # cả tệp một lượt và có thể tự sinh chữ.
        if use_dual_model and _gipformer_backend is not None and segments and not khong_loi:
            from cohere_asr.dual_model_engine import DualModelEngine
            engine = DualModelEngine(cohere_backend=asr, gipformer_backend=_gipformer_backend)
            dual_result = await asyncio.to_thread(
                engine.transcribe_dual, audio, 16000, dual_model_strategy,
            )
            if dual_result.final_text:
                log_message(
                    f"Task {task.task_id}: Dual model agreement={dual_result.agreement_score:.3f} "
                    f"confidence={dual_result.confidence} strategy={dual_result.strategy}"
                )
                full_transcript = dual_result.final_text
            else:
                log_message(f"Task {task.task_id}: Dual model returned empty, using Cohere text")

        if not full_transcript and segments:
            full_transcript = " ".join(s.text for s in segments)

        # ---------- build result (CPU-bound text processing) ----------
        full_transcript = await asyncio.to_thread(
            postprocess_text, full_transcript,
            apply_standardization=True, apply_hotfix=True, apply_numbers=True,
        )
        if use_postprocess and full_transcript:
            full_transcript = await asyncio.to_thread(
                get_postprocessor(model=postprocess_model, hf_token=args.hf_token).process, full_transcript,
            )

        result = {
            "status": "succeeded",
            "duration_sec": round(duration, 2),
            "language": lang,
            "punctuation": punctuation,
            "transcript": full_transcript,
            "segments": [],
        }
        if khong_loi:
            # Giao diện diễn đạt "Chưa phát hiện tiếng nói" từ cờ này — KHÔNG lưu câu thông báo
            # thành nội dung phiên âm.
            result["no_speech"] = True

        seg_texts = []
        for s in segments:
            seg_text = await asyncio.to_thread(
                postprocess_text, s.text,
                apply_standardization=True, apply_hotfix=True, apply_numbers=True,
            )
            seg_texts.append(seg_text)
        if use_postprocess:
            seg_texts = await asyncio.to_thread(
                get_postprocessor(
                    model=postprocess_model, hf_token=args.hf_token, device=args.device
                ).process_batch,
                seg_texts,
            )

        # Cụm từ ưu tiên (Phrase list): trước đây CHỈ luồng realtime áp dụng, nên bản tải
        # tệp lên (đa số cuộc họp) không được sửa tên riêng/thuật ngữ. Áp cho cả biên bản
        # lẫn từng đoạn để bản hiển thị và bản tìm kiếm khớp nhau.
        if phrase_list:
            seg_texts = await asyncio.to_thread(_apply_phrase_list_all, seg_texts, phrase_list)
            full_transcript = await asyncio.to_thread(apply_phrase_list, full_transcript, phrase_list)
            # `result` đã dựng ở trên với bản CHƯA sửa cụm từ ⇒ ghi lại bản đã sửa,
            # nếu không giao diện vẫn hiện tên sai dù đoạn đã đúng.
            result["transcript"] = full_transcript

        for s, seg_text in zip(segments, seg_texts):
            result["segments"].append({
                "text": seg_text,
                "start": round(s.start, 2),
                "end": round(s.end, 2),
            })

        # ---------- word-level timestamps ----------
        try:
            words = await asyncio.to_thread(asr.ts_words, segments)
            result["words"] = [
                {
                    "text": w.text,
                    "start": round(w.start, 2),
                    "end": round(w.end, 2),
                    "confidence": round(w.confidence, 2),
                }
                for w in words
            ]
        except Exception as e:
            log_message(f"Word-level timestamps unavailable: {e}")

        # ---------- diarization (GPU-bound, shared singleton) ----------
        if use_diarization and args.use_diarization:
            diar_proc = get_diarization_processor()
            if diar_proc:
                try:
                    result["speakers"] = await asyncio.to_thread(
                        functools.partial(
                            _run_diarization, diar_proc, audio_pre_enhance,
                        )
                    )
                except Exception as e:
                    log_message(f"Diarization error: {e}")
                    result["diarization_error"] = str(e)
            else:
                log_message("Diarization skipped: processor unavailable")

        task.progress = 100.0
        task.status = "completed"
        task.result = result
        task.completed_at = time()

    except Exception as e:
        log_message(f"Task {task.task_id} error: {e}")
        task.status = "failed"
        task.error = str(e)
        task.completed_at = time()
    finally:
        # Commit output before deleting the source. A storage failure must not
        # advertise durable completion, and must keep the input for diagnosis.
        persisted = True
        try:
            if task_store is not None:
                task_store.save(_json_safe(task.to_dict()))
        except Exception as exc:
            log_message(f"Task {task.task_id}: cannot persist result: {exc}")
            persisted = False
            task.status = "failed"
            task.error = "Không lưu được kết quả ASR. Kiểm tra dung lượng lưu trữ rồi thử lại."
        cleanup_path = audio_path if persisted else ""
        if os.path.exists(cleanup_path):
            try:
                os.remove(cleanup_path)
            except Exception as e:
                log_message(f"Failed to remove temp file {audio_path}: {e}")
        temp_dir = os.path.dirname(cleanup_path)
        if temp_dir and temp_dir != os.path.dirname(os.path.abspath(__file__)):
            try:
                os.rmdir(temp_dir)
            except OSError:
                pass


def _run_diarization(diar_processor, audio):
    """Synchronous helper so diarization can be offloaded to a thread."""
    speakers, embeddings = diar_processor(audio, return_embeddings=True)
    return _speaker_entries_with_embeddings(speakers, embeddings)


async def transcription_worker():
    """Worker that processes transcription tasks"""
    while True:
        try:
            (
                task,
                audio_path,
                lang,
                use_diarization,
                punctuation,
                use_vad,
                use_dedup,
                use_enhancement,
                use_postprocess,
                postprocess_model,
                chunk_size,
                min_chunk_size,
                chunk_overlap,
                silence_threshold,
                dedup_overlap,
                vad_threshold,
                use_dual_model,
                dual_model_strategy,
                phrase_list,
            ) = await task_queue.get()
            await process_transcription_task(
                task,
                audio_path,
                lang,
                use_diarization,
                punctuation,
                use_vad,
                use_dedup,
                use_enhancement,
                use_postprocess,
                postprocess_model,
                chunk_size,
                min_chunk_size,
                chunk_overlap,
                silence_threshold,
                dedup_overlap,
                vad_threshold,
                use_dual_model,
                dual_model_strategy,
                phrase_list,
            )
            task_queue.task_done()
        except asyncio.CancelledError:
            break
        except Exception as e:
            log_message(f"Worker error: {e}")


def load_session_manager():
    from .session_manager import get_session_manager

    return get_session_manager()


# Lazy global references
_gipformer_backend = None
_dual_model_engine = None
_diarization_processor = None


def get_gipformer_backend():
    global _gipformer_backend
    if _gipformer_backend is None:
        from cohere_asr.gipformer_backend import GipformerBackend
        model_dir = os.environ.get(
            "GIPFORMER_MODEL_DIR",
            os.path.join(os.path.dirname(_project_root) if _project_root else ".", "models", "gipformer-65m"),
        )
        if not os.path.isdir(model_dir):
            log_message(f"Gipformer model directory not found: {model_dir}, dual-model unavailable")
            return None
        log_message(f"Loading Gipformer model from {model_dir}")
        try:
            _gipformer_backend = GipformerBackend(model_dir=model_dir, num_threads=4)
            _gipformer_backend.load_model()
            log_message("Gipformer model loaded")
        except Exception as e:
            log_message(f"Gipformer model load failed: {e}, dual-model unavailable")
            _gipformer_backend = None
    return _gipformer_backend


def get_diarization_processor():
    global _diarization_processor
    if _diarization_processor is None:
        if not args.hf_token:
            log_message("Diarization: no HF_TOKEN, skipping")
            return None
        from cohere_asr.diarization import DiarizationProcessor
        log_message("Loading global DiarizationProcessor...")
        try:
            _diarization_processor = DiarizationProcessor(
                hf_token=args.hf_token,
                device=args.device,
                model_name=args.diarization_model,
                min_speakers=args.min_speakers,
                max_speakers=args.max_speakers,
            )
            _diarization_processor.load_model()
            log_message("Global DiarizationProcessor loaded")
        except Exception as e:
            log_message(f"Global DiarizationProcessor load failed: {e}")
            _diarization_processor = None
    return _diarization_processor


##### FASTAPI #####
@asynccontextmanager
async def lifespan(app: FastAPI):
    global asr, session_manager, feature_manager, _gipformer_backend
    global task_store
    from server.task_store import TaskStore
    task_store = TaskStore(os.environ.get("ASR_TASK_DB", "transcripts/tasks.sqlite"))
    task_store.recover_interrupted()

    log_message("Starting Cohere Transcribe Server...")

    session_manager = SessionManagerV2()
    feature_manager = get_feature_flag_manager()

    # Load ASR model
    log_message(f"Loading: {args.model}")
    asr = backend_factory(args)
    log_message("ASR model loaded")

    # Always try loading Gipformer (graceful fallback if files missing)
    _gipformer_backend = get_gipformer_backend()

    # Warmup: transcribe a short silent chunk to initialize GPU kernels
    log_message("Warming up model...")
    try:
        import numpy as np
        import torch

        warmup_audio = np.zeros(16000, dtype=np.float32)  # 1 second silent
        _ = asr.transcribe(warmup_audio, language=args.language, return_timestamps=True)
        log_message("Model warmup complete")
    except Exception as e:
        log_message(f"Warmup warning: {e}")

    # Start transcription workers
    NUM_WORKERS = 2
    worker_tasks = [
        asyncio.create_task(transcription_worker())
        for _ in range(NUM_WORKERS)
    ]
    log_message(f"{NUM_WORKERS} transcription workers started")

    yield

    # Cleanup
    for wt in worker_tasks:
        wt.cancel()
    transcription_tasks.clear()
    log_message("Shutting down...")


app = FastAPI(lifespan=lifespan)
app.add_middleware(
    CORSMiddleware,
    allow_origins=["*"],
    allow_credentials=True,
    allow_methods=["*"],
    allow_headers=["*"],
)

# Serve static files (web/ folder)
app.mount("/static", StaticFiles(directory="web"), name="static")


# HTML
try:
    with open("web/live_transcription.html", "r", encoding="utf-8") as f:
        html = f.read()
except Exception as e:
    log_message(f"Could not load web/live_transcription.html: {e}")
    html = "<html><body><h1>Cohere Transcribe Server</h1></body></html>"


##### WEBSOCKET #####
##### SPEAKER SAMPLE ENROLLMENT #####
# Đăng ký "giọng mẫu" từ một tệp ghi âm ngắn (ghi âm trực tiếp hoặc tải lên).
#
# Vì sao trả về HAI đặc trưng: đường tải tệp so khớp bằng không gian pyannote
# (transcript.Speakers), còn đường realtime so khớp bằng ECAPA
# (StreamingDiarization) — lưu cả hai thì hồ sơ dùng được ở cả hai đường.
MIN_SPEAKER_SAMPLE_SECONDS = 2.0

_speaker_encoder_memory = None


def get_speaker_encoder_memory():
    """Bộ trích đặc trưng giọng ECAPA dùng chung (nạp lười, dùng lại cho mọi yêu cầu)."""
    global _speaker_encoder_memory
    if _speaker_encoder_memory is None:
        from cohere_asr.speaker_memory import SpeakerMemory

        _speaker_encoder_memory = SpeakerMemory()
    return _speaker_encoder_memory


def _dominant_pyannote_embedding(audio):
    """Chạy tách người nói trên mẫu ngắn, trả đặc trưng của người nói chiếm nhiều thời gian nhất."""
    processor = get_diarization_processor()
    if processor is None:
        return None
    segments, embeddings = processor(audio, 16000, return_embeddings=True)
    if not segments or not embeddings:
        return None
    total = {}
    for seg in segments:
        total[seg.speaker] = total.get(seg.speaker, 0.0) + max(0.0, float(seg.end) - float(seg.start))
    if not total:
        return None
    dominant = max(total, key=total.get)
    vector = embeddings.get(dominant) if isinstance(embeddings, dict) else None
    if vector is None:
        return None
    return [float(x) for x in np.asarray(vector).reshape(-1)]


@app.post("/speaker_embedding")
async def speaker_embedding(
    file: UploadFile = File(...),
    start_s: float = Form(0.0),
    end_s: float = Form(0.0),
):
    """Trích đặc trưng giọng từ một tệp ghi âm ngắn để đăng ký giọng mẫu.

    start_s/end_s (tuỳ chọn): chỉ lấy một khoảng của tệp — dùng khi BỔ SUNG không gian
    đặc trưng còn thiếu cho hồ sơ cũ (lấy đúng đoạn người đó nói theo biên bản cuộc họp).
    """
    try:
        audio, _temp_path = await load_and_normalize_audio(file)
    except Exception as exc:
        return JSONResponse(status_code=400, content={"error": f"Không đọc được tệp âm thanh: {exc}"})

    if end_s > start_s > 0:
        audio = audio[int(start_s * 16000):int(end_s * 16000)]

    duration = float(len(audio)) / 16000.0
    if duration < MIN_SPEAKER_SAMPLE_SECONDS:
        return JSONResponse(
            status_code=400,
            content={
                "error": f"Mẫu quá ngắn ({duration:.1f} giây) — cần ít nhất {MIN_SPEAKER_SAMPLE_SECONDS:.0f} giây tiếng nói."
            },
        )
    rms = float(np.sqrt(np.mean(np.square(audio)))) if audio.size else 0.0
    if rms < 1e-4:
        return JSONResponse(
            status_code=400,
            content={"error": "Mẫu gần như im lặng — hãy ghi ở nơi yên tĩnh, cách mic 20-30 cm."},
        )

    ecapa = None
    try:
        vector = get_speaker_encoder_memory().get_embedding(audio, 16000)
        if vector is not None:
            ecapa = [float(x) for x in np.asarray(vector).reshape(-1)]
    except Exception as exc:
        log_message(f"speaker_embedding: lỗi ECAPA: {exc}")

    pyannote = None
    try:
        pyannote = _dominant_pyannote_embedding(audio)
    except Exception as exc:
        log_message(f"speaker_embedding: lỗi pyannote: {exc}")

    if not ecapa and not pyannote:
        return JSONResponse(
            status_code=500,
            content={"error": "Không trích được đặc trưng giọng (mô hình chưa sẵn sàng trên máy chủ)."},
        )

    return {
        "duration_s": round(duration, 2),
        "rms": round(rms, 5),
        "ecapa": ecapa,
        "pyannote": pyannote,
    }


@app.websocket("/asr")
async def websocket_endpoint(websocket: WebSocket):
    """
    Enhanced WebSocket endpoint with dual-path support via Feature Flags.
    
    Authentication:
    - JWT token via query param: ws://host/asr?token=xxx
    - JWT token via metadata in first message: {"token": "xxx", ...}
    - Validates against JWT_SECRET (same as Go backend)
    """
    ws_handler = WSHandler(websocket)

    # JWT config
    token_from_query = websocket.query_params.get("token")
    jwt_secret = os.getenv("JWT_SECRET", "")
    jwt_secret_bytes = jwt_secret.encode("utf-8") if jwt_secret else b""

    # Accept connection first (we'll validate token from metadata if not in query)
    await websocket.accept()

    authenticated = False
    auth_username = "anonymous"
    if token_from_query:
        if jwt_secret_bytes:
            try:
                payload = jwt.decode(token_from_query, jwt_secret_bytes, algorithms=["HS256"])
                authenticated = True
                auth_username = payload.get("username", "anonymous")
                log_message(f"WebSocket authenticated via JWT (query): {auth_username}")
            except jwt.ExpiredSignatureError:
                log_message("WebSocket auth failed: token expired (query)")
                await websocket.send_json({"error": "Token expired", "code": "AUTH_FAILED"})
                await websocket.close()
                return
            except jwt.InvalidTokenError as e:
                log_message(f"WebSocket auth failed: invalid JWT in query: {e}")
                await websocket.send_json({"error": "Invalid token", "code": "AUTH_FAILED"})
                await websocket.close()
                return
        else:
            log_message("WebSocket auth failed: JWT_SECRET not configured")
            await websocket.send_json({"error": "Server misconfigured", "code": "AUTH_FAILED"})
            await websocket.close()
            return
    else:
        log_message("WebSocket connected (no token in query, will check metadata)")

    session_id = str(uuid4())
    user_id = auth_username
    record_id = "unassigned"
    
    # Create session with session manager
    try:
        session = await session_manager.create_session(
            session_id=session_id,
            transcriber=None,  # Will be set after adapter initialization
            ws_handler=ws_handler,
            user_id=user_id,
            record_id=record_id
        )
        await session_manager.update_session_status(session_id, SessionStatus.ACTIVE)
    except RuntimeError as e:
        log_message(f"Session creation failed: {e} (max sessions reached?)")
        await websocket.send_json({"error": str(e), "code": "SESSION_LIMIT"})
        await websocket.close()
        return

    log_message(f"WebSocket session started: {session_id} (RealtimeTranscriber v2)")

    adapter: Optional[TranscriptionAdapter] = None
    is_initialized = False
    tasks = []

    try:
        while True:
            # Receive message via WSHandler
            raw_bytes = await websocket.receive_bytes()
            if not raw_bytes or len(raw_bytes) < 4:
                continue

            # Frame hợp lệ = session đang sống. Update activity NGAY để
            # cleanup loop không nhầm session đang ghi âm là stale (bug cũ:
            # last_activity chỉ set lúc create → mọi session bị kill sau
            # đúng 300s dù đang nói).
            try:
                async with session_manager.lock:
                    _sess = session_manager.sessions.get(session_id)
                    if _sess is not None:
                        _sess.metrics.update_activity()
            except Exception:
                pass

            # Parse metadata
            metadata_length = struct.unpack("<I", raw_bytes[:4])[0]
            metadata_bytes = raw_bytes[4 : 4 + metadata_length]
            metadata = json.loads(metadata_bytes.decode("utf-8"))

            if not is_initialized:
                log_message(
                    f"Session metadata: chunk_size={metadata.get('chunk_size')}, "
                    f"min_chunk={metadata.get('min_chunk_size')}, "
                    f"overlap={metadata.get('chunk_overlap')}, "
                    f"buffer_max={metadata.get('buffer_max_duration')}, "
                    f"silence={metadata.get('silence_threshold')}, "
                    f"vad_threshold={metadata.get('vad_threshold')}, "
                    f"use_vad={metadata.get('use_vad')}, "
                    f"use_diarization={metadata.get('use_diarization')}, "
                    f"use_postprocess={metadata.get('use_postprocess')}, "
                    f"postprocess_model={metadata.get('postprocess_model')}, "
                    f"use_dedup={metadata.get('use_dedup')}, "
                    f"language={metadata.get('language')}"
                )

            sample_rate = metadata.get("sampleRate", 16000)
            user_id = metadata.get("user_id", user_id)
            record_id = metadata.get("record_id", record_id)
            org_id = int(metadata.get("org_id", 0) or 0)
            finalized = metadata.get("finalized", False)
            audio_data = raw_bytes[4 + metadata_length :]

            # Check token from metadata if not already authenticated
            if not authenticated:
                token_from_meta = metadata.get("token", "")
                if jwt_secret_bytes and token_from_meta:
                    try:
                        payload = jwt.decode(token_from_meta, jwt_secret_bytes, algorithms=["HS256"])
                        authenticated = True
                        auth_username = payload.get("username", "anonymous")
                        log_message(f"WebSocket authenticated via JWT (metadata): {auth_username}")
                    except jwt.ExpiredSignatureError:
                        log_message("WebSocket auth failed: token expired (metadata)")
                        await websocket.send_json({"error": "Token expired", "code": "AUTH_FAILED"})
                        break
                    except jwt.InvalidTokenError as e:
                        log_message(f"WebSocket auth failed: invalid JWT in metadata: {e}")
                        await websocket.send_json({"error": "Invalid token", "code": "AUTH_FAILED"})
                        break
                else:
                    log_message("WebSocket auth failed: no token in metadata")
                    await websocket.send_json({"error": "Invalid token", "code": "AUTH_FAILED"})
                    break

            # Initialize engine adapter (always use new RealtimeTranscriber engine)
            if not is_initialized:
                diarization_processor = get_diarization_processor()
                if metadata.get("use_diarization", False) and args.use_diarization:
                    if diarization_processor is None:
                        log_message(
                            "WARNING: diarization requested but HF_TOKEN not set - "
                            "falling back to energy-heuristic speaker detection "
                            "(cannot separate overlapping speakers; set HF_TOKEN for real pyannote diarization)"
                        )

                # Check feature flag — if disabled, force dedup off
                use_dedup = metadata.get("use_dedup", args.use_dedup)
                if not feature_manager.is_enabled("enable_streaming_dedup"):
                    use_dedup = False

                # Engine của phiên (quyết định cách xử lý mức âm lượng bên dưới).
                _engine_name = (
                    metadata.get("asr_engine") or os.environ.get("ENOTEBOOK_ASR_ENGINE", "cohere") or "cohere"
                ).strip().lower()
                _nemotron_engine = _engine_name in ("nemotron", "nemotron-streaming", "sherpa")
                # Cách xử lý mức âm lượng: MẶC ĐỊNH dùng đỉnh trượt cho mọi engine (đo được: bớt 3,6 điểm WER
                # trên đường Cohere và 5,2 điểm trên đường Nemotron so với chuẩn hoá từng khung).
                # Vẫn tắt được theo từng phiên bằng rolling_level=0 để chạy đối chứng.
                _flag_on = lambda v: str(v or "").strip().lower() in ("1", "true", "yes", "on")
                _rolling_level = _flag_on(
                    metadata.get("rolling_level", os.environ.get("ENOTEBOOK_ROLLING_LEVEL", "1"))
                )
                _rolling_peak = 0.0  # đỉnh trượt theo thời gian, xem chỗ chuẩn hoá bên dưới

                adapter = create_adapter(
                    asr_backend=asr,
                    session_id=session_id,
                    user_id=user_id,
                    record_id=record_id,
                    org_id=org_id,
                    language=_normalize_language(metadata.get("language", args.language)),
                    engine=metadata.get("asr_engine"),
                    enable_diarization=metadata.get("use_diarization", args.use_diarization),
                    use_vad=metadata.get("use_vad", args.use_vad_chunking),
                    use_dedup=use_dedup,
                    use_enhancement=metadata.get("use_enhancement", args.use_enhancement),
                    use_postprocess=metadata.get("use_postprocess", False),
                    postprocess_model=metadata.get("postprocess_model", "tourmii"),
                    vad_threshold=metadata.get("vad_threshold", args.vad_threshold),
                    chunk_size=metadata.get("chunk_size", args.chunk_size),
                    chunk_floor=float(metadata.get("chunk_floor", 3.0) or 3.0),
                    min_chunk_size=metadata.get("min_chunk_size", args.min_chunk_size),
                    buffer_max_duration=metadata.get("buffer_max_duration", 6.0),
                    chunk_overlap=metadata.get("chunk_overlap", args.chunk_overlap),
                    silence_threshold=metadata.get("silence_threshold", args.silence_threshold),
                    force_commit_timeout=metadata.get("force_commit_timeout", 2.5),
                    diarization_interval=metadata.get("diarization_interval", args.diarization_interval),
                    diarization_min_audio=metadata.get("diarization_min_audio", args.diarization_min_audio),
                    diarization_overlap=metadata.get("diarization_overlap", 6.0),
                    min_speakers=metadata.get("min_speakers", 0),
                    max_speakers=metadata.get("max_speakers", 0),
                    dedup_min_ngram=metadata.get("dedup_min_ngram", 2),
                    dedup_max_ngram=metadata.get("dedup_max_ngram", 15),
                    dedup_overlap=metadata.get("dedup_overlap", 0.5),
                    use_dual_model=metadata.get("use_dual_model", args.use_dual_model),
                    dual_model_strategy=metadata.get("dual_model_strategy", "cohere"),
                    gipformer_backend=_gipformer_backend,
                    diarization_processor=diarization_processor,
                    phrase_list=metadata.get("phrase_list", None),
                )

                if adapter is None:
                    log_message(
                        f"Failed to initialize adapter for session {session_id}"
                    )
                    break

                # Update session with adapter transcriber
                await session_manager.update_session_status(session_id, SessionStatus.ACTIVE)
                if session:
                    session.transcriber = adapter

                # Start single process-and-results task
                tasks = [
                    asyncio.create_task(adapter_process_loop(adapter, websocket)),
                ]
                is_initialized = True

                # WS reconnect: Go forward tail text của phiên cũ trong frame đầu
                # của phiên mới -> seed vào committed tokens để n-gram dedup
                # khử phần lặp khi ASR phát lại đoạn đang nói dở.
                resume_text = str(metadata.get("resume_text", "")).strip()
                if resume_text and hasattr(adapter, "transcriber") and adapter.transcriber:
                    tail_words = resume_text.split()[-50:]
                    adapter.transcriber.token_committer.seed_context(" ".join(tail_words))
                    log_message(
                        f"Seeded dedup context ({len(tail_words)} words) for session {session_id}"
                    )

            # Only process audio if adapter is initialized
            if adapter is None:
                continue

            # Manual speaker turn: force-commit pending text + gắn speaker override.
            # Frame đặc biệt này KHÔNG có audio (Go gửi metadata trống audio).
            if metadata.get("turn_boundary"):
                speaker_name = str(metadata.get("speaker_name", "")).strip()
                if speaker_name and hasattr(adapter, "transcriber") and adapter.transcriber:
                    # Flush audio buffer dở TRƯỚC khi đổi override — text người
                    # cũ ra ngay với nhãn đúng, không treo chờ chunk kế tiếp.
                    flushed = adapter.transcriber.flush_pending_audio()
                    if flushed and (flushed.segments or flushed.buffer_text):
                        log_message(
                            f"Turn boundary flush -> "
                            f"{len(flushed.segments)} segment(s) before switch"
                        )
                    turn_result = adapter.transcriber.force_commit_turn(speaker_name)
                    log_message(
                        f"Turn boundary -> {speaker_name!r} "
                        f"(committed {len(turn_result.committed_text.split())} words)"
                    )
                    # Đẩy kết quả flush tới client ngay (nhãn speaker cũ)
                    if flushed and flushed.segments:
                        flush_lines = []
                        for seg in flushed.segments:
                            processed = postprocess_text(seg.text, apply_numbers=True)
                            flush_lines.append({
                                "speaker": seg.speaker if hasattr(seg, "speaker") else "",
                                "text": processed,
                                "beg": format_time(getattr(seg, "start", 0)),
                                "end": format_time(getattr(seg, "end", 0)),
                            })
                        if flush_lines:
                            _ghi_vet_ws(flush_lines, session_id, flushed.latency_ms)
                            await websocket.send_json({
                                "lines": flush_lines,
                                "buffer_transcription": "",
                                "latency_ms": flushed.latency_ms,
                                "speakers": [],
                                "idle_break": False,
                            })
                elif speaker_name:
                    # Adapter không expose transcriber: chỉ log, phiên tiếp tục
                    log_message(f"Turn boundary (no transcriber access) -> {speaker_name!r}")
                continue

            # Process audio
            if audio_data and len(audio_data) % 2 == 0:
                pcm_array = decode_and_resample(audio_data, sample_rate)

                # Normalization
                peak = np.max(np.abs(pcm_array))
                logger.debug(
                    f"[AUDIO-DIAG] raw_bytes={len(audio_data)} samples={len(pcm_array)} "
                    f"peak={peak:.5f} rms={float(np.sqrt(np.mean(np.square(pcm_array)))):.5f} "
                    f"first16={np.round(pcm_array[:16], 4).tolist()}"
                )
                if peak > 0:
                    if _rolling_level:
                        # Đo được: chuẩn hoá theo TỪNG khung 0,1s làm RMS tăng ~3 lần (0,0817 → 0,2488), dạng
                        # sóng méo (tương quan 0,77 với bản gốc) ⇒ WER xem trực tiếp 21,77% thay vì 16,20%.
                        # Đúng cách: ĐỈNH TRƯỢT theo thời gian (hằng số thời gian ~20s) — vẫn giữ mức ổn định
                        # mà không kéo từng khung im lặng lên hết thang. Sau bản vá: tương quan 0,945, WER 16,53%.
                        _rolling_peak = max(_rolling_peak * 0.995, peak)
                        if _rolling_peak > 1e-6:
                            pcm_array = pcm_array * (args.amplify_factor / _rolling_peak)
                    else:
                        pcm_array = (pcm_array / peak) * args.amplify_factor

                dump_pcm(pcm_array)  # chẩn đoán: rỗng nếu không đặt ENOTEBOOK_DUMP_PCM

                await adapter.insert_audio(pcm_array)

            if finalized:
                final_output = await adapter.finish()
                # Send final committed tokens (from finish()) to the client.
                final_lines = []
                speakers_list = final_output.speakers or []
                logger.debug(
                    f"[SPK-DIAG][final] speakers={len(speakers_list)} : "
                    + "; ".join(
                        f"{s.get('speaker')}:{s.get('start', '?')}-{s.get('end', '?')}"
                        for s in speakers_list
                    )
                )
                for token in final_output.committed_tokens or []:
                    t_start = token.start if hasattr(token, "start") else token.get("start", 0)
                    t_end = token.end if hasattr(token, "end") else token.get("end", 0)
                    segments = split_segment_by_speaker_boundaries(token, speakers_list)
                    logger.debug(
                        f"[SPK-DIAG][final] token {t_start:.2f}-{t_end:.2f} "
                        f"split into {len(segments)} segment(s)"
                    )
                    for seg in segments:
                        logger.debug(
                            f"[RAW][final] seg={seg['text']!r} speaker={seg['speaker']} "
                            f"t={seg['start']:.2f}-{seg['end']:.2f}"
                        )
                        processed_text = postprocess_text(seg["text"], apply_numbers=True)
                        final_lines.append(
                            {
                                "speaker": seg["speaker"],
                                "text": processed_text,
                                "beg": format_time(seg["start"]),
                                "end": format_time(seg["end"]),
                            }
                        )
                if final_lines:
                    _ghi_vet_ws(final_lines, session_id, 0.0)
                    await websocket.send_json(
                        {
                            "lines": final_lines,
                            "buffer_transcription": "",
                            "latency_ms": 0.0,
                            "speakers": speakers_list,
                            "idle_break": False,
                        }
                    )
                break

    except WebSocketDisconnect:
        log_message(f"WebSocket disconnected: {session_id}")
    except Exception as e:
        log_message(f"Error in websocket_endpoint: {e}")
        # Lỗi CẤU HÌNH phải báo rõ cho client trước khi đóng (trước đây đóng im lặng ⇒ giao diện
        # không biết vì sao phiên chết trong 0,1s).
        khung_loi = _loi_cau_hinh_realtime(e)
        if khung_loi:
            try:
                await websocket.send_json(khung_loi)
            except Exception:
                pass
    finally:
        for task in tasks:
            task.cancel()
        if adapter is not None:
            await adapter.reset()
        
        # Update session status and cleanup
        await session_manager.update_session_status(session_id, SessionStatus.FINALIZING)
        await session_manager.remove_session(session_id)
        
        log_message(f"Session closed and cleaned up: {session_id}")


async def adapter_process_loop(adapter: TranscriptionAdapter, websocket: WebSocket):
    """Single loop: process audio and send results to client"""
    last_sent_payload = ""
    while True:
        try:
            output = await adapter.process()

            if not output.committed_tokens and not output.buffer_text and not output.idle_break:
                await asyncio.sleep(0.1)
                continue

            lines = []
            speakers_list = output.speakers or []
            logger.debug(
                f"[SPK-DIAG] speakers={len(speakers_list)} : "
                + "; ".join(
                    f"{s.get('speaker')}:{s.get('start', '?')}-{s.get('end', '?')}"
                    for s in speakers_list
                )
            )
            for token in output.committed_tokens:
                t_start = token.start if hasattr(token, "start") else token.get("start", 0)
                t_end = token.end if hasattr(token, "end") else token.get("end", 0)

                # Manual speaker mode: override label bằng tên thật do host chọn
                override = getattr(adapter.transcriber, "speaker_override", None) if adapter else None
                if override:
                    segments = [{
                        "text": token.text if hasattr(token, "text") else str(token),
                        "speaker": override,
                        "start": t_start,
                        "end": t_end,
                    }]
                else:
                    segments = split_segment_by_speaker_boundaries(token, speakers_list)

                logger.debug(
                    f"[SPK-DIAG] token {t_start:.2f}-{t_end:.2f} split into {len(segments)} segment(s)"
                )
                for seg in segments:
                    logger.debug(
                        f"[RAW] seg={seg['text']!r} speaker={seg['speaker']} "
                        f"t={seg['start']:.2f}-{seg['end']:.2f}"
                    )
                    processed_text = postprocess_text(seg["text"], apply_numbers=True)

                    lines.append(
                        {
                            "speaker": seg["speaker"],
                            "text": processed_text,
                            "beg": format_time(seg["start"]),
                            "end": format_time(seg["end"]),
                        }
                    )

            response = {
                "lines": lines,
                "buffer_transcription": output.buffer_text,
                "latency_ms": output.latency_ms,
                "speakers": output.speakers or [],
                "idle_break": output.idle_break or False,
                "auto_turn_boundary": output.auto_turn_boundary or False,
                "auto_speaker": output.auto_speaker,
            }

            payload = json.dumps(response, sort_keys=True, ensure_ascii=False)
            if output.idle_break or payload != last_sent_payload:
                await websocket.send_json(response)
                last_sent_payload = payload

            await asyncio.sleep(0.1)
        except asyncio.CancelledError:
            break
        except Exception as e:
            log_message(f"Error in process loop: {e}")
            await asyncio.sleep(1.0)


##### HTTP #####
@app.get("/")
async def get_root():
    return HTMLResponse(html)


@app.get("/health")
async def health_check():
    return {"status": "ok", "model": "CohereLabs/cohere-transcribe-03-2026"}


@app.get("/feature-flags")
async def list_feature_flags():
    """List all feature flags with their current state"""
    flags = feature_manager.get_all_flags() if hasattr(feature_manager, "get_all_flags") else {}
    return {"flags": [f._asdict() if hasattr(f, "_asdict") else f for f in flags]}


@app.post("/feature-flags/{name}/toggle")
async def toggle_feature_flag(name: str):
    """Toggle a feature flag on/off"""
    try:
        current = feature_manager.is_enabled(name)
        if current:
            feature_manager.disable(name)
            new_state = False
        else:
            feature_manager.enable(name)
            new_state = True
        return {"status": "ok", "flag": name, "enabled": new_state, "flags": feature_manager.get_all_flags()}
    except Exception as e:
        return {"status": "error", "message": str(e)}


@app.get("/metrics")
async def get_metrics():
    """Endpoint trả về metrics hệ thống dạng JSON"""
    import psutil

    # Lấy số sessions đang hoạt động
    active_sessions = (
        len(session_manager.sessions) if hasattr(session_manager, "sessions") else 0
    )

    # Lấy memory usage
    process = psutil.Process()
    memory_mb = process.memory_info().rss / 1024 / 1024

    return {
        "status": "ok",
        "active_sessions": active_sessions,
        "memory_mb": round(memory_mb, 1),
        "timestamp": datetime.now().isoformat(),
    }


##### ASYNC FILE TRANSCRIPTION ENDPOINTS #####
@app.post("/transcribe_file_async")
async def transcribe_file_async(
    file: UploadFile = File(...),
    language: str = Form(None),
    use_diarization: bool = Form(None),
    punctuation: bool = Form(True),
    use_vad: bool = Form(True),
    use_dedup: bool = Form(True),
    use_enhancement: bool = Form(False),
    use_postprocess: bool = Form(False),
    postprocess_model: str = Form("tourmii"),
    chunk_size: float = Form(3.0),
    min_chunk_size: float = Form(None),
    chunk_overlap: float = Form(0.4),
    silence_threshold: float = Form(0.8),
    dedup_overlap: float = Form(0.5),
    vad_threshold: float = Form(0.30),
    use_dual_model: bool = Form(False),
    dual_model_strategy: str = Form("dual_cohere"),
    phrase_list: str = Form(None),
):
    """Submit file for async transcription (returns task_id immediately)"""
    import librosa

    lang = _normalize_language(language or args.language)
    phrases = _parse_phrase_list(phrase_list)

    # Validate file
    allowed = {".wav", ".mp3", ".flac", ".m4a", ".ogg", ".webm", ".aac", ".wma"}
    ext = os.path.splitext(file.filename)[1].lower()
    if ext not in allowed:
        return JSONResponse(
            {
                "error": f"Unsupported format: {ext}. Allowed: {', '.join(sorted(allowed))}"
            },
            status_code=400,
        )

    # Save to temp file
    temp_path = None
    try:
        temp_dir = tempfile.mkdtemp()
        temp_path = os.path.join(temp_dir, f"upload{ext}")

        content = await file.read()
        if len(content) > MAX_FILE_SIZE_BYTES:
            return JSONResponse(
                {"error": f"File too large. Max size: {MAX_FILE_SIZE_MB}MB"},
                status_code=413,
            )
        with open(temp_path, "wb") as f:
            f.write(content)

    except Exception as e:
        log_message(f"Error saving file: {e}")
        return JSONResponse(
            {"error": f"Failed to save file: {str(e)}"}, status_code=500
        )

    # Create task
    task_id = str(uuid4())
    task = TranscriptionTask(task_id, file.filename)
    task_store.save(task.to_dict())
    transcription_tasks[task_id] = task

    # Queue for processing with all flags
    await task_queue.put(
        (
            task,
            temp_path,
            lang,
            use_diarization,
            punctuation,
            use_vad,
            use_dedup,
            use_enhancement,
            use_postprocess,
            postprocess_model,
            chunk_size,
            min_chunk_size,
            chunk_overlap,
            silence_threshold,
            dedup_overlap,
            vad_threshold,
            use_dual_model,
            dual_model_strategy,
            phrases,
        )
    )

    return JSONResponse(
        {
            "task_id": task_id,
            "status": "pending",
            "message": "Task queued successfully",
            "punctuation": punctuation,
        }
    )


@app.get("/transcription_tasks")
async def list_transcription_tasks():
    """List all transcription tasks"""
    saved = {t['task_id']: t for t in task_store.all()}
    saved.update({key: _json_safe(t.to_dict()) for key, t in transcription_tasks.items()})
    return JSONResponse({"tasks": list(saved.values())})


@app.get("/transcription_tasks/{task_id}")
async def get_transcription_task(task_id: str):
    """Get status of a transcription task"""
    task = transcription_tasks.get(task_id)
    if not task:
        saved = task_store.get(task_id)
        if saved is not None:
            return JSONResponse(saved)
        return JSONResponse({"error": "Task not found"}, status_code=404)

    return JSONResponse(_json_safe(task.to_dict()))


@app.delete("/transcription_tasks/{task_id}")
async def delete_transcription_task(task_id: str):
    """Delete a completed transcription task"""
    task = transcription_tasks.get(task_id)
    saved = task.to_dict() if task else task_store.get(task_id)
    if not saved:
        return JSONResponse({"error": "Task not found"}, status_code=404)

    if saved['status'] in ("processing", "pending"):
        return JSONResponse(
            {"error": "Cannot delete task in progress"}, status_code=400
        )

    task_store.delete(task_id)
    transcription_tasks.pop(task_id, None)
    return JSONResponse({"status": "deleted", "task_id": task_id})


@app.post("/transcribe_file")
async def transcribe_file(
    file: UploadFile = File(None),
    files: List[UploadFile] = File(None),
    file_path: str = Form(None),
    file_paths: List[str] = Form(None),
    language: str = Form(None),
    use_diarization: bool = Form(None),
    use_vad_chunking: bool = Form(None),
    use_vad: bool = Form(None),  # tên thay thế cho use_vad_chunking (backend Go gửi tên này)
    vad_type: str = Form("silero"),
    use_dedup: bool = Form(None),
    use_enhancement: bool = Form(None),
    use_dual_model: bool = Form(None),
    dual_model_strategy: str = Form("dual_cohere"),
    use_postprocess: bool = Form(None),
    postprocess_model: str = Form("tourmii"),
    chunk_size: float = Form(None),
    chunk_overlap: float = Form(None),
    silence_threshold: float = Form(None),
    dedup_overlap: float = Form(None),
    return_segments: bool = Form(True),
    return_words: bool = Form(False),
    punctuation: bool = Form(True),
    phrase_list: str = Form(None),
    # Bản vá 2 (2026-10-04): backend Go gửi hai trường này từ lâu nhưng tuyến ĐỒNG BỘ không khai
    # báo ⇒ bị bỏ qua âm thầm (tuyến bất đồng bộ nhận đủ). Xem docs/ke-hoach-sua-asr-2026-10-04.md.
    vad_threshold: float = Form(None),
    min_chunk_size: float = Form(None),
):
    """Transcribe uploaded file(s) or local file path(s)

    Supports both single and batch transcription with per-request configuration:
    - Single file: file + file_path parameters
    - Batch files: files + file_paths parameters

    Args:
        file: Single uploaded audio file (multipart/form-data)
        files: Multiple uploaded audio files (multipart/form-data)
        file_path: Path to single local audio file
        file_paths: Paths to multiple local audio files
        language: Language code (default: from server args)
        use_diarization: Enable speaker diarization (default: from server args)
        use_vad_chunking: Use VAD-based chunking (default: from server args)
        use_dedup: Enable deduplication (default: from server args)
        use_enhancement: Enable audio enhancement (default: from server args)
        chunk_size: Chunk size in seconds (default: from server args)
        chunk_overlap: Chunk overlap in seconds (default: from server args)
        silence_threshold: Silence threshold in seconds (default: from server args)
        dedup_overlap: Dedup overlap in seconds (default: from server args)
        return_segments: Return segment-level transcription
        return_words: Return word-level timestamps
        punctuation: Include punctuation in output (default: True)
    """
    import librosa

    start_time = time()
    lang = _normalize_language(language or args.language)
    phrases = _parse_phrase_list(phrase_list)

    # Helper to convert string to boolean for form data
    def str_to_bool(v):
        if isinstance(v, bool):
            return v
        if isinstance(v, str):
            return v.lower() in ("true", "1", "yes", "on")
        return bool(v)

    # Use request parameters if provided, otherwise use server defaults
    use_diar = (
        str_to_bool(use_diarization)
        if use_diarization is not None
        else args.use_diarization
    )
    use_vad = (
        str_to_bool(use_vad_chunking)
        if use_vad_chunking is not None
        else (str_to_bool(use_vad) if use_vad is not None else args.use_vad_chunking)
    )
    vad_type = vad_type if vad_type in ["silero", "ten"] else "silero"
    use_dup = str_to_bool(use_dedup) if use_dedup is not None else args.use_dedup
    use_enh = (
        str_to_bool(use_enhancement)
        if use_enhancement is not None
        else args.use_enhancement
    )
    use_pp = str_to_bool(use_postprocess) if use_postprocess is not None else False
    use_dm = str_to_bool(use_dual_model) if use_dual_model is not None else args.use_dual_model
    dm_strategy = dual_model_strategy if dual_model_strategy in ["cohere", "gipformer", "dual_cohere", "dual_auto"] else "dual_cohere"
    return_seg = str_to_bool(return_segments) if return_segments is not None else True
    return_word = str_to_bool(return_words) if return_words is not None else False
    punct = str_to_bool(punctuation) if punctuation is not None else True

    chunk_sz = chunk_size if chunk_size is not None else args.chunk_size
    chunk_ovlp = chunk_overlap if chunk_overlap is not None else args.chunk_overlap
    silence_thr = (
        silence_threshold if silence_threshold is not None else args.silence_threshold
    )
    dedup_ovlp = dedup_overlap if dedup_overlap is not None else args.dedup_overlap

    # ── Bản vá 2: hai tham số tới từ Go phải có HIỆU LỰC (trước đây bị bỏ qua) ──────────────
    vad_thr = vad_threshold if vad_threshold is not None else args.vad_threshold
    min_chunk = min_chunk_size if min_chunk_size is not None else args.min_chunk_size
    if not (0.0 < float(vad_thr) <= 1.0):
        return JSONResponse(
            {"error": f"vad_threshold phải trong khoảng (0, 1]: {vad_thr}"}, status_code=400
        )
    if float(min_chunk) < 0:
        return JSONResponse(
            {"error": f"min_chunk_size phải ≥ 0: {min_chunk}"}, status_code=400
        )
    # Ghi cấu hình HIỆU LỰC ngay trước VAD/ASR (yêu cầu của bản vá 2: khớp Go gửi → FastAPI nhận
    # → hàm thực thi nhận).
    log_message(
        "Transcribe request (cấu hình hiệu lực): "
        f"language={lang}, vad={use_vad}, vad_type={vad_type}, vad_threshold={vad_thr}, "
        f"min_chunk_size={min_chunk}, chunk_size={chunk_sz}, chunk_overlap={chunk_ovlp}, "
        f"silence_threshold={silence_thr}, dedup={use_dup}, dedup_overlap={dedup_ovlp}, "
        f"diar={use_diar}, enh={use_enh}, postprocess={use_pp}, dual={use_dm}, "
        f"no_speech_gate={os.environ.get('ENOTEBOOK_NO_SPEECH_GATE', '1') != '0'}"
    )

    # ── Bản vá 1: cổng "không có tiếng nói" cho ĐƯỜNG TỆP ───────────────────────────────────
    # Vì sao: VAD không thấy tiếng nói ⇒ mã cũ tự tạo một lượt nói phủ CẢ TỆP rồi giải mã, sinh
    # chữ không ai nói (đo 2026-10-03: im lặng 116 từ/phút, tiếng quạt 64). Cổng này chạy TRƯỚC
    # mọi nhánh có thể sinh chữ (ASR, dual-model, hậu xử lý) và dùng được cả khi tắt VAD-chunking.
    CONG_KHONG_LOI = os.environ.get("ENOTEBOOK_NO_SPEECH_GATE", "1") != "0"

    def _cong_khong_loi(audio, ten):
        """True = CHẶN tệp này (coi như không có tiếng nói).

        VAD không khả dụng: nếu người dùng BẬT VAD-chunking ⇒ lỗi rõ (VADUnavailableError);
        nếu họ đã chủ động TẮT VAD-chunking thì cổng chỉ là bảo vệ thêm ⇒ ghi cảnh báo và đi tiếp
        theo đúng lựa chọn của họ.
        """
        if not CONG_KHONG_LOI:
            return False
        try:
            co_loi = asr.co_phat_hien_tieng_noi(audio, vad_thr)
        except VADUnavailableError as e:
            if use_vad:
                raise
            log_message(f"[cổng không lời] VAD không khả dụng, use_vad=false ⇒ bỏ qua cổng: {e}")
            return False
        if not co_loi:
            log_message(f"[cổng không lời] {ten}: VAD không thấy tiếng nói ⇒ trả rỗng, KHÔNG giải mã")
        return not co_loi

    log_message(
        f"Transcribe request: vad={use_vad}, vad_type={vad_type}, dedup={use_dup}, diar={use_diar}, enh={use_enh}"
    )

    # Determine if batch or single
    is_batch = (files is not None and len(files or []) > 0) or (
        file_paths is not None and len(file_paths or []) > 0
    )

    # Collect audio files and paths
    audio_list = []
    filenames = []
    temp_paths = []

    try:
        # Handle uploaded files
        if files and len(files) > 0:
            allowed = {".wav", ".mp3", ".flac", ".m4a", ".ogg", ".webm", ".aac", ".wma"}
            for uploaded_file in files:
                ext = os.path.splitext(uploaded_file.filename)[1].lower()
                if ext not in allowed:
                    return JSONResponse(
                        {
                            "error": f"Unsupported format: {ext}. Allowed: {', '.join(sorted(allowed))}"
                        },
                        status_code=400,
                    )

                temp_dir = tempfile.mkdtemp()
                temp_path = os.path.join(temp_dir, f"upload{ext}")

                content = await uploaded_file.read()
                if len(content) > MAX_FILE_SIZE_BYTES:
                    return JSONResponse(
                        {"error": f"File too large. Max size: {MAX_FILE_SIZE_MB}MB"},
                        status_code=413,
                    )
                with open(temp_path, "wb") as f:
                    f.write(content)

                audio, sr = librosa.load(temp_path, sr=16000, mono=True)
                peak = np.max(np.abs(audio))
                if peak > 0:
                    audio = (audio / peak) * args.amplify_factor

                audio_list.append(audio)
                filenames.append(uploaded_file.filename)
                temp_paths.append(temp_path)
                log_message(
                    f"Uploaded file: {uploaded_file.filename} ({len(content)} bytes)"
                )

        elif file and not files:
            # Single file upload
            allowed = {".wav", ".mp3", ".flac", ".m4a", ".ogg", ".webm", ".aac", ".wma"}
            ext = os.path.splitext(file.filename)[1].lower()
            if ext not in allowed:
                return JSONResponse(
                    {
                        "error": f"Unsupported format: {ext}. Allowed: {', '.join(sorted(allowed))}"
                    },
                    status_code=400,
                )

            temp_dir = tempfile.mkdtemp()
            temp_path = os.path.join(temp_dir, f"upload{ext}")

            content = await file.read()
            if len(content) > MAX_FILE_SIZE_BYTES:
                return JSONResponse(
                    {"error": f"File too large. Max size: {MAX_FILE_SIZE_MB}MB"},
                    status_code=413,
                )
            with open(temp_path, "wb") as f:
                f.write(content)

            audio, sr = librosa.load(temp_path, sr=16000, mono=True)
            peak = np.max(np.abs(audio))
            if peak > 0:
                audio = (audio / peak) * args.amplify_factor

            audio_list.append(audio)
            filenames.append(file.filename)
            temp_paths.append(temp_path)
            log_message(f"Uploaded file: {file.filename} ({len(content)} bytes)")

        # Handle local file paths
        if file_paths and len(file_paths) > 0:
            for path in file_paths:
                if not os.path.exists(path):
                    return JSONResponse(
                        {"error": f"File not found: {path}"}, status_code=404
                    )

                audio, sr = librosa.load(path, sr=16000, mono=True)
                peak = np.max(np.abs(audio))
                if peak > 0:
                    audio = (audio / peak) * args.amplify_factor

                audio_list.append(audio)
                filenames.append(os.path.basename(path))

        elif file_path and not file_paths:
            # Single file path
            if not os.path.exists(file_path):
                return JSONResponse(
                    {"error": f"File not found: {file_path}"}, status_code=404
                )

            audio, sr = librosa.load(file_path, sr=16000, mono=True)
            peak = np.max(np.abs(audio))
            if peak > 0:
                audio = (audio / peak) * args.amplify_factor

            audio_list.append(audio)
            filenames.append(os.path.basename(file_path))

        if not audio_list:
            return JSONResponse(
                {
                    "error": "Either 'file'/'files' or 'file_path'/'file_paths' is required"
                },
                status_code=400,
            )

        # Bản TRƯỚC khi lọc phổ, dành cho tách giọng (cùng lý do như tuyến bất đồng bộ:
        # lọc phổ làm hỏng nhãn người nói). Chỉ giữ khi thật cần để không nhân đôi bộ nhớ.
        audio_list_pre_enhance = list(audio_list) if use_diar else None

        # Apply audio enhancement if enabled
        if use_enh:
            from cohere_asr.cohere_backend import enhance_audio_spectral_gating

            log_message("Applying audio enhancement...")
            audio_list = [enhance_audio_spectral_gating(audio) for audio in audio_list]

        # Calculate duration for each file
        durations = []
        for audio in audio_list:
            duration = len(audio) / 16000.0
            durations.append(round(duration, 2))

        # Transcribe (batch or single)
        khong_loi = [False] * len(audio_list)  # tệp nào bị cổng chặn (không có tiếng nói)
        if len(audio_list) > 1 or is_batch:
            # KHONG co ham `transcribe_batch` (goi vao la 500: 'CohereASR' object has no
            # attribute 'transcribe_batch') - chay TUNG tep bang dung hai nhanh cua duong
            # mot-tep. Xem docs/der-voxconverse-2026-10-03.md muc 3.
            log_message(f"Batch transcribing {len(audio_list)} files")
            results_batch = []
            for i, a in enumerate(audio_list):
                if _cong_khong_loi(a, filenames[i]):
                    results_batch.append([])
                    khong_loi[i] = True
                    continue
                if use_vad:
                    results_batch.append(
                        asr.transcribe_vad_chunked(
                            a, language=lang, punctuation=punctuation,
                            chunk_size_s=chunk_sz, overlap_s=chunk_ovlp,
                            silence_threshold_s=silence_thr, use_dedup=use_dup,
                            dedup_overlap_s=dedup_ovlp, min_chunk_s=min_chunk,
                            vad_threshold=vad_thr, trace_phien=filenames[i],
                        )
                    )
                else:
                    results_batch.append(
                        asr.transcribe(a, language=lang,
                                       return_timestamps=return_seg,
                                       punctuation=punctuation)
                    )
        else:
            # Single file - decide which engine to use
            if _cong_khong_loi(audio_list[0], filenames[0]):
                segments = []
                khong_loi[0] = True
            elif use_vad:
                log_message(f"Using Realtime engine (VAD/Dedup) for: {filenames[0]}")
                # Create Realtime adapter
                from server.realtime_adapter import create_adapter

                adapter = create_adapter(
                    asr_backend=asr,
                    session_id=str(uuid4()),
                    language=lang,
                    enable_diarization=use_diar,
                )
                # Process using adapter (sync wrapper for batch)
                # Note: Realtime adapter needs careful usage in sync context
                # For simplicity, we use the engine's internal VAD chunking logic
                segments = asr.transcribe_vad_chunked(
                    audio_list[0],
                    language=lang,
                    punctuation=punctuation,
                    chunk_size_s=chunk_sz,
                    overlap_s=chunk_ovlp,
                    silence_threshold_s=silence_thr,
                    use_dedup=use_dup,
                    dedup_overlap_s=dedup_ovlp,
                    min_chunk_s=min_chunk,
                    vad_threshold=vad_thr,
                    trace_phien=filenames[0],
                )
            else:
                log_message(f"Transcribing single file: {filenames[0]}")
                segments = asr.transcribe(
                    audio_list[0],
                    language=lang,
                    return_timestamps=return_segments,
                    punctuation=punctuation,
                )
            results_batch = [segments]

        # Dual-model comparison (single file only, skip batch, skip tệp không có tiếng nói)
        if use_dm and _gipformer_backend is not None and len(audio_list) == 1 and not khong_loi[0]:
            from cohere_asr.dual_model_engine import DualModelEngine
            engine = DualModelEngine(cohere_backend=asr, gipformer_backend=_gipformer_backend)
            dual_result = engine.transcribe_dual(audio_list[0], 16000, dm_strategy)
            if dual_result.final_text:
                log_message(
                    f"Dual model: agreement={dual_result.agreement_score:.3f} "
                    f"confidence={dual_result.confidence} strategy={dm_strategy}"
                )
                full_text_override = dual_result.final_text
                # Override text in each segment proportionally (preserve timestamps)
                for batch_segments in results_batch:
                    if batch_segments and full_text_override:
                        cohere_words = " ".join(s.text for s in batch_segments).split()
                        override_words = full_text_override.split()
                        if len(override_words) > 0 and len(cohere_words) > 0:
                            ratio = len(override_words) / len(cohere_words)
                            word_idx = 0
                            for s in batch_segments:
                                seg_word_count = len(s.text.split())
                                assign_count = max(1, round(seg_word_count * ratio))
                                assigned = " ".join(override_words[word_idx:word_idx + assign_count])
                                if assigned:
                                    s.text = assigned
                                word_idx += assign_count

        # Tách giọng chạy ĐỘC LẬP với VAD: bộ tách giọng làm việc trên cả tệp nên không cần
        # khung VAD. Điều kiện cũ đòi `use_vad` ⇒ tắt VAD là không có dữ liệu người nói, mà mã
        # vẫn dán một nhãn bịa cho mọi đoạn (đo được 2026-10-03: mọi đoạn thành "SPEAKER_1").
        speaker_info = []
        if use_diar and len(audio_list) > 0:
            if torch is None:
                log_message("Diarization skipped: torch not available")
            else:
                try:
                    log_message(
                        f"Running diarization on {len(audio_list)} audio chunks..."
                    )
                    diar_processor = get_diarization_processor()

                    for i, audio_np in enumerate(audio_list_pre_enhance or audio_list):
                        # Preload with torchaudio to bypass torchcodec
                        waveform = torch.from_numpy(audio_np).float().unsqueeze(0)
                        audio_tensor = {"waveform": waveform, "sample_rate": 16000}

                        speakers, embeddings = diar_processor(audio_tensor, return_embeddings=True)
                        log_message(
                            f"Chunk {i}: found {len(speakers)} speaker segments"
                        )
                        if speakers:
                            speaker_info.append(_speaker_entries_with_embeddings(speakers, embeddings))
                except Exception as e:
                    log_message(f"Diarization error: {e}")

        logger.debug(
            f"[SPK-DIAG][worker] use_diar={use_diar} use_vad={use_vad} "
            f"speaker_info chunks={len(speaker_info)} total_speakers="
            + str(sum(len(s) for s in speaker_info))
        )

        # Build response
        result = {
            "status": "succeeded",
            "batch_count": len(audio_list),
            "processing_time_sec": round(time() - start_time, 2),
            "language": lang,
            "punctuation": punctuation,
            "duration_sec": durations[0] if len(durations) == 1 else durations,
            "results": [],
        }

        for i, (filename, segments) in enumerate(zip(filenames, results_batch)):
            full_text = " ".join(s.text for s in segments)
            if khong_loi[i]:
                # Tệp không có tiếng nói: KHÔNG chạy hậu xử lý/cụm từ trên văn bản rỗng (mọi nhánh
                # sinh chữ đã bị chặn từ trước) và đánh dấu rõ để giao diện diễn đạt
                # "Chưa phát hiện tiếng nói" — KHÔNG lưu câu đó thành nội dung phiên âm.
                full_text = ""
                result_item = {
                    "filename": filename,
                    "transcript": "",
                    "duration_sec": durations[i],
                    "no_speech": True,
                }
                if return_segments:
                    result_item["segments"] = []
                result["results"].append(result_item)
                continue
            full_text = postprocess_text(
                full_text,
                apply_standardization=True,
                apply_hotfix=True,
                apply_numbers=True,
            )
            if use_pp:
                full_text = get_postprocessor(model=postprocess_model, hf_token=args.hf_token).process(full_text)
            if phrases:
                full_text = apply_phrase_list(full_text, phrases)

            result_item = {
                "filename": filename,
                "transcript": full_text,
                "duration_sec": durations[i],
            }

            # Segments with timestamps and speakers
            if return_segments:
                # Split each segment at speaker boundaries so a chunk spanning
                # multiple speakers yields one sub-segment per speaker.
                spk_list = speaker_info[i] if (speaker_info and len(speaker_info) > i) else []
                sub_segments = []
                for s in segments:
                    for sub in split_segment_by_speaker_boundaries(s, spk_list):
                        sub_segments.append(sub)

                seg_texts = [
                    postprocess_text(
                        sub["text"],
                        apply_standardization=True,
                        apply_hotfix=True,
                        apply_numbers=True,
                    )
                    for sub in sub_segments
                ]
                if use_pp:
                    seg_texts = get_postprocessor(
                        model=postprocess_model, hf_token=args.hf_token, device=args.device
                    ).process_batch(seg_texts)
                if phrases:
                    seg_texts = _apply_phrase_list_all(seg_texts, phrases)
                segments_with_speakers = [
                    {
                        "text": seg_text,
                        "start": round(sub["start"], 2),
                        "end": round(sub["end"], 2),
                        "speaker": sub["speaker"],
                    }
                    for sub, seg_text in zip(sub_segments, seg_texts)
                ]
                log_message(
                    f"[SPK-DIAG][file] {filename}: {len(segments)} segments -> "
                    f"{len(segments_with_speakers)} sub-segments "
                    f"(speakers={len(spk_list)})"
                )
                result_item["segments"] = segments_with_speakers

                # Word-level timestamps
                if return_words and segments:
                    words = asr.ts_words(segments)
                    result_item["words"] = [
                        {
                            "text": w.text,
                            "start": round(w.start, 2),
                            "end": round(w.end, 2),
                            "confidence": round(w.confidence, 2),
                        }
                        for w in words
                    ]

                # Save transcript to file if storage path specified
                if args.transcript_storage and segments and result_item.get("transcript"):
                    try:
                        os.makedirs(args.transcript_storage, exist_ok=True)
                        base_name = os.path.splitext(filename)[0]
                        output_path = os.path.join(
                            args.transcript_storage, f"{base_name}.json"
                        )

                        transcript_data = {
                            "filename": filename,
                            "transcript": result_item["transcript"],
                            "segments": result_item.get("segments", []),
                            "speakers": speaker_info[i]
                            if speaker_info and len(speaker_info) > i
                            else [],
                            "duration_sec": durations[i],
                        }

                        with open(output_path, "w", encoding="utf-8") as f:
                            json.dump(transcript_data, f, ensure_ascii=False, indent=2)

                        log_message(f"Saved transcript to: {output_path}")
                    except Exception as e:
                        log_message(f"Failed to save transcript: {e}")

            result["results"].append(result_item)

        return JSONResponse(result)

    except VADUnavailableError as e:
        # VAD là phần người dùng yêu cầu (use_vad=true) mà không chạy được ⇒ báo lỗi RÕ, KHÔNG
        # trả về một biên bản "thành công" (trước đây âm thầm giải mã cả tệp).
        log_message(f"VAD không khả dụng cho yêu cầu này: {e}")
        return JSONResponse(
            {"error": f"Không chạy được bộ dò tiếng nói (VAD): {e}",
             "code": "VAD_UNAVAILABLE"},
            status_code=503,
        )
    except Exception as e:
        log_message(f"Transcription error: {e}")
        return JSONResponse({"error": str(e)}, status_code=500)
    finally:
        # Clean up temp files
        for temp_path in temp_paths:
            if temp_path and os.path.exists(temp_path):
                try:
                    os.remove(temp_path)
                except Exception as e:
                    log_message(f"Failed to remove temp file {temp_path}: {e}")
            if temp_path:
                temp_dir = os.path.dirname(temp_path)
                if temp_dir and temp_dir != os.path.dirname(os.path.abspath(__file__)):
                    try:
                        os.rmdir(temp_dir)
                    except OSError:
                        pass


OVERLAP_EPSILON_S = 0.05

def _word_aligned_cuts(text, seg_start, seg_end, cuts):
    """Vị trí cắt trong `text` cho từng mốc thời gian, làm tròn về RANH GIỚI TỪ.

    Trả về danh sách chỉ số TĂNG DẦN trong [0, len(text)]: đầu là 0, cuối là len(text), ở giữa
    là một chỉ số cho mỗi mốc. Mọi mảnh đều cắt từ CÙNG dãy chỉ số này nên ghép lại đúng bằng
    văn bản gốc — không mất chữ, không lặp chữ, không cắt giữa từ.

    (Chưa có mốc từ thật nên đây vẫn là phép chia gần đúng theo tỷ lệ thời gian; nhưng cắt
    giữa từ làm biên bản sai chữ — "hello world" thành "hell" — nên chặn ở đây.)
    """
    n = len(text)
    total = seg_end - seg_start
    idx = [0]
    for t in cuts:
        if total <= 0:
            i = n
        else:
            frac = min(1.0, max(0.0, (t - seg_start) / total))
            i = int(round(frac * n))
        i = max(0, min(n, i))
        # Lùi về ranh giới từ gần nhất phía trước.
        while 0 < i < n and not text[i].isspace() and not text[i - 1].isspace():
            i -= 1
        if i < idx[-1]:
            i = idx[-1]
        idx.append(i)
    idx.append(n)
    return idx

def _slice_text_proportional(text, seg_start, seg_end, range_start, range_end):
    """Cắt văn bản theo tỷ lệ thời gian, CHỈ ở ranh giới từ."""
    if seg_end <= seg_start:
        return text.strip()
    idx = _word_aligned_cuts(text, seg_start, seg_end, [range_start, range_end])
    return text[idx[1]:idx[2]].strip()

def _speaker_for_range(r_start, r_end, speakers):
    """Get speaker for a sub-range using weighted overlap with tie-break by boundary proximity."""
    mid = (r_start + r_end) / 2.0
    overlaps = []
    for sp in speakers:
        sp_start, sp_end = sp.get("start", 0), sp.get("end", 0)
        overlap = max(0, min(r_end, sp_end) - max(r_start, sp_start))
        if overlap <= 0:
            continue
        gap = min(abs(mid - sp_start), abs(mid - sp_end))
        overlaps.append((overlap, gap, sp.get("speaker") or None))
    if not overlaps:
        # Không có lượt nào chồng lấn ⇒ nếu cũng không có lượt nào gần thì trả None
        # (chưa xác định người nói), KHÔNG bịa nhãn.
        return _nearest_speaker(r_start, r_end, speakers)
    overlaps.sort(key=lambda o: (-o[0], o[1]))
    best_overlap = overlaps[0][0]
    near_ties = [o for o in overlaps if best_overlap - o[0] <= OVERLAP_EPSILON_S]
    near_ties.sort(key=lambda o: o[1])
    return near_ties[0][2]

def split_segment_by_speaker_boundaries(segment, speakers):
    """Split segment into sub-segments at speaker boundaries.
    
    Returns a list of dicts with keys: speaker, text, start, end.
    Uses weighted overlap with 50ms epsilon tie-break. Text is split
    proportionally to time ranges (approximate, will be refined when word
    timestamps are available).
    """
    seg_start = segment.start if hasattr(segment, "start") else segment.get("start", 0)
    seg_end = segment.end if hasattr(segment, "end") else segment.get("end", 0)
    text = segment.text if hasattr(segment, "text") else segment.get("text", "")
    
    # Thu thập các boundary (speaker_start hoặc speaker_end) nằm trong (seg_start, seg_end)
    boundaries = set()
    for sp in speakers:
        bp, ep = sp.get("start", 0), sp.get("end", 0)
        if seg_start < bp < seg_end:
            boundaries.add(bp)
        if seg_start < ep < seg_end:
            boundaries.add(ep)
    
    if not boundaries:
        speaker = _find_speaker_for_segment(segment, speakers)
        return [{"speaker": speaker, "text": text, "start": seg_start, "end": seg_end}]
    
    cuts = sorted(boundaries)
    # Cắt ở CÙNG một dãy chỉ số cho mọi mảnh ⇒ ghép lại đúng bằng văn bản gốc.
    idx = _word_aligned_cuts(text, seg_start, seg_end, cuts)
    results = []
    for k in range(len(cuts) + 1):
        r_start = seg_start if k == 0 else cuts[k - 1]
        r_end = seg_end if k == len(cuts) else cuts[k]
        sub_text = text[idx[k]:idx[k + 1]].strip()
        if sub_text:
            results.append({
                "speaker": _speaker_for_range(r_start, r_end, speakers),
                "text": sub_text,
                "start": r_start,
                "end": r_end,
            })
    return results


def _find_speaker_for_segment(segment, speakers):
    """Find the most likely speaker for a given segment.

    Args:
        segment: Segment with start/end attrs or dict with start/end keys
        speakers: List of dicts with speaker/start/end keys

    Returns:
        Speaker label string
    """
    if not speakers:
        # Không có dữ liệu tách giọng ⇒ CHƯA XÁC ĐỊNH người nói, không bịa nhãn.
        return None

    # Handle both CohereSegment objects and dicts
    seg_start = segment.start if hasattr(segment, "start") else segment.get("start", 0)
    seg_end = segment.end if hasattr(segment, "end") else segment.get("end", 0)

    seg_mid = (seg_start + seg_end) / 2.0

    overlaps = []
    for speaker_seg in speakers:
        sp_start = speaker_seg.get("start", 0)
        sp_end = speaker_seg.get("end", 0)
        overlap = max(0, min(seg_end, sp_end) - max(seg_start, sp_start))
        if overlap <= 0:
            continue
        gap = min(abs(seg_mid - sp_start), abs(seg_mid - sp_end))
        overlaps.append((overlap, gap, speaker_seg.get("speaker") or None))

    if not overlaps:
        return _nearest_speaker(seg_start, seg_end, speakers)

    overlaps.sort(key=lambda o: (-o[0], o[1]))
    best_overlap = overlaps[0][0]
    # Sub-second float noise from diarization must not decide a speaker on its
    # own: candidates within 50ms of the best are tied, resolved by boundary
    # proximity to the segment midpoint instead of list order.
    near_ties = [o for o in overlaps if best_overlap - o[0] <= 0.05]
    near_ties.sort(key=lambda o: o[1])
    return near_ties[0][2]


def _nearest_speaker(seg_start, seg_end, speakers):
    """Người nói gần nhất khi không có lượt nào chồng lấn đoạn.

    Span CHỨA đoạn là câu trả lời đúng — bản cũ bỏ qua đúng trường hợp này (`continue`) nên
    các chỗ gọi phải bịa nhãn "SPEAKER_1", nghĩa là đoạn nằm gọn trong lượt của một người vẫn
    bị gán cho một người không tồn tại.
    """
    best_speaker = None
    best_dist = -1.0
    for sp in speakers:
        sp_start = sp.get("start", 0)
        sp_end = sp.get("end", 0)
        nhan = sp.get("speaker") or None
        if sp_start <= seg_start and seg_end <= sp_end:
            return nhan
        if seg_end < sp_start:
            dist = sp_start - seg_end
        else:
            dist = seg_start - sp_end
        if best_dist < 0 or dist < best_dist:
            best_dist = dist
            best_speaker = nhan
    return best_speaker


def _speaker_entries_with_embeddings(speakers, embeddings=None):
    """Build JSON-safe speaker segment entries with optional per-speaker embeddings."""
    embeddings = embeddings or {}
    entries = []
    for seg in speakers:
        entry = {
            "speaker": seg.speaker,
            "start": round(seg.start, 2),
            "end": round(seg.end, 2),
        }
        embedding = embeddings.get(seg.speaker)
        if embedding is not None:
            entry["embedding"] = embedding
        entries.append(entry)
    return entries


def decode_and_resample(audio_data, original_sr, target_sr=16000):
    """Decode and resample audio"""
    from scipy.signal import resample

    if original_sr == target_sr:
        return np.frombuffer(audio_data, dtype=np.int16).astype(np.float32) / 32768.0

    audio_np = np.frombuffer(audio_data, dtype=np.int16)
    num_target = int(len(audio_np) * target_sr / original_sr)
    resampled = resample(audio_np, num_target)
    return resampled.astype(np.float32) / 32768.0


_PCM_DUMP_FILE = None


def dump_pcm(block) -> None:
    """Ghi lại ĐÚNG audio mà server đưa cho bộ phiên âm.

    Bật bằng biến môi trường ENOTEBOOK_DUMP_PCM=<đường dẫn>. Chỉ để chẩn đoán: dùng để đối chiếu xem
    audio đến tay bộ phiên âm có đúng bằng audio gốc không (nghi vấn còn lại sau khi đã loại trừ lớp
    phiên âm và nhịp phát).
    """
    global _PCM_DUMP_FILE
    path = os.environ.get("ENOTEBOOK_DUMP_PCM")
    if not path:
        return
    try:
        if _PCM_DUMP_FILE is None:
            _PCM_DUMP_FILE = open(path, "ab", buffering=0)
        _PCM_DUMP_FILE.write(np.asarray(block, dtype=np.float32).tobytes())
    except Exception as exc:  # chẩn đoán không được làm chết phiên
        logger.debug("dump_pcm lỗi: %s", exc)


def generate_self_signed_cert(certfile, keyfile):
    """Generate self-signed certificate for development"""
    import ssl
    from datetime import datetime, timedelta

    try:
        from cryptography import x509
        from cryptography.hazmat.primitives import hashes, serialization
        from cryptography.hazmat.primitives.asymmetric import rsa
        from cryptography.x509.oid import NameOID

        log_message("Generating self-signed certificate...")

        # Generate private key
        key = rsa.generate_private_key(
            public_exponent=65537,
            key_size=2048,
        )

        # Generate certificate
        subject = issuer = x509.Name(
            [
                x509.NameAttribute(NameOID.COUNTRY_NAME, "US"),
                x509.NameAttribute(NameOID.STATE_OR_PROVINCE_NAME, "Local"),
                x509.NameAttribute(NameOID.LOCALITY_NAME, "Localhost"),
                x509.NameAttribute(NameOID.ORGANIZATION_NAME, "Cohere Transcribe Dev"),
                x509.NameAttribute(NameOID.COMMON_NAME, "localhost"),
            ]
        )

        cert = (
            x509.CertificateBuilder()
            .subject_name(subject)
            .issuer_name(issuer)
            .public_key(key.public_key())
            .serial_number(x509.random_serial_number())
            .not_valid_before(datetime.now(UTC))
            .not_valid_after(datetime.now(UTC) + timedelta(days=365))
            .add_extension(
                x509.SubjectAlternativeName(
                    [
                        x509.DNSName("localhost"),
                        x509.DNSName("127.0.0.1"),
                        x509.IPAddress(ipaddress.IPv4Address("127.0.0.1")),
                    ]
                ),
                critical=False,
            )
            .sign(key, hashes.SHA256())
        )

        # Write key
        with open(keyfile, "wb") as f:
            f.write(
                key.private_bytes(
                    encoding=serialization.Encoding.PEM,
                    format=serialization.PrivateFormat.TraditionalOpenSSL,
                    encryption_algorithm=serialization.NoEncryption(),
                )
            )

        # Write cert
        with open(certfile, "wb") as f:
            f.write(cert.public_bytes(serialization.Encoding.PEM))

        log_message(f"Certificate saved to {certfile}")
        log_message(f"Key saved to {keyfile}")

    except ImportError:
        log_message("cryptography package not installed, using openssl fallback...")
        import subprocess

        subprocess.run(
            [
                "openssl",
                "req",
                "-x509",
                "-newkey",
                "rsa:2048",
                "-keyout",
                keyfile,
                "-out",
                certfile,
                "-days",
                "365",
                "-nodes",
                "-subj",
                "/CN=localhost/O=Cohere Transcribe Dev",
            ],
            check=True,
        )


def run_server(run_args):
    """Run server"""
    global args
    args = run_args

    import uvicorn

    setup_loggers(level=getattr(logging, run_args.log_level))

    # Ensure root logger propagates to stderr so module-level logger.info() appears in Docker logs
    root_logger = logging.getLogger()
    if not root_logger.handlers:
        root_level = getattr(logging, run_args.log_level, logging.INFO)
        root_handler = logging.StreamHandler(sys.stderr)
        root_handler.setLevel(root_level)
        root_logger.addHandler(root_handler)
        root_logger.setLevel(root_level)

    # Handle SSL
    ssl_kwargs = {}
    if run_args.ssl:
        certfile = run_args.ssl_certfile or "ssl/server.crt"
        keyfile = run_args.ssl_keyfile or "ssl/server.key"

        # Generate self-signed cert if not provided
        if not os.path.exists(certfile) or not os.path.exists(keyfile):
            os.makedirs(os.path.dirname(certfile) or "ssl", exist_ok=True)
            generate_self_signed_cert(certfile, keyfile)

        ssl_kwargs = {
            "ssl_certfile": certfile,
            "ssl_keyfile": keyfile,
        }
        protocol = "https"
    else:
        protocol = "http"

    log_message(f"Starting server on {protocol}://{run_args.host}:{run_args.port}")
    if run_args.ssl:
        log_message("SSL enabled - self-signed certificate (browser will show warning)")
        log_message("For Chrome: Click Advanced -> Proceed to localhost (unsafe)")

    uvicorn.run(
        "server.cohere_server:app",
        host=run_args.host,
        port=run_args.port,
        reload=False,
        **ssl_kwargs,
    )


if __name__ == "__main__":
    args = parser.parse_args()
    run_server(args)
