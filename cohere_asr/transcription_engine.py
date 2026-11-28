
"""
Transcription Engine - Core abstraction for batch and streaming transcription

Extracted from cohere_backend.py to enable reuse across file and real-time processing.
"""

import logging
from abc import ABC, abstractmethod
from typing import List, Tuple, Optional
from dataclasses import dataclass
import numpy as np

logger = logging.getLogger(__name__)


@dataclass
class TranscriptionSegment:
    """Unified segment representation"""
    text: str
    start: float
    end: float
    confidence: float = 1.0
    
    def __repr__(self):
        return f"Segment({self.start:.2f}-{self.end:.2f}: '{self.text[:30]}...')"


@dataclass
class TranscriptionChunk:
    """Audio chunk with metadata"""
    audio: np.ndarray
    start_time: float
    end_time: float
    
    @property
    def duration(self) -> float:
        return self.end_time - self.start_time


class TranscriptionEngine(ABC):
    """
    Abstract base class for transcription engines.
    
    Provides common interface for both batch (file) and streaming (real-time) transcription.
    Implementations handle model-specific details.
    """
    
    @abstractmethod
    def transcribe_chunks(
        self,
        chunks: List[TranscriptionChunk],
        language: str,
        punctuation: bool = True
    ) -> List[TranscriptionSegment]:
        """
        Transcribe a list of audio chunks.
        
        Args:
            chunks: List of audio chunks with timestamps
            language: Language code (e.g., 'vi', 'en')
            punctuation: Whether to include punctuation
            
        Returns:
            List of transcription segments with timestamps
        """
        pass
    
    @abstractmethod
    def estimate_tokens(self, duration: float) -> int:
        """
        Estimate token count from audio duration.
        
        Args:
            duration: Audio duration in seconds
            
        Returns:
            Estimated token count
        """
        pass
    
    def validate_output(self, text: str) -> bool:
        """
        Validate transcription output quality.
        
        Detects "ugly" output with too many special characters or repetitions.
        
        Args:
            text: Transcription text to validate
            
        Returns:
            True if output is valid, False if suspicious
        """
        if not text or len(text) < 10:
            return False
        
        # Check special character ratio
        special_chars = sum(1 for c in text if not c.isalnum() and not c.isspace())
        special_ratio = special_chars / len(text)
        if special_ratio > 0.3:  # > 30% special chars
            return False
        
        # Check for excessive repetition
        words = text.split()
        if len(words) > 5:
            # Check if same word repeated > 3 times consecutively
            for i in range(len(words) - 3):
                if words[i] == words[i+1] == words[i+2] == words[i+3]:
                    return False
        
        return True
    
    def calculate_max_tokens(self, estimated: int, min_tokens: int = 200, max_tokens: int = 256) -> int:
        """
        Clamp estimated tokens to valid range.
        
        Args:
            estimated: Estimated token count
            min_tokens: Minimum tokens to generate
            max_tokens: Maximum tokens to generate
            
        Returns:
            Clamped token count
        """
        return min(max(estimated, min_tokens), max_tokens)


class CohereTranscriptionEngine(TranscriptionEngine):
    """
    Cohere-specific transcription engine.
    
    Wraps CohereASR for use in both batch and streaming contexts.
    """
    
    def __init__(self, asr_backend):
        """
        Initialize with CohereASR backend.
        
        Args:
            asr_backend: Instance of CohereASR
        """
        self.asr = asr_backend
        self.tokens_per_second = 20  # Cohere model estimate
    
    def transcribe_chunks(
        self,
        chunks: List[TranscriptionChunk],
        language: str,
        punctuation: bool = True
    ) -> List[TranscriptionSegment]:
        """
        Transcribe chunks using Cohere backend.
        
        Delegates to CohereASR._transcribe_impl() for actual transcription.
        """
        # Convert to format expected by CohereASR
        chunk_tuples = [
            (chunk.start_time, chunk.end_time, chunk.audio)
            for chunk in chunks
        ]
        
        # Call existing implementation
        segments = self.asr._transcribe_impl(
            chunk_tuples,
            language,
            punctuation,
            use_word_timestamps=False
        )
        
        # Convert to unified format
        return [
            TranscriptionSegment(
                text=seg.text,
                start=seg.start,
                end=seg.end,
                confidence=1.0
            )
            for seg in segments
        ]
    
    def estimate_tokens(self, duration: float) -> int:
        """Estimate tokens based on Cohere model characteristics."""
        return int(duration * self.tokens_per_second)


