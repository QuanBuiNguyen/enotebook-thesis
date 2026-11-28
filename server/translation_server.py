"""
Offline Translation Server (NLLB-200)

FastAPI service using Meta's NLLB-200-distilled-600M for offline translation.
Supports Lao → Vietnamese, Khmer → Vietnamese, Chinese → Vietnamese.
CPU-only, ~1.2GB model download on first run.

Security:
  - Set SERVICE_TOKEN to require "Authorization: Bearer <token>" on /translate
    and /ocr (used by the Go backend when calling this service).
  - Set ALLOW_ORIGINS (comma-separated) to enable CORS; empty = no CORS
    (browser never talks to this service directly).
"""

import asyncio
import io
import logging
import os
import time
import unicodedata
from contextlib import asynccontextmanager

import torch
import uvicorn
from fastapi import FastAPI, File, Form, HTTPException, Request, UploadFile
from fastapi.responses import JSONResponse
from PIL import Image, ImageOps
from pydantic import BaseModel, Field

try:
    import pytesseract
except ImportError:  # pragma: no cover
    pytesseract = None

logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s [%(levelname)s] %(name)s: %(message)s",
)
logger = logging.getLogger("translation_server")

# ---------------------------------------------------------------------------
# NLLB language code mapping (ISO → FLORES-200 code)
# ---------------------------------------------------------------------------
LANG_CODES = {
    "lo": "lao_Latn",
    "km": "khm_Khmr",
    "zh": "zho_Hans",
    "vi": "vie_Latn",
    "en": "eng_Latn",
    "ja": "jpn_Jpan",
    "th": "tha_Thai",
    "my": "mya_Mymr",
}

MODEL_NAME = os.getenv("MODEL_NAME", "facebook/nllb-200-distilled-600M")
DEVICE = "cuda" if torch.cuda.is_available() and os.getenv("DEVICE", "cpu") != "cpu" else "cpu"
MAX_LENGTH = int(os.getenv("MAX_TRANSLATE_LENGTH", "512"))

# Backend selection: "torch" (default) or "onnx-int8" (dynamic int8 quantized
# ONNX Runtime, ~2-4x faster on CPU; opt-in because quality can vary slightly).
NLLB_BACKEND = os.getenv("NLLB_BACKEND", "torch").strip().lower()

# ---------------------------------------------------------------------------
# Service-to-service auth (Go backend → this service)
# ---------------------------------------------------------------------------
SERVICE_TOKEN = os.getenv("SERVICE_TOKEN", "").strip()


async def _require_service_token(request: Request) -> None:
    if not SERVICE_TOKEN:
        return
    auth = request.headers.get("Authorization", "")
    if auth != f"Bearer {SERVICE_TOKEN}":
        raise HTTPException(status_code=401, detail="invalid service token")


# ---------------------------------------------------------------------------
# Language auto-detection via Unicode script ranges.
# Reliable for scripts with dedicated Unicode blocks; falls back to Latin-script
# heuristics with Vietnamese diacritics checked before plain English.
# ---------------------------------------------------------------------------
_SCRIPT_RANGES = (
    ("\u0e80", "\u0eff", "lo"),    # Lao
    ("\u1780", "\u17ff", "km"),    # Khmer
    ("\u4e00", "\u9fff", "zh"),    # CJK Unified Ideographs
    ("\u3400", "\u4dbf", "zh"),    # CJK Extension A
    ("\u0e00", "\u0e7f", "th"),    # Thai
    ("\u1000", "\u109f", "my"),    # Myanmar
    ("\u3040", "\u30ff", "ja"),    # Hiragana + Katakana
)

_VIETNAMESE_EXTRA = set("ăâêôơưáàảãạấầẩẫậắằẳẵặéèẻẽẹếềểễệíìỉĩịóòỏõọốồổỗộớờởỡợúùủũụứừửữựýỳỷỹỵđ")


