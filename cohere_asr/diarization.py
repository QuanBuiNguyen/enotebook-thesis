"""
PyAnnote Diarization Integration
Speaker diarization using pyannote.audio
"""

import logging
import os
import sys

_TORCH_AVAILABLE = False
try:
    import torch
    _TORCH_AVAILABLE = True
except ImportError:
    torch = None
    logger = logging.getLogger(__name__)
    logger.warning("torch not available - diarization will be disabled")

import numpy as np
import warnings
from typing import List, Dict, Optional
from dataclasses import dataclass

# Backward compat shim: `use_auth_token` removed in huggingface_hub>=1.0, translate to `token`.
try:
    import huggingface_hub
    _orig_download = huggingface_hub.hf_hub_download
    if 'use_auth_token' not in _orig_download.__code__.co_varnames:
        def _compat_download(*args, **kwargs):
            if 'use_auth_token' in kwargs:
                kwargs['token'] = kwargs.pop('use_auth_token')
            return _orig_download(*args, **kwargs)
        huggingface_hub.hf_hub_download = _compat_download
except Exception:
    pass

# Suppress torchcodec warnings (message starts with a newline in pyannote.audio core/io.py)
warnings.filterwarnings("ignore", message=r"\ntorchcodec is not installed correctly")
warnings.filterwarnings("ignore", message="std\\(\\): degrees of freedom is <= 0")
# pyannote 4.x ignores return_embeddings kwarg (embeddings come via DiarizeOutput)
warnings.filterwarnings("ignore", message="Ignoring unexpected keyword arguments")


logger = logging.getLogger(__name__)

DEFAULT_PYANNOTE_MODEL = "pyannote/speaker-diarization-community-1"
FALLBACK_PYANNOTE_MODEL = "pyannote/speaker-diarization-3.1"


@dataclass
class SpeakerSegment:
    """Speaker segment with timing"""
    start: float
    end: float
    speaker: str
    
    def __repr__(self):
        return f"SpeakerSegment({self.start:.1f}-{self.end:.1f}s: {self.speaker})"


