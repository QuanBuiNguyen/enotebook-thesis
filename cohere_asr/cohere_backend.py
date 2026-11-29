"""
Cohere Transcribe Backend
Using CohereLabs/cohere-transcribe-03-2026
"""

import os
import logging
from typing import List, Optional, Union, Dict, Tuple
from pathlib import Path

import torch
import numpy as np

# Use shared logger from utils
import sys
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from utils.logger import log_message

# Import VAD for chunking
from cohere_asr.vad_utils import VAD_DEFAULT_THRESHOLD, SileroVAD, VADUnavailableError

# Languages supported by the Cohere processor (from processor error message)
SUPPORTED_LANGUAGES = {
    "ar", "de", "el", "en", "es", "fr", "it", "ja", "ko", "nl", "pl", "pt", "vi", "zh",
}


def _resolve_language(lang: Optional[str], default: str) -> str:
    """Map 'auto'/None/unknown language to a concrete supported code.

    The Cohere processor rejects 'auto' with an exception, which previously
    caused every chunk's preprocessing to fail (chunks silently skipped).
    """
    if not lang or lang.strip().lower() == "auto":
        return default
    if lang in SUPPORTED_LANGUAGES:
        return lang
    log_message(
        f"Unsupported language '{lang}' - falling back to '{default}'",
        level=logging.WARNING,
    )
    return default

# Audio Enhancement - simple spectral gating
def enhance_audio_spectral_gating(audio: np.ndarray, sample_rate: int = 16000) -> np.ndarray:
    """Simple audio enhancement using spectral gating
    
    Reduces noise by computing spectral median and subtracting.
    Light and fast - suitable for real-time processing.
    
    Args:
        audio: Audio numpy array (1D)
        sample_rate: Sample rate (default 16000)
        
    Returns:
        Enhanced audio
    """
    try:
        import librosa
        
        # Compute STFT
        stft = librosa.stft(audio.astype(np.float32))
        magnitude, phase = np.abs(stft), np.exp(1j * np.angle(stft))
        
        # Compute spectral median (noise profile)
        noise_profile = np.median(magnitude, axis=1, keepdims=True)
        
        # Subtract noise profile
        enhanced_magnitude = np.maximum(magnitude - noise_profile * 1.5, 0)
        
        # Reconstruct
        enhanced_stft = enhanced_magnitude * phase
        enhanced_audio = librosa.istft(enhanced_stft)
        
        # Normalize
        peak = np.max(np.abs(enhanced_audio))
        if peak > 0:
            enhanced_audio = (enhanced_audio / peak) * 0.9
        
        log_message("Audio enhancement: spectral gating applied")
        return enhanced_audio.astype(np.float32)
        
    except Exception as e:
        log_message(f"Audio enhancement failed: {e}")
        return audio

# Audio constants
SAMPLING_RATE = 16000

# Transcription parameters - Improved chunking with overlap
DEFAULT_CHUNK_LENGTH_S = 30.0  # 30s chunks per HuggingFace recommendation
CHUNK_OVERLAP_S = 2.5          # More overlap for context
MIN_CHUNK_DURATION_S = 2.0    # Minimum chunk to transcribe

# Token estimation (unified)
TOKENS_PER_SECOND = 20
MIN_TOKENS = 200
MAX_TOKENS = 1024  # 35s chunks × 20 tok/s ≈ 700; 256 truncated long chunks (missing segments)

# Generation parameters
REPETITION_PENALTY = 1.2

# Deduplication
DEDUP_MIN_OVERLAP_WORDS = 5
DEDUP_MAX_OVERLAP_WORDS = 15

# Ugly output detection
UGLY_OUTPUT_MAX_SPECIAL_CHAR_RATIO = 0.3
UGLY_OUTPUT_MAX_REPEAT_CHARS = 3


class CohereToken:
    """Token with timestamp"""
    def __init__(self, start: float, end: float, text: str, confidence: float = 1.0):
        self.start = start
        self.end = end
        self.text = text
        self.confidence = confidence
        
    def with_offset(self, offset: float):
        return CohereToken(self.start + offset, self.end + offset, self.text, self.confidence)
    
    def __repr__(self):
        return f"CohereToken({self.start:.2f}-{self.end:.2f}: '{self.text}')"