def detect_language(text: str) -> str:
    """Return one of LANG_CODES keys based on dominant script."""
    counts = {code: 0 for code in set(LANG_CODES)}
    vi_chars = 0
    latin_chars = 0
    for ch in text:
        if ch.isspace() or unicodedata.category(ch).startswith(("P", "S", "N", "Z")):
            continue
        matched = False
        for lo, hi, code in _SCRIPT_RANGES:
            if lo <= ch <= hi:
                counts[code] += 1
                matched = True
                break
        if matched:
            continue
        lowered = ch.lower()
        if lowered in _VIETNAMESE_EXTRA or lowered == "đ":
            vi_chars += 1
        elif "a" <= lowered <= "z":
            latin_chars += 1

    best_script = max(counts, key=counts.get)
    if counts[best_script] > 0:
        return best_script
    if vi_chars > 0:
        return "vi"
    return "en"


# ---------------------------------------------------------------------------
# OCR configuration (Tesseract)
# ---------------------------------------------------------------------------
# Map app-level source language codes to Tesseract traineddata names.
# "auto" uses a combined set so Tesseract can pick whichever script matches.
OCR_LANGS = {
    "auto": "lao+khm+chi_sim+chi_tra",
    "lo": "lao",
    "km": "khm",
    "zh": "chi_sim+chi_tra",
}
MAX_OCR_BYTES = int(os.getenv("MAX_OCR_BYTES", str(10 * 1024 * 1024)))  # 10MB
OCR_TESSERACT_CMD = os.getenv("OCR_TESSERACT_CMD", "tesseract")


def _ocr_available() -> bool:
    return pytesseract is not None

# ---------------------------------------------------------------------------
# Global model handle (loaded once at startup)
# ---------------------------------------------------------------------------
_model = None
_tokenizer = None
_use_onnx = False
_infer_lock = asyncio.Lock()  # serialize model access; generation is CPU-bound


def _load_torch():
    from transformers import AutoModelForSeq2SeqLM, AutoTokenizer

    tok = AutoTokenizer.from_pretrained(MODEL_NAME, use_fast=True)
    model = AutoModelForSeq2SeqLM.from_pretrained(MODEL_NAME)
    return tok, model.to(DEVICE).eval()


def _onnx_cache_dir() -> str:
    """Persistent cache dir for the quantized model (survives container restarts
    when HF_CACHE_DIR volume is mounted)."""
    return os.path.join(
        os.getenv("HF_HOME", os.path.expanduser("~/.cache/huggingface")),
        "nllb-int8-" + MODEL_NAME.replace("/", "_"),
    )


def _load_onnx_int8():
    """Export NLLB to ONNX, apply dynamic int8 quantization per component.

    Per optimum-onnx docs, Seq2Seq models must be quantized component-by-component
    (encoder / decoder / decoder_with_past) and only dynamic quantization is
    supported. Falls back to torch by raising on any failure.
    """
    import shutil

    from optimum.onnxruntime import ORTModelForSeq2SeqLM, ORTQuantizer
    from optimum.onnxruntime.configuration import AutoQuantizationConfig
    from transformers import AutoTokenizer

    cache_dir = _onnx_cache_dir()
    if os.path.isfile(os.path.join(cache_dir, "encoder_model.onnx")):
        logger.info("Loading cached quantized model from %s", cache_dir)
        tok = AutoTokenizer.from_pretrained(MODEL_NAME, use_fast=True)
        model = ORTModelForSeq2SeqLM.from_pretrained(cache_dir)
        return tok, model

    logger.info("Exporting %s to ONNX (one-time; cached at %s)…", MODEL_NAME, cache_dir)
    ort_model = ORTModelForSeq2SeqLM.from_pretrained(MODEL_NAME, export=True)
    model_dir = ort_model.model_save_dir

    dqconfig = AutoQuantizationConfig.avx512_vnni(is_static=False, per_channel=False)

    tmp_dir = cache_dir + ".tmp"
    shutil.rmtree(tmp_dir, ignore_errors=True)
    os.makedirs(tmp_dir, exist_ok=True)
    components = ("encoder_model.onnx", "decoder_model.onnx", "decoder_with_past_model.onnx")
    for file_name in components:
        quantizer = ORTQuantizer.from_pretrained(model_dir, file_name=file_name)
        quantizer.quantize(save_dir=tmp_dir, quantization_config=dqconfig)
        logger.info("Quantized %s", file_name)

    # ORTModelForSeq2SeqLM loads all *.onnx files in the directory.
    tok = AutoTokenizer.from_pretrained(MODEL_NAME, use_fast=True)
    try:
        model = ORTModelForSeq2SeqLM.from_pretrained(tmp_dir)
    except Exception:
        shutil.rmtree(tmp_dir, ignore_errors=True)
        raise
    # Atomic swap: next restart loads straight from cache.
    shutil.rmtree(cache_dir, ignore_errors=True)
    os.rename(tmp_dir, cache_dir)
    return tok, model