class DiarizationProcessor:
    """
    PyAnnote speaker diarization processor
    
    Runs periodically on audio buffer to provide speaker labels
    """
    
    def __init__(
        self,
        hf_token: str,
        device: Optional[str] = None,
        min_speakers: int = None,
        max_speakers: int = None,
        model_name: Optional[str] = None,
        fallback_model_name: Optional[str] = FALLBACK_PYANNOTE_MODEL,
    ):
        self.hf_token = hf_token
        self.model_name = model_name or os.getenv("PYANNOTE_MODEL", DEFAULT_PYANNOTE_MODEL)
        self.fallback_model_name = fallback_model_name or os.getenv("PYANNOTE_FALLBACK_MODEL", FALLBACK_PYANNOTE_MODEL)
        
        # Device
        if device:
            self.device = device
        elif _TORCH_AVAILABLE and torch.cuda.is_available():
            self.device = "cuda"
        else:
            self.device = "cpu"
            
        self.min_speakers = min_speakers
        self.max_speakers = max_speakers
        
        self.pipeline = None
        self._loaded = False
        self.loaded_model_name = None
        
    def load_model(self):
        """Load PyAnnote diarization pipeline"""
        if self._loaded:
            return self

        logger.info("Loading PyAnnote diarization pipeline...")

        try:
            from pyannote.audio import Pipeline

            errors = []
            for candidate in self._model_candidates():
                try:
                    self.pipeline = self._load_pipeline(Pipeline, candidate)
                    self.loaded_model_name = candidate
                    logger.info("Loaded PyAnnote model: %s", candidate)
                    break
                except Exception as exc:
                    errors.append(f"{candidate}: {exc}")
                    logger.warning("Failed to load PyAnnote model %s: %s", candidate, exc)

            if self.pipeline is None:
                raise RuntimeError("; ".join(errors) if errors else "no PyAnnote model candidate configured")

            # Move to device
            if self.device == "cuda":
                self.pipeline = self.pipeline.to(torch.device(self.device))

            self._loaded = True
            logger.info("PyAnnote diarization loaded on %s", self.device)

        except Exception as e:
            logger.error(f"Failed to load PyAnnote: {e}")
            self.pipeline = None

        return self

    def _model_candidates(self) -> List[str]:
        """Return preferred PyAnnote model ids, preserving a stable 3.1 fallback."""
        candidates = []
        for name in [self.model_name, self.fallback_model_name]:
            if name and name not in candidates:
                candidates.append(name)
        return candidates

    def _load_pipeline(self, pipeline_cls, model_name: str):
        """Load a pipeline across pyannote.audio API variants."""
        if not self.hf_token:
            return pipeline_cls.from_pretrained(model_name)
        for kwarg in ("hub", "use_auth_token", "token"):
            try:
                return pipeline_cls.from_pretrained(model_name, **{kwarg: self.hf_token})
            except TypeError:
                continue
        return pipeline_cls.from_pretrained(model_name, token=self.hf_token)
    
    def __call__(self, audio, sample_rate: int = 16000, return_embeddings: bool = False):
        """
        Process audio and return speaker segments

        Args:
            audio: Audio numpy array (1D) or preloaded dict {"waveform": tensor, "sample_rate": int}
            sample_rate: Sample rate (default: 16000, ignored if audio is dict)

        Returns:
            List of SpeakerSegment, or (segments, embeddings) when return_embeddings=True
        """
        if not self._loaded:
            self.load_model()

        if self.pipeline is None:
            return []

        # Handle preloaded audio dict (bypass torchcodec)
        if isinstance(audio, dict) and "waveform" in audio:
            waveform = audio["waveform"]
            sample_rate = audio["sample_rate"]

            # Ensure waveform is on correct device
            if self.device == "cuda" and waveform.device != torch.device("cuda"):
                waveform = waveform.to(self.device)
            elif self.device == "cpu" and waveform.device != torch.device("cpu"):
                waveform = waveform.to("cpu")

        else:
            # Legacy: numpy array input
            # Prepare waveform
            if isinstance(audio, np.ndarray):
                if audio.ndim > 1:
                    audio = audio.squeeze()

                # Skip diarization for very short audio (< 1 second)
                duration = len(audio) / sample_rate
                if duration < 1.0:
                    logger.debug(f"Audio too short for diarization: {duration:.1f}s")
                    return ([], {}) if return_embeddings else []

                waveform = torch.from_numpy(audio).float().unsqueeze(0)

                if self.device == "cuda":
                    waveform = waveform.to(self.device)
            else:
                logger.error(f"Unsupported audio format: {type(audio)}")
                return ([], {}) if return_embeddings else []

        # Run diarization
        try:
            pipeline_input = {
                "waveform": waveform,
                "sample_rate": sample_rate,
            }
            pipeline_kwargs = {}
            # Only constrain when the caller explicitly asks; otherwise let
            # pyannote auto-detect. Forcing min_speakers=2 makes monologues
            # (or fast turn-taking that clusters into one segment) invent a
            # phantom second speaker, which is the #1 reported symptom.
            # A relaxed upper bound simply caps clustering work; it does not
            # force extra speakers.
            if self.min_speakers:
                pipeline_kwargs["min_speakers"] = self.min_speakers
            if self.max_speakers:
                pipeline_kwargs["max_speakers"] = self.max_speakers
            embeddings = None
            if return_embeddings:
                try:
                    pipeline_output = self.pipeline(
                        pipeline_input,
                        return_embeddings=True,
                        **pipeline_kwargs,
                    )
                    if isinstance(pipeline_output, tuple) and len(pipeline_output) == 2:
                        diarization, embeddings = pipeline_output
                    else:
                        # pyannote >= 4: DiarizeOutput; embeddings via attribute
                        diarization = pipeline_output
                        embeddings = getattr(pipeline_output, "speaker_embeddings", None)
                except TypeError:
                    logger.warning("PyAnnote pipeline does not support return_embeddings=True; continuing without embeddings")
                    diarization = self.pipeline(pipeline_input, **pipeline_kwargs)
            else:
                diarization = self.pipeline(pipeline_input, **pipeline_kwargs)

            # Extract segments - handle different pyannote versions
            segments = []
            try:
                # Community-1 exposes exclusive_speaker_diarization (one active
                # speaker per instant, aligned with transcript timestamps).
                # It produces stable SPEAKER_XX labels across runs, which the
                # real-time pipeline relies on.
                if "community-1" in self.loaded_model_name:
                    annotation = getattr(diarization, "exclusive_speaker_diarization", None)
                else:
                    annotation = getattr(diarization, "speaker_diarization", None)
                
                if annotation is None:
                    annotation = diarization
            except AttributeError:
                # Fall back to old API
                annotation = diarization

            for turn, _, speaker in annotation.itertracks(yield_label=True):
                segments.append(SpeakerSegment(
                    start=turn.start,
                    end=turn.end,
                    speaker=speaker,
                ))

            if return_embeddings:
                return segments, self._format_embeddings(embeddings, annotation)
            return segments

        except Exception as e:
            logger.error(f"Diarization error: {e}")
            return ([], {}) if return_embeddings else []

    def _format_embeddings(self, embeddings, annotation) -> Dict[str, List[float]]:
        """Convert pyannote embedding outputs to JSON-safe speaker->vector map."""
        if embeddings is None:
            return {}

        formatted: Dict[str, List[float]] = {}

        def normalize_label(label):
            label = str(label)
            if label.startswith("speaker_"):
                label = label.replace("speaker_", "", 1)
            return label

        def to_list(value):
            if _TORCH_AVAILABLE and isinstance(value, torch.Tensor):
                value = value.detach().cpu().numpy()
            if isinstance(value, np.ndarray):
                value = value.astype(float).reshape(-1).tolist()
            elif isinstance(value, (list, tuple)):
                value = np.asarray(value, dtype=float).reshape(-1).tolist()
            else:
                return None
            return value if len(value) > 0 else None

        if isinstance(embeddings, dict):
            for speaker, embedding in embeddings.items():
                vector = to_list(embedding)
                if vector:
                    formatted[normalize_label(speaker)] = vector
            return formatted

        try:
            labels = list(annotation.labels())
        except Exception:
            labels = []

        for i, speaker in enumerate(labels):
            embedding = None
            if isinstance(embeddings, (list, tuple)) and i < len(embeddings):
                embedding = embeddings[i]
            elif isinstance(embeddings, np.ndarray) and i < embeddings.shape[0]:
                embedding = embeddings[i]
            elif _TORCH_AVAILABLE and isinstance(embeddings, torch.Tensor) and i < embeddings.shape[0]:
                embedding = embeddings[i]

            vector = to_list(embedding)
            if vector:
                formatted[normalize_label(speaker)] = vector

        return formatted
    
    def process_buffer_periodic(
        self,
        audio_buffer: List[np.ndarray],
        sample_rate: int = 16000,
        overlap_seconds: float = 4.0,
    ) -> List[SpeakerSegment]:
        """
        Process audio buffer periodically with overlap
        
        Keeps last overlap_seconds to maintain context
        """
        if not audio_buffer:
            return []
            
        # Concatenate buffer
        audio = np.concatenate(audio_buffer)
        
        # Get speaker segments
        segments = self(audio, sample_rate)
        
        return segments
    
    def merge_adjacent_segments(
        self,
        segments: List[SpeakerSegment],
        gap_threshold: float = 0.5,
    ) -> List[SpeakerSegment]:
        """Merge adjacent segments from same speaker"""
        if not segments:
            return []
            
        merged = []
        current = segments[0]
        
        for seg in segments[1:]:
            # Same speaker and close in time
            if seg.speaker == current.speaker and seg.start - current.end < gap_threshold:
                current = SpeakerSegment(current.start, seg.end, current.speaker)
            else:
                merged.append(current)
                current = seg
                
        merged.append(current)
        
        return merged


def create_diarization_processor(args) -> Optional[DiarizationProcessor]:
    """Create processor from args"""
    if not getattr(args, 'use_diarization', False):
        return None

    hf_token = getattr(args, 'hf_token', None)
    if not hf_token:
        logger.warning("HF_TOKEN required for diarization")
        return None

    device = getattr(args, 'device', None)

    return DiarizationProcessor(
        hf_token=hf_token,
        device=device,
        min_speakers=getattr(args, 'min_speakers', None),
        max_speakers=getattr(args, 'max_speakers', None),
        model_name=getattr(args, 'diarization_model', None),
    )