class DualModelTranscriptionEngine(TranscriptionEngine):
    """
    Transcription engine that runs both Cohere and Gipformer models in parallel.
    Supports multiple selection strategies:
      - cohere:       Cohere only (no Gipformer)
      - gipformer:    Gipformer only
      - dual_cohere:  Both, use Cohere output (default)
      - dual_auto:    Both, auto-select best result based on agreement + word count
    """

    def __init__(self, cohere_backend, gipformer_backend, strategy="dual_cohere"):
        self.cohere_backend = cohere_backend
        self.gipformer_backend = gipformer_backend
        self.strategy = strategy
        self.cohere_engine = CohereTranscriptionEngine(cohere_backend)
        self.tokens_per_second = 20
        self._dual_engine = None

    @property
    def dual_engine(self):
        if self._dual_engine is None:
            from .dual_model_engine import DualModelEngine
            self._dual_engine = DualModelEngine(self.cohere_backend, self.gipformer_backend)
        return self._dual_engine

    def transcribe_chunks(
        self,
        chunks: List[TranscriptionChunk],
        language: str,
        punctuation: bool = True,
    ) -> List[TranscriptionSegment]:
        if self.strategy == "cohere":
            return self.cohere_engine.transcribe_chunks(chunks, language, punctuation)

        if self.strategy == "gipformer":
            return self._transcribe_gipformer_only(chunks)

        return self._transcribe_dual(chunks, language, punctuation)

    def _transcribe_gipformer_only(self, chunks: List[TranscriptionChunk]) -> List[TranscriptionSegment]:
        if not chunks:
            return []
        try:
            full_audio = np.concatenate([c.audio for c in chunks])
            text = self.gipformer_backend.transcribe(full_audio).strip()
        except Exception as e:
            logger.error(f"Gipformer transcription failed: {e}")
            return []
        if not text:
            return []
        return [TranscriptionSegment(text=text, start=chunks[0].start_time, end=chunks[-1].end_time)]

    def _transcribe_dual(
        self, chunks: List[TranscriptionChunk], language: str, punctuation: bool
    ) -> List[TranscriptionSegment]:
        import concurrent.futures

        def run_cohere():
            return self.cohere_engine.transcribe_chunks(chunks, language, punctuation)

        def run_gipformer():
            try:
                full_audio = np.concatenate([c.audio for c in chunks])
                return self.gipformer_backend.transcribe(full_audio).strip()
            except Exception as e:
                logger.error(f"Gipformer edge inference failed: {e}")
                return ""

        with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
            cohere_future = pool.submit(run_cohere)
            gipformer_future = pool.submit(run_gipformer)
            segments = cohere_future.result()
            edge_text = gipformer_future.result()

        primary_text = " ".join(s.text for s in segments).strip()
        if not edge_text or not primary_text:
            return segments

        from .dual_model_engine import compute_agreement, _select_dual_auto, STRATEGY_DUAL_COHERE, STRATEGY_DUAL_AUTO

        agreement = compute_agreement(primary_text, edge_text)

        if self.strategy == STRATEGY_DUAL_AUTO and agreement < 0.85:
            final_text, confidence = _select_dual_auto(primary_text, edge_text, agreement)
            if final_text != primary_text:
                logger.info(f"DualModel auto-switched to Gipformer (agreement={agreement:.3f}, {confidence})")
                return [TranscriptionSegment(text=final_text, start=chunks[0].start_time, end=chunks[-1].end_time)]
            else:
                logger.info(f"DualModel kept Cohere (agreement={agreement:.3f}, {confidence})")
        else:
            if agreement < 0.70:
                logger.warning(f"DualModel LOW agreement={agreement:.3f}")
            else:
                logger.info(f"DualModel agreement={agreement:.3f}")

        return segments

    def estimate_tokens(self, duration: float) -> int:
        return self.cohere_engine.estimate_tokens(duration)