@asynccontextmanager
async def lifespan(app: FastAPI):
    global _model, _tokenizer, _use_onnx
    backend = NLLB_BACKEND if NLLB_BACKEND in ("torch", "onnx-int8") else "torch"
    logger.info("Loading NLLB model: %s (device=%s, backend=%s)", MODEL_NAME, DEVICE, backend)
    t0 = time.time()

    def _load():
        if backend == "onnx-int8":
            try:
                tok, model = _load_onnx_int8()
                return tok, model, True
            except Exception as e:
                logger.error("ONNX int8 load failed (%s). Falling back to torch.", e)
        tok, model = _load_torch()
        return tok, model, False

    _tokenizer, _model, _use_onnx = await asyncio.to_thread(_load)
    logger.info("Model loaded in %.1fs", time.time() - t0)
    yield
    # cleanup
    _model = None
    _tokenizer = None


app = FastAPI(title="Translation Server", version="1.1.0", lifespan=lifespan)

_allow_origins = [o.strip() for o in os.getenv("ALLOW_ORIGINS", "").split(",") if o.strip()]
if _allow_origins:
    from fastapi.middleware.cors import CORSMiddleware

    app.add_middleware(
        CORSMiddleware,
        allow_origins=_allow_origins,
        allow_methods=["POST"],
        allow_headers=["Authorization"],
    )


# ---------------------------------------------------------------------------
# Request / Response schemas
# ---------------------------------------------------------------------------
class TranslateRequest(BaseModel):
    text: str = Field(..., min_length=1, max_length=10000)
    source_lang: str = Field(default="auto", pattern=r"^(auto|lo|km|zh|en|vi|th|my|ja)$")
    target_lang: str = Field(default="vi", pattern=r"^(vi|en|lo|km|zh)$")


class TranslateResponse(BaseModel):
    translated_text: str
    source_lang_detected: str = ""
    model: str = MODEL_NAME
    device: str = DEVICE


class HealthResponse(BaseModel):
    status: str = "ok"
    model: str = MODEL_NAME
    device: str = DEVICE
    backend: str = NLLB_BACKEND
    ready: bool = False


# ---------------------------------------------------------------------------
# Endpoints
# ---------------------------------------------------------------------------
@app.get("/health")
async def health():
    global _model
    return HealthResponse(ready=_model is not None)


def _preprocess_image(image: Image.Image) -> Image.Image:
    image = ImageOps.exif_transpose(image).convert("L")
    if image.width < 800 or image.height < 400:
        scale = max(2.0, 1600 / max(image.width, 1))
        image = image.resize((int(image.width * scale), int(image.height * scale)), Image.LANCZOS)
    return ImageOps.autocontrast(image)