class CohereSegment:
    """Segment with text and timestamps"""
    def __init__(self, text: str, start: float, end: float, words: List[CohereToken] = None):
        self.text = text
        self.start = start
        self.end = end
        self.words = words or []
        
    def __repr__(self):
        return f"CohereSegment({self.start:.2f}-{self.end:.2f}: '{self.text[:50]}...')"


class CohereASR:
    """
    Cohere Transcribe ASR wrapper
    Uses CohereLabs/cohere-transcribe-03-2026
    """

    def __init__(
        self,
        model_name: str = "CohereLabs/cohere-transcribe-03-2026",
        device: Optional[str] = None,
        language: str = "vi",
        hf_token: Optional[str] = None,
    ):
        self.model_name = model_name
        self.language = language
        self.hf_token = hf_token
        
        # Device detection
        if device:
            self.device = device
        elif torch.cuda.is_available():
            self.device = "cuda"
            log_message(f"CUDA: {torch.cuda.get_device_name(0)}")
        else:
            self.device = "cpu"
            log_message("No GPU - running on CPU (slow)")

        self.processor = None
        self.model = None
        self._loaded = False
        
    def load_model(self):
        """Load Cohere model using native transformers API"""
        if self._loaded:
            return self

        log_message(f"Loading Cohere model: {self.model_name}")
        log_message(f"Device: {self.device}")

        try:
            from transformers import AutoProcessor
            from transformers import CohereAsrForConditionalGeneration
        except ImportError as e:
            log_message(f"Failed to import transformers: {e}")
            raise RuntimeError("transformers library not installed. Run: pip install transformers") from e

        try:
            self.processor = AutoProcessor.from_pretrained(
                self.model_name,
                token=self.hf_token,
            )
        except Exception as e:
            log_message(f"Failed to load processor from {self.model_name}: {e}")
            raise RuntimeError(f"Processor loading failed: {str(e)}") from e

        try:
            # Load model WITHOUT trust_remote_code - use native transformers path
            # This supports audio_chunk_index for proper reassembly
            import torch.cuda
            dtype = torch.float16 if torch.cuda.is_available() else torch.float32
            # FlashAttention-2: yêu cầu fp16/bf16 + CUDA >= 11.8 + GPU Turing trở lên
            attn_impl = None
            if torch.cuda.is_available():
                try:
                    import flash_attn  # noqa: F401
                    attn_impl = "flash_attention_2"
                except ImportError:
                    log_message("flash-attn not installed, falling back to eager attention")
            self.model = CohereAsrForConditionalGeneration.from_pretrained(
                self.model_name,
                torch_dtype=dtype,
                attn_implementation=attn_impl,
            )
            self.model.to(self.device)
            self.model.eval()
        except Exception as e:
            log_message(f"Failed to load model from {self.model_name}: {e}")
            raise RuntimeError(f"Model loading failed: {str(e)}") from e

        self._loaded = True
        log_message(f"Cohere model loaded on {self.device}")
        return self
    
    def transcribe(
        self,
        audio: Union[np.ndarray, List[np.ndarray]],
        language: str = None,
        return_timestamps: bool = True,
        chunk_length_s: float = DEFAULT_CHUNK_LENGTH_S,
        punctuation: bool = True,
    ) -> List[CohereSegment]:
        """Transcribe audio using native auto-chunking (processor handles long audio).
        
        This is the recommended method for most use cases.
        """
        if not self._loaded:
            self.load_model()

        lang = _resolve_language(language, self.language)

        if isinstance(audio, np.ndarray):
            audio = [audio]

        results = []
        for audio_input in audio:
            if audio_input.ndim > 1:
                audio_input = audio_input.squeeze()

            duration = len(audio_input) / SAMPLING_RATE
            log_message(f"Audio duration: {duration:.1f}s, shape: {audio_input.shape}", level=logging.DEBUG)
            
            # Let processor handle ALL audio automatically
            # Processor uses max_audio_clip_s=35s and automatically chunks long audio
            # and reassembles via audio_chunk_index
            inputs = self.processor(
                audio_input,
                sampling_rate=SAMPLING_RATE,
                language=lang,
                punctuation=punctuation,
                return_tensors="pt",
            )
            
            # Get chunk index - if audio > 35s, processor will automatically chunk
            # and return audio_chunk_index for reassembly
            audio_chunk_index = inputs.get("audio_chunk_index")
            
            # Log chunking info
            if audio_chunk_index is not None:
                num_chunks = len(set(audio_chunk_index)) if hasattr(audio_chunk_index, '__len__') else 'unknown'
                log_message(f"Processor auto-chunked into {num_chunks} chunks", level=logging.INFO)
            else:
                log_message("Processor did NOT auto-chunk - audio_chunk_index is None", level=logging.WARNING)
            
            inputs = {k: v.to(self.device) if isinstance(v, torch.Tensor) else v
                     for k, v in inputs.items()}
            # Match model dtype: fp16 model needs fp16 inputs
            model_dtype = next(self.model.parameters()).dtype
            inputs = {k: (v.to(model_dtype) if isinstance(v, torch.Tensor) and v.is_floating_point() else v)
                     for k, v in inputs.items()}
            
            with torch.no_grad():
                generated = self.model.generate(
                    **inputs,
                    max_new_tokens=MAX_TOKENS,
                    do_sample=False,
                    repetition_penalty=REPETITION_PENALTY,
                )
            
            # Decode with audio_chunk_index for automatic reassembly
            # This is key: processor will reassemble chunks automatically
            if audio_chunk_index is not None:
                text = self.processor.decode(
                    generated,
                    skip_special_tokens=True,
                    audio_chunk_index=audio_chunk_index,
                    language=lang,
                )[0]
            else:
                # No chunking - direct decode
                text = self.processor.decode(
                    generated,
                    skip_special_tokens=True,
                    language=lang,
                )[0]
            
            if text:
                text = text.strip()
                segment = CohereSegment(text, 0, duration)
                results.append(segment)
            else:
                log_message(
                    f"WARNING: Empty decode for chunk {0:.0f}s-{duration:.0f}s – dropped",
                    level=logging.WARNING,
                )

        return results

    def _transcribe_impl(
        self,
        chunks: List[Tuple[float, float, np.ndarray]],
        language: str,
        punctuation: bool,
        use_word_timestamps: bool = False,
    ) -> List[CohereSegment]:
        """Core transcription loop – shared by all chunking strategies.

        Preprocessing (CPU) is parallelized via ThreadPoolExecutor.
        GPU inference runs sequentially (1 GPU cannot parallelize model.generate()).

        Args:
            chunks: List of (start_time, end_time, audio_array) tuples
            language: Language code
            punctuation: Include punctuation in output
            use_word_timestamps: If True, request word-level timestamps from processor

        Returns:
            List of CohereSegment objects
        """
        if not self._loaded:
            self.load_model()

        if use_word_timestamps:
            log_message("WARNING: Word-level timestamps not supported by Cohere processor", level=logging.WARNING)

        lang = _resolve_language(language, self.language)
        processor_kwargs = {
            "sampling_rate": SAMPLING_RATE,
            "language": lang,
            "punctuation": punctuation,
            "return_tensors": "pt",
        }

        # ── Step 1: Preprocess chunks in parallel (CPU-bound) ──────────────
        from concurrent.futures import ThreadPoolExecutor

        def _preprocess(item):
            start_time, end_time, chunk_audio = item
            try:
                inputs = self.processor(chunk_audio, **processor_kwargs)
                if self._extract_input_values(inputs) is None:
                    return start_time, end_time, None
                return start_time, end_time, inputs
            except Exception as exc:
                log_message(f"Preprocessing error for chunk {start_time:.2f}s: {exc}", level=logging.WARNING)
                return start_time, end_time, None

        max_workers = min(4, len(chunks))
        with ThreadPoolExecutor(max_workers=max_workers) as pool:
            preprocessed = list(pool.map(_preprocess, chunks))

        # ── Step 2: GPU inference sequentially ────────────────────────────
        results = []
        for start_time, end_time, inputs in preprocessed:
            if inputs is None:
                log_message(f"WARNING: No input values for chunk {start_time:.2f}s – skipping", level=logging.WARNING)
                continue

            chunk_duration = end_time - start_time
            max_tokens = self._calculate_max_tokens(self._estimate_tokens(chunk_duration))

            valid_inputs = {
                k: v.to(self.device) if isinstance(v, torch.Tensor) else v
                for k, v in inputs.items()
            }
            model_dtype = next(self.model.parameters()).dtype
            valid_inputs = {k: (v.to(model_dtype) if isinstance(v, torch.Tensor) and v.is_floating_point() else v)
                          for k, v in valid_inputs.items()}

            with torch.no_grad():
                generated = self.model.generate(
                    **valid_inputs,
                    max_new_tokens=max_tokens,
                    do_sample=False,
                    repetition_penalty=REPETITION_PENALTY,
                )

            text = self.processor.decode(
                generated,
                skip_special_tokens=True,
                audio_chunk_index=inputs.get("audio_chunk_index") if not use_word_timestamps else None,
                language=lang,
            )[0].strip()

            if text:
                results.append(CohereSegment(text, start_time, end_time))
            else:
                log_message(
                    f"WARNING: Empty decode for chunk {start_time:.2f}s-{end_time:.2f}s – dropped",
                    level=logging.WARNING,
                )

        return results

    def _estimate_tokens(self, duration: float) -> int:
        """Estimate token count from audio duration."""
        return int(duration * TOKENS_PER_SECOND)

    def _calculate_max_tokens(self, estimated: int) -> int:
        """Clamp estimated tokens to valid range."""
        return min(max(estimated, MIN_TOKENS), MAX_TOKENS)

    def _extract_input_values(self, inputs: Dict) -> Optional[torch.Tensor]:
        """Safely extract input tensor from processor output."""
        for key in ['input_values', 'input_features', 'audio']:
            val = inputs.get(key)
            if val is not None:
                return val
        return None

    def transcribe_vad_chunked(
        self,
        audio: np.ndarray,
        language: str = None,
        punctuation: bool = True,
        chunk_size_s: float = 25.0,
        overlap_s: float = 1.0,
        silence_threshold_s: float = 0.8,
        vad_threshold: float = 0.25,
        use_dedup: bool = False,
        dedup_overlap_s: float = 0.5,
        min_chunk_s: float = 0.0,
        trace_phien: str = None,
    ) -> List[CohereSegment]:
        """Transcribe using VAD-based chunking.
        
        Args:
            use_dedup: If True, deduplicate overlapping text between chunks
            dedup_overlap_s: Overlap duration for deduplication
            vad_threshold: Speech probability threshold for Silero VAD
            min_chunk_s: Khung ngắn hơn mức này sẽ được gộp vào khung kề (0 = tắt)
        """
        if not self._loaded:
            self.load_model()
        
        lang = _resolve_language(language, self.language)
        
        # Get speech timestamps from VAD
        # HỢP ĐỒNG (docs/ke-hoach-sua-asr-2026-10-04.md):
        #   - VAD chạy được, KHÔNG có span  → KHÔNG giải mã, trả rỗng (trước đây tạo span phủ cả tệp
        #     rồi giải mã ⇒ 116 từ bịa/phút trên file im lặng, đo 2026-10-03).
        #   - VAD không khả dụng / ném lỗi → VADUnavailableError, KHÔNG âm thầm giải mã.
        log_message("Running VAD for speech detection...")
        vad = SileroVAD(threshold=vad_threshold)
        speech_timestamps = vad.detect(audio)  # ném VADUnavailableError nếu VAD hỏng
        if not speech_timestamps:
            log_message(
                "VAD found no speech in this audio - returning empty result WITHOUT decoding"
            )
            return []
        
        # Build chunks from speech segments (with dedup overlap if enabled)
        chunk_overlap = overlap_s + dedup_overlap_s if use_dedup else overlap_s
        chunks = self._build_chunks_from_vad(
            audio, 
            speech_timestamps,
            chunk_size_s=chunk_size_s,
            overlap_s=chunk_overlap,
            silence_threshold_s=silence_threshold_s,
            min_chunk_s=min_chunk_s,
            prob_fn=getattr(vad, "speech_prob_series", None),
        )
        
        log_message(f"VAD detected {len(speech_timestamps)} speech segments, built {len(chunks)} chunks")

        # ── Ghi vết đường TỆP (bản vá 3 mở rộng, 2026-10-04): span VAD + vùng audio THỰC SỰ được giải mã
        # + cấu hình hiệu lực. Cần để trả lời "vì sao mất/không mất chữ" thay vì suy đoán.
        try:
            from . import realtime_trace as _trace
            if _trace.mo():
                _trace.ghi(
                    "0_vad_truoc_asr", phien=trace_phien,
                    them={
                        "giay_audio": round(len(audio) / 16000.0, 3),
                        "vad_threshold": vad_threshold,
                        "chunk_size_s": chunk_size_s,
                        "overlap_s": overlap_s,
                        "min_chunk_s": min_chunk_s,
                        "silence_threshold_s": silence_threshold_s,
                        "use_dedup": use_dedup,
                        "so_span": len(speech_timestamps),
                        "span": [[round(s["start"] / 16000.0, 3), round(s["end"] / 16000.0, 3)]
                                 for s in speech_timestamps],
                        "so_khung": len(chunks),
                        "khung": [[round(c.start_time, 3), round(c.end_time, 3)] for c in chunks],
                    },
                )
        except Exception:
            pass
        
        # Use shared transcription engine
        segments = self._transcribe_impl(chunks, lang, punctuation, use_word_timestamps=False)
        
        # Apply deduplication if enabled
        if use_dedup and dedup_overlap_s > 0 and len(segments) > 1:
            log_message(f"Applying deduplication with {dedup_overlap_s}s overlap...")
            segments = self._deduplicate_segments(segments, dedup_overlap_s=dedup_overlap_s)
        
        return segments

    def co_phat_hien_tieng_noi(
        self, audio: np.ndarray, vad_threshold: Optional[float] = None
    ) -> bool:
        """Cổng bảo vệ "không có tiếng nói", dùng ĐỘC LẬP với việc chia khung VAD.

        Vì sao tách riêng: khi `use_vad=false` đường tệp vẫn cần chặn giải mã audio không lời (đo
        2026-10-03: file im lặng sinh 116 từ bịa/phút). Cổng này chỉ HỎI, không chia khung.

        Trả True nếu VAD thấy tiếng nói, False nếu VAD chạy được mà không thấy span nào.
        VAD không khả dụng ⇒ VADUnavailableError (người gọi tự quyết: lỗi, hay bỏ qua cổng khi
        người dùng đã chủ động tắt VAD).
        """
        if not self._loaded:
            self.load_model()
        vad = SileroVAD(
            threshold=vad_threshold if vad_threshold is not None else VAD_DEFAULT_THRESHOLD
        )
        return len(vad.detect(audio)) > 0
    
    def _deduplicate_segments(
        self,
        segments: List['CohereSegment'],
        dedup_overlap_s: float = 0.5,
    ) -> List['CohereSegment']:
        """Deduplicate overlapping text between consecutive segments.
        
        Compares n-grams at chunk boundaries and removes duplicates.
        """
        if len(segments) <= 1:
            return segments
        
        import re
        deduped = [segments[0]]
        
        for i in range(1, len(segments)):
            current = segments[i]
            previous = deduped[-1]
            
            # Get text from previous and current
            prev_text = previous.text.strip()
            curr_text = current.text.strip()
            
            # Find overlapping n-grams (5-10 words)
            prev_words = prev_text.split()
            curr_words = curr_text.split()
            
            min_overlap = min(DEDUP_MIN_OVERLAP_WORDS, len(prev_words), len(curr_words))
            max_overlap = min(DEDUP_MAX_OVERLAP_WORDS, len(prev_words), len(curr_words))
            
            overlap_found = False
            for n in range(max_overlap, min_overlap - 1, -1):
                prev_ngram = ' '.join(prev_words[-n:])
                curr_ngram = ' '.join(curr_words[:n])
                
                if prev_ngram and curr_ngram and prev_ngram == curr_ngram:
                    # Found overlap - adjust previous segment end and current text
                    overlap_words = prev_words[-n:]
                    deduped[-1] = CohereSegment(
                        previous.text,
                        previous.start,
                        current.start,  # End at start of next segment
                    )
                    # Remove overlapped words from current
                    new_curr_text = ' '.join(curr_words[n:])
                    current = CohereSegment(new_curr_text, current.start, current.end)
                    overlap_found = True
                    break
            
            if not overlap_found:
                # No overlap found - adjust previous end timestamp
                deduped[-1] = CohereSegment(
                    previous.text,
                    previous.start,
                    current.start,
                )
            
            deduped.append(current)
        
        log_message(f"Deduplicated {len(segments)} -> {len(deduped)} segments")
        return deduped
    
    def _build_chunks_from_vad(
        self,
        audio: np.ndarray,
        speech_timestamps: List[Dict],
        chunk_size_s: float = 25.0,
        overlap_s: float = 1.0,
        silence_threshold_s: float = 0.8,
        min_chunk_s: float = 0.0,
        prob_fn=None,
    ) -> List[Tuple[float, float, np.ndarray]]:
        """Build chunks from VAD speech timestamps
        
        Fixed: Check BEFORE extending chunk, not after.
        """
        if not speech_timestamps:
            return []
        
        chunks = []
        chunk_start_time = None
        chunk_end_time = None
        
        for i, seg in enumerate(speech_timestamps):
            # FIXED: Silero VAD returns samples, not milliseconds
            seg_start = seg['start'] / SAMPLING_RATE
            seg_end = seg['end'] / SAMPLING_RATE

            # Initialize first chunk
            if chunk_start_time is None:
                chunk_start_time = seg_start
                chunk_end_time = seg_end
                continue

            # Calculate gap to previous segment
            gap = seg_start - chunk_end_time

            # Calculate potential duration if we EXTEND current chunk to seg_end
            potential_duration = seg_end - chunk_start_time

            # Decision: split if gap > threshold OR would exceed chunk size
            split = gap > silence_threshold_s or potential_duration >= chunk_size_s

            if split:
                # Save current chunk BEFORE extending
                start_idx = int(chunk_start_time * SAMPLING_RATE)
                end_idx = int(chunk_end_time * SAMPLING_RATE)
                if end_idx > start_idx:
                    chunk_audio = audio[start_idx:end_idx]
                    chunks.append((chunk_start_time, chunk_end_time, chunk_audio))

                # Start new chunk at seg_start
                chunk_start_time = seg_start
            
            # Always extend chunk end to current seg end
            chunk_end_time = seg_end
        
        # Save last chunk
        if chunk_start_time is not None and chunk_end_time > chunk_start_time:
            start_idx = int(chunk_start_time * SAMPLING_RATE)
            end_idx = int(chunk_end_time * SAMPLING_RATE)
            if end_idx > start_idx:
                chunk_audio = audio[start_idx:end_idx]
                chunks.append((chunk_start_time, chunk_end_time, chunk_audio))
                log_message(f"Saved last chunk: {chunk_start_time:.1f}s - {chunk_end_time:.1f}s ({chunk_end_time-chunk_start_time:.1f}s)")
        
        # D3 (2026-11-29): một vùng tiếng nói VAD dài hơn `chunk_size_s` trước đây thành nguyên một khung
        # (đo: id15 trên A01, khung tới 35,9 s, mô hình bỏ trọn câu). Cắt nó thành các khung ≤ chunk_size_s.
        chunks = self._split_long_chunks(
            audio, chunks, chunk_size_s=chunk_size_s, min_chunk_s=min_chunk_s, prob_fn=prob_fn
        )

        # Gộp khung quá ngắn vào khung kề: khung ngắn không đủ ngữ cảnh để mô hình nhận
        # đúng, và `min_chunk_size` từ ứng dụng trước đây không được truyền tới đây.
        chunks = self._merge_short_chunks(
            audio, chunks, min_chunk_s=min_chunk_s, max_chunk_s=chunk_size_s
        )

        log_message(f"Built {len(chunks)} chunks from VAD (target max {chunk_size_s}s)")
        return chunks

    def _split_long_chunks(
        self,
        audio: np.ndarray,
        chunks: List[Tuple[float, float, np.ndarray]],
        chunk_size_s: float,
        min_chunk_s: float = 0.0,
        prob_fn=None,
    ) -> List[Tuple[float, float, np.ndarray]]:
        """Cắt khung dài hơn `chunk_size_s` thành các khung ≤ `chunk_size_s`.

        Điểm cắt = khung 512 mẫu có xác suất tiếng nói THẤP NHẤT (theo `prob_fn`, chuỗi xác suất Silero
        của đoạn) trong cửa sổ cho phép. Cửa sổ chọn sao cho: mảnh đầu ≤ chunk_size_s, phần còn lại vẫn
        chia được thành n−1 mảnh ≤ chunk_size_s (n = ceil(L / chunk_size_s)), và mỗi mảnh ≥ min(min_chunk_s, L/n)
        để bước gộp khung ngắn phía sau không dán lại. Không có `prob_fn` (hoặc lỗi) ⇒ cắt ở mép phải cửa sổ.
        """
        import math

        if chunk_size_s <= 0 or not chunks:
            return chunks
        frame_s = 512 / SAMPLING_RATE
        spans: List[Tuple[float, float]] = []
        n_cut = 0
        for start, end, _ in chunks:
            if end - start <= chunk_size_s:
                spans.append((start, end))
                continue
            probs = None
            if prob_fn is not None:
                try:
                    probs = np.asarray(
                        prob_fn(audio[int(start * SAMPLING_RATE):int(end * SAMPLING_RATE)]), dtype=np.float64
                    )
                except Exception as e:  # VAD lỗi: vẫn cắt, chỉ mất tiêu chí "điểm lặng nhất"
                    log_message(f"_split_long_chunks: không lấy được xác suất tiếng nói ({e}); cắt theo độ dài")
                    probs = None
            s = start
            while end - s > chunk_size_s:
                length = end - s
                n = math.ceil(length / chunk_size_s)
                min_piece = min(min_chunk_s, length / n) if min_chunk_s > 0 else 0.0
                lo = s + max(length - (n - 1) * chunk_size_s, min_piece)
                hi = s + min(chunk_size_s, length - (n - 1) * min_piece)
                cut = hi
                if probs is not None and len(probs):
                    i0 = max(int(math.ceil((lo - start) / frame_s)), 0)
                    i1 = min(int((hi - start) / frame_s) - 1, len(probs) - 1)
                    if i1 >= i0:
                        k = i0 + int(np.argmin(probs[i0:i1 + 1]))
                        cut = min(max(start + (k + 0.5) * frame_s, lo), hi)
                spans.append((s, cut))
                s = cut
                n_cut += 1
            spans.append((s, end))
        if n_cut:
            log_message(f"Split chunks longer than {chunk_size_s}s at lowest speech prob: {n_cut} cut(s)")
        return [
            (a, b, audio[int(a * SAMPLING_RATE):int(b * SAMPLING_RATE)])
            for a, b in spans
            if int(b * SAMPLING_RATE) > int(a * SAMPLING_RATE)
        ]

    def _merge_short_chunks(
        self,
        audio: np.ndarray,
        chunks: List[Tuple[float, float, np.ndarray]],
        min_chunk_s: float = 0.0,
        max_chunk_s: float = 0.0,
    ) -> List[Tuple[float, float, np.ndarray]]:
        """Gộp khung ngắn hơn `min_chunk_s` vào khung kề nó.

        Quy tắc: khung ngắn nuốt khung KẾ TIẾP cho tới khi đủ `min_chunk_s`, nhưng dừng
        nếu vượt quá `max_chunk_s * 1.5` (giữ kỷ luật kích thước khung đã chọn theo thực
        nghiệm). Khung ngắn cuối cùng không còn gì để nuốt thì gộp LÙI vào khung trước.
        """
        if min_chunk_s <= 0 or len(chunks) < 2:
            return chunks

        cap = max_chunk_s * 1.5 if max_chunk_s > 0 else float("inf")
        merged: List[Tuple[float, float]] = []
        i = 0
        while i < len(chunks):
            start, end = chunks[i][0], chunks[i][1]
            while (end - start) < min_chunk_s and i + 1 < len(chunks):
                next_end = chunks[i + 1][1]
                if (next_end - start) > cap:
                    break
                i += 1
                end = next_end
            merged.append((start, end))
            i += 1

        # Khung cuối vẫn quá ngắn (không còn khung sau để nuốt) ⇒ gộp lùi vào khung trước,
        # NHƯNG chỉ khi khung gộp không vượt `cap` như vòng gộp xuôi. Trước đây bước này không kiểm
        # trần ⇒ hai câu cách nhau 25 s thành một khung 28 s chứa 25 s im lặng và mất trọn một câu
        # (lỗi D1, đo 2026-11-29 trên fixture C03).
        if (len(merged) >= 2 and (merged[-1][1] - merged[-1][0]) < min_chunk_s
                and (merged[-1][1] - merged[-2][0]) <= cap):
            merged[-2] = (merged[-2][0], merged[-1][1])
            merged.pop()

        out: List[Tuple[float, float, np.ndarray]] = []
        for start, end in merged:
            start_idx = int(start * SAMPLING_RATE)
            end_idx = int(end * SAMPLING_RATE)
            if end_idx > start_idx:
                out.append((start, end, audio[start_idx:end_idx]))

        if len(out) != len(chunks):
            log_message(
                f"Merged chunks shorter than {min_chunk_s}s: {len(chunks)} -> {len(out)}"
            )
        return out



    def transcribe_with_word_timestamps(
        self,
        audio: np.ndarray,
        language: str = "vi",
        chunk_length_s: float = DEFAULT_CHUNK_LENGTH_S,
        punctuation: bool = True,
    ) -> List[CohereSegment]:
        """Transcribe with word-level timestamps (supports chunking for long audio).

        Note: Cohere processor does not support word-level timestamps.
        This method uses fixed-length chunking and returns segment timestamps only.

        Uses fixed-length chunking with no overlap.
        """
        if not self._loaded:
            self.load_model()

        if audio.ndim > 1:
            audio = audio.squeeze()

        # Build fixed-length chunks (no overlap for word timestamps)
        chunks = self._build_fixed_chunks(audio, chunk_length_s, overlap_s=0)

        # Cohere processor doesn't support word timestamps - use segment timestamps only
        return self._transcribe_impl(chunks, language, punctuation, use_word_timestamps=False)

    def _build_fixed_chunks(
        self,
        audio: np.ndarray,
        chunk_length_s: float,
        overlap_s: float = 0.0,
    ) -> List[Tuple[float, float, np.ndarray]]:
        """Build fixed-length chunks with optional overlap."""
        chunk_size = int(chunk_length_s * SAMPLING_RATE)
        step_size = chunk_size - int(overlap_s * SAMPLING_RATE)
        total_len = len(audio)
        
        chunks = []
        for start_idx in range(0, total_len, step_size):
            end_idx = min(start_idx + chunk_size, total_len)
            if end_idx <= start_idx:
                continue
            chunk = audio[start_idx:end_idx]
            start_time = start_idx / SAMPLING_RATE
            end_time = end_idx / SAMPLING_RATE
            chunks.append((start_time, end_time, chunk))
        
        log_message(f"Built {len(chunks)} fixed chunks ({chunk_length_s}s each, {overlap_s}s overlap)", level=logging.DEBUG)
        return chunks
    
    def ts_words(self, segments: List[CohereSegment]) -> List[CohereToken]:
        """Extract word tokens"""
        tokens = []
        for seg in segments:
            tokens.extend(seg.words)
        return tokens
    
    def segments_end_ts(self, segments: List[CohereSegment]) -> List[float]:
        """Get segment end timestamps"""
        return [seg.end for seg in segments]


def backend_factory(args) -> CohereASR:
    """Create and load CohereASR from args"""
    model_name = getattr(args, 'model', 'CohereLabs/cohere-transcribe-03-2026')
    language = getattr(args, 'language', 'vi')
    device = getattr(args, 'device', None)
    hf_token = getattr(args, 'hf_token', None)
    if isinstance(hf_token, str) and hf_token.strip() == "":
        hf_token = None

    if torch.cuda.is_available():
        log_message(f"GPU: {torch.cuda.get_device_name(0)}")
    else:
        log_message("CPU mode")

    asr = CohereASR(
        model_name=model_name,
        language=language,
        device=device,
        hf_token=hf_token,
    )
    asr.load_model()

    return asr