@app.post("/ocr")
async def ocr(request: Request, file: UploadFile = File(...), lang: str = Form("auto")):
    await _require_service_token(request)
    if not _ocr_available():
        return JSONResponse(
            status_code=503,
            content={"error": "OCR chưa được cài đặt trên server (thiếu pytesseract)"},
        )

    data = await file.read()
    if not data:
        return JSONResponse(status_code=400, content={"error": "File rỗng"})
    if len(data) > MAX_OCR_BYTES:
        return JSONResponse(
            status_code=413,
            content={"error": f"File quá lớn (tối đa {MAX_OCR_BYTES // (1024 * 1024)}MB)"},
        )

    tesseract_lang = OCR_LANGS.get(lang)
    if tesseract_lang is None:
        return JSONResponse(
            status_code=400,
            content={"error": f"Ngôn ngữ OCR không hỗ trợ: {lang}"},
        )

    try:
        image = _preprocess_image(Image.open(io.BytesIO(data)))
    except Exception as e:
        logger.error("OCR image decode failed: %s", e)
        return JSONResponse(status_code=400, content={"error": f"Không đọc được ảnh: {e}"})

    def _run_ocr():
        return pytesseract.image_to_string(
            image,
            lang=tesseract_lang,
            config="--psm 6",
            timeout=60,
        )

    try:
        async with _infer_lock:
            text = await asyncio.to_thread(_run_ocr)
    except Exception as e:
        logger.error("OCR failed: %s", e)
        return JSONResponse(
            status_code=500,
            content={"error": f"OCR lỗi: {e}. Kiểm tra tesseract đã cài trên server."},
        )

    detected = lang
    stripped = text.strip()
    if lang == "auto" and stripped:
        detected = detect_language(stripped)
    return {"text": stripped, "lang": detected}


@app.post("/translate", response_model=TranslateResponse)
async def translate(req: TranslateRequest, request: Request):
    global _model, _tokenizer
    await _require_service_token(request)

    if _model is None or _tokenizer is None:
        return JSONResponse(
            status_code=503,
            content={"error": "Model not loaded yet, try again in a few seconds"},
        )

    detected = req.source_lang
    effective = req.source_lang
    if req.source_lang == "auto":
        detected = detect_language(req.text)
        effective = detected if detected in LANG_CODES else "vi"
    src_code = LANG_CODES.get(effective)
    if src_code is None:
        return JSONResponse(
            status_code=400,
            content={"error": f"Unsupported source language: {req.source_lang}"},
        )

    tgt_code = LANG_CODES.get(req.target_lang)
    if tgt_code is None:
        return JSONResponse(
            status_code=400,
            content={"error": f"Unsupported target language: {req.target_lang}"},
        )
    if tgt_code == src_code:
        return JSONResponse(
            status_code=400,
            content={"error": "Ngôn ngữ nguồn và đích trùng nhau"},
        )

    def _run_translate():
        _tokenizer.src_lang = src_code
        inputs = _tokenizer(
            req.text,
            return_tensors="pt",
            padding=True,
            truncation=True,
            max_length=MAX_LENGTH,
        )

        tgt_lang_id = _tokenizer.convert_tokens_to_ids(tgt_code)

        if _use_onnx:
            generated = _model.generate(
                **inputs,
                forced_bos_token_id=tgt_lang_id,
                max_length=MAX_LENGTH,
                num_beams=3,
            )
        else:
            inputs = inputs.to(DEVICE)
            with torch.no_grad():
                generated = _model.generate(
                    **inputs,
                    forced_bos_token_id=tgt_lang_id,
                    max_length=MAX_LENGTH,
                    num_beams=3,
                )
        return _tokenizer.batch_decode(generated, skip_special_tokens=True)[0]

    try:
        async with _infer_lock:
            translated = await asyncio.to_thread(_run_translate)
    except Exception as e:
        logger.error("Translation failed: %s", e)
        return JSONResponse(status_code=500, content={"error": str(e)})

    return TranslateResponse(
        translated_text=translated.strip(),
        source_lang_detected=detected,
    )


# ---------------------------------------------------------------------------
# Entrypoint
# ---------------------------------------------------------------------------
if __name__ == "__main__":
    port = int(os.getenv("PORT", "2002"))
    host = os.getenv("HOST", "127.0.0.1")
    uvicorn.run("translation_server:app", host=host, port=port, log_level="info")
