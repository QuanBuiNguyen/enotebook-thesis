"""
Streaming Diarization - Incremental speaker detection for real-time transcription

Runs diarization periodically on accumulated audio and merges speaker segments.
"""

from typing import List, Dict, Any, Optional, Tuple
from dataclasses import dataclass, field
import numpy as np
import time
import logging

logger = logging.getLogger(__name__)

_TORCH_AVAILABLE = False
try:
    import torch
    _TORCH_AVAILABLE = True
    logger.info("Torch loaded successfully for diarization")
except ImportError as e:
    logger.warning(f"Torch not available: {e}. Using dummy fallback.")
    torch = None

SAMPLING_RATE = 16000

try:
    from .speaker_memory import SpeakerMemory, cosine_similarity, normalize_embedding
except Exception:
    try:
        from speaker_memory import SpeakerMemory, cosine_similarity, normalize_embedding
    except Exception:
        SpeakerMemory = None
        cosine_similarity = None
        normalize_embedding = None


@dataclass
class SpeakerSegment:
    """Speaker segment with timing"""
    speaker_id: int
    start: float
    end: float
    confidence: float = 1.0
    embedding: Optional[List[float]] = field(default=None, repr=False)
    
    def __repr__(self):
        return f"Speaker{self.speaker_id}({self.start:.2f}s-{self.end:.2f}s)"
    
    @property
    def duration(self) -> float:
        return self.end - self.start
    
    def overlaps_with(self, other: 'SpeakerSegment') -> bool:
        """Check if this segment overlaps with another"""
        return not (self.end <= other.start or self.start >= other.end)
    
    def merge_with(self, other: 'SpeakerSegment') -> 'SpeakerSegment':
        """Merge with another segment (same speaker)"""
        if self.speaker_id != other.speaker_id:
            raise ValueError("Cannot merge segments from different speakers")
        
        return SpeakerSegment(
            speaker_id=self.speaker_id,
            start=min(self.start, other.start),
            end=max(self.end, other.end),
            confidence=min(self.confidence, other.confidence),
            embedding=self.embedding or other.embedding,
        )


@dataclass
class DiarizationResult:
    """Result from diarization"""
    segments: List[SpeakerSegment]
    num_speakers: int
    processing_time_ms: float
    
    def __repr__(self):
        return f"Diarization({self.num_speakers} speakers, {len(self.segments)} segments, {self.processing_time_ms:.1f}ms)"


class StreamingDiarization:
    """
    Streaming speaker diarization.
    
    Runs diarization periodically on accumulated audio buffer.
    Maintains speaker history and merges new segments with previous ones.
    """
    
    def __init__(
        self,
        diarization_model,
        interval: float = 8.0,
        min_audio_duration: float = 6.0,
        overlap_duration: float = 4.0,
        min_speakers: int = 0,
        max_speakers: int = 10,
        speaker_memory: Optional[Any] = None,
        enable_speaker_memory: bool = False,
        org_id: int = 0,
        embedding_min_duration: float = 1.5,
        energy_threshold_ratio: float = 0.4,
        min_speech_segment: float = 0.5,
        min_silence_gap: float = 1.0,
    ):
        """Initialize streaming diarization."""
        self.model = diarization_model
        self.interval = interval
        self.min_audio_duration = min_audio_duration
        self.overlap_duration = overlap_duration
        self.min_speakers = min_speakers
        self.max_speakers = max_speakers
        self.speaker_memory = speaker_memory
        self.org_id = org_id
        self.embedding_min_duration = embedding_min_duration
        self.energy_threshold_ratio = energy_threshold_ratio
        self.min_speech_segment = min_speech_segment
        self.min_silence_gap = min_silence_gap
        
        # Adjust parameters for pyannote community-1 model to avoid over-segmentation
        if hasattr(self.model, 'loaded_model_name') and self.model.loaded_model_name and "community-1" in self.model.loaded_model_name:
            self.interval = 15.0  # Increase from 8s to 15s
            self.min_audio_duration = 10.0  # Increase from 5s/6s to 10s
            logger.info(f"Adjusted StreamingDiarization parameters for community-1 model: interval={self.interval}s, min_duration={self.min_audio_duration}s")
        
        self.last_run_time = 0.0
        self.speaker_history: List[SpeakerSegment] = []
        self.audio_offset = 0.0
        self.total_runs = 0
        
        if self.speaker_memory is None and enable_speaker_memory and SpeakerMemory is not None:
            self.speaker_memory = SpeakerMemory()

        logger.info(f"StreamingDiarization initialized: interval={interval}s, min_duration={min_audio_duration}s")
    
    def should_run(self, audio_duration: float, current_time: Optional[float] = None) -> bool:
        """Check if diarization should run."""
        if current_time is None:
            current_time = time.time()
        
        if audio_duration < self.min_audio_duration:
            return False
        
        time_since_last_run = current_time - self.last_run_time
        if time_since_last_run < self.interval:
            return False
        
        return True
    
    def run(
        self,
        audio: np.ndarray,
        audio_start_time: float = 0.0
    ) -> Optional[DiarizationResult]:
        """Run diarization on audio buffer."""
        start_time = time.time()
        
        audio_duration = len(audio) / SAMPLING_RATE
        
        if audio_duration < self.min_audio_duration:
            logger.debug(f"Audio too short for diarization: {audio_duration:.2f}s < {self.min_audio_duration}s")
            return None
        
        try:
            segments = self._run_model(audio, audio_start_time)
            
            if not segments:
                logger.warning("Diarization returned no segments")
                return None
            
            merged_segments = self._merge_with_history(segments)
            
            self.speaker_history = merged_segments
            self.last_run_time = start_time
            self.total_runs += 1
            
            processing_time = (time.time() - start_time) * 1000
            
            num_speakers = len(set(seg.speaker_id for seg in merged_segments))
            
            result = DiarizationResult(
                segments=merged_segments,
                num_speakers=num_speakers,
                processing_time_ms=processing_time
            )
            
            logger.info(f"Diarization completed: {result}")
            
            return result
            
        except Exception as e:
            logger.error(f"Diarization error: {e}", exc_info=True)
            return None
    
    def _run_model(
        self,
        audio: np.ndarray,
        audio_start_time: float
    ) -> List[SpeakerSegment]:
        """Run diarization model on audio."""
        if self.model is not None and callable(self.model):
            segments = self._run_external_model(audio, audio_start_time)
        else:
            segments = self._run_energy_heuristic(audio, audio_start_time)

        self._attach_embeddings(audio, audio_start_time, segments)

        logger.debug(f"Model returned {len(segments)} segments")
        return segments

    def _run_external_model(self, audio: np.ndarray, audio_start_time: float) -> List[SpeakerSegment]:
        """Run a real diarization callable when one is provided."""
        try:
            raw_segments = self.model(audio)
        except TypeError:
            raw_segments = self.model(audio, SAMPLING_RATE)

        if raw_segments is None:
            return self._run_energy_heuristic(audio, audio_start_time)
        try:
            iterator = iter(raw_segments)
        except TypeError:
            logger.debug("External diarization model returned non-iterable result; using heuristic fallback")
            return self._run_energy_heuristic(audio, audio_start_time)

        segments: List[SpeakerSegment] = []
        for index, item in enumerate(iterator):
            speaker = getattr(item, "speaker", None)
            speaker_id = self._speaker_label_to_id(speaker, index + 1)
            start = float(getattr(item, "start", 0.0)) + audio_start_time
            end = float(getattr(item, "end", 0.0)) + audio_start_time
            if end > start:
                segments.append(SpeakerSegment(speaker_id=speaker_id, start=start, end=end, confidence=0.95))
        return segments or self._run_energy_heuristic(audio, audio_start_time)

    def _run_energy_heuristic(self, audio: np.ndarray, audio_start_time: float) -> List[SpeakerSegment]:
        """CPU-only heuristic turn detector based on short-time energy.

        This is not a full diarization model. It replaces the previous hardcoded
        single-speaker dummy with real speech-region detection so realtime UX can
        produce speaker turns before PyAnnote/Sortformer integration is ready.
        """
        if audio is None or audio.size == 0:
            return []

        mono = np.asarray(audio, dtype=np.float32).reshape(-1)
        if mono.size == 0:
            return []

        frame_size = int(0.1 * SAMPLING_RATE)
        if len(mono) < frame_size:
            return [SpeakerSegment(1, audio_start_time, audio_start_time + len(mono) / SAMPLING_RATE, 0.5)]

        frame_count = len(mono) // frame_size
        trimmed = mono[: frame_count * frame_size]
        frames = trimmed.reshape(frame_count, frame_size)
        energies = np.sqrt(np.mean(frames * frames, axis=1))
        max_energy = float(np.max(energies)) if energies.size else 0.0
        if max_energy <= 1e-6:
            return []

        threshold = max(0.005, max_energy * self.energy_threshold_ratio)
        voiced = energies >= threshold
        if not np.any(voiced):
            return []

        regions = self._voiced_regions(voiced, frame_size / SAMPLING_RATE, audio_start_time)
        if not regions:
            return []

        segments: List[SpeakerSegment] = []
        speaker_id = 1
        last_end = None
        for start, end in regions:
            if end - start < self.min_speech_segment:
                continue
            if last_end is not None and start - last_end >= self.min_silence_gap:
                speaker_id = min(self.max_speakers, speaker_id + 1)
            segments.append(SpeakerSegment(speaker_id=speaker_id, start=start, end=end, confidence=0.55))
            last_end = end

        return segments

    def _voiced_regions(self, voiced: np.ndarray, frame_duration: float, audio_start_time: float) -> List[Tuple[float, float]]:
        regions: List[Tuple[float, float]] = []
        start_index = None
        for index, is_voiced in enumerate(voiced):
            if is_voiced and start_index is None:
                start_index = index
            elif not is_voiced and start_index is not None:
                regions.append((
                    audio_start_time + start_index * frame_duration,
                    audio_start_time + index * frame_duration,
                ))
                start_index = None
        if start_index is not None:
            regions.append((
                audio_start_time + start_index * frame_duration,
                audio_start_time + len(voiced) * frame_duration,
            ))
        return regions

    def _attach_embeddings(self, audio: np.ndarray, audio_start_time: float, segments: List[SpeakerSegment]) -> None:
        if not self.speaker_memory or not hasattr(self.speaker_memory, "get_embedding"):
            return
        # Chỉ trích cho đoạn DÀI NHẤT của MỖI người nói: tầng so khớp chỉ cần một vector
        # cho mỗi nhãn, trích cho mọi đoạn (10-20 đoạn mỗi cửa sổ) tốn vài giây CPU và
        # tranh chấp GIL với luồng xử lý audio (làm chốt câu trễ ~10 giây).
        _longest = {}
        for segment in segments:
            if segment.duration < self.embedding_min_duration:
                continue
            current = _longest.get(segment.speaker_id)
            if current is None or segment.duration > current.duration:
                _longest[segment.speaker_id] = segment
        for segment in _longest.values():
            start_sample = max(0, int((segment.start - audio_start_time) * SAMPLING_RATE))
            end_sample = min(len(audio), int((segment.end - audio_start_time) * SAMPLING_RATE))
            if end_sample <= start_sample:
                continue
            try:
                audio_chunk = audio[start_sample:end_sample]
                if audio_chunk.size == 0:
                    continue
                embedding = self.speaker_memory.get_embedding(audio_chunk, SAMPLING_RATE)
                if normalize_embedding and embedding is not None:
                    segment.embedding = normalize_embedding(embedding)
            except Exception as e:
                logger.debug(f"Failed to attach embedding: {e}")

    def _speaker_label_to_id(self, label: Any, fallback: int) -> int:
        if label is None:
            return fallback
        digits = "".join(ch for ch in str(label) if ch.isdigit())
        if digits:
            return int(digits) + 1 if str(label).startswith("SPEAKER_") else int(digits)
        return fallback
    
    def _merge_with_history(
        self,
        new_segments: List[SpeakerSegment]
    ) -> List[SpeakerSegment]:
        """Merge new segments with speaker history."""
        if not self.speaker_history:
            return new_segments
        
        speaker_mapping = self._map_speaker_ids(new_segments)
        
        mapped_segments = [
            SpeakerSegment(
                speaker_id=speaker_mapping.get(seg.speaker_id, seg.speaker_id),
                start=seg.start,
                end=seg.end,
                confidence=seg.confidence
            )
            for seg in new_segments
        ]
        
        merged = self._merge_overlapping_segments(
            self.speaker_history + mapped_segments
        )
        
        return merged
    
    def _map_speaker_ids(
        self,
        new_segments: List[SpeakerSegment]
    ) -> Dict[int, int]:
        """Map new speaker IDs to historical speaker IDs.

        Chống phình speaker: pyannote chạy trên cửa sổ ngắn nên label cục bộ
        không ổn định. Match theo embedding trước, rồi theo overlap TƯƠNG ĐỐI
        (tỷ lệ thời gian mới nằm trong khoảng thời gian cũ của từng speaker
        lịch sử) thay vì tỉ lệ với tổng duration history (dễ fail khi history
        dài). Không đạt ngưỡng nào → gán ID mới nhưng vẫn tôn trọng max_speakers.
        """
        mapping = {}

        new_speaker_ids = set(seg.speaker_id for seg in new_segments)

        for new_id in new_speaker_ids:
            new_speaker_segs = [s for s in new_segments if s.speaker_id == new_id]

            best_match_id, best_similarity = self._find_embedding_match(new_speaker_segs)
            if best_match_id is not None:
                mapping[new_id] = best_match_id
                continue

            # Overlap tương đối: % duration MỚI chồng lên khoảng cũ của mỗi
            # speaker lịch sử. Ngưỡng thấp (0.35) vì cửa sổ diarization chỉ
            # ~8-10s trong khi history có thể dài hàng phút.
            new_duration = sum(s.duration for s in new_speaker_segs)
            best_match_id = None
            best_overlap = 0.0

            historical_speaker_ids = set(seg.speaker_id for seg in self.speaker_history)

            for hist_id in historical_speaker_ids:
                hist_speaker_segs = [s for s in self.speaker_history if s.speaker_id == hist_id]
                covered = 0.0
                for seg_a in new_speaker_segs:
                    for seg_b in hist_speaker_segs:
                        if seg_a.overlaps_with(seg_b):
                            covered += min(seg_a.end, seg_b.end) - max(seg_a.start, seg_b.start)
                if new_duration <= 0:
                    continue
                ratio = covered / new_duration
                if ratio > best_overlap:
                    best_overlap = ratio
                    best_match_id = hist_id

            if best_match_id is not None and best_overlap >= 0.35:
                mapping[new_id] = best_match_id
            else:
                mapping[new_id] = self._next_speaker_id(mapping)

        logger.debug(f"Speaker ID mapping: {mapping}")

        return mapping

    def _next_speaker_id(self, mapping: Dict[int, int]) -> int:
        """ID mới nhưng không vượt max_speakers: tái sử dụng ID ít hoạt động
        gần nhất khi đã chạm trần thay vì tăng vô hạn (nguyên nhân phình 22
        speaker trong 6 phút)."""
        used = set(mapping.values()) | set(seg.speaker_id for seg in self.speaker_history)
        cap = self.max_speakers if self.max_speakers and self.max_speakers > 0 else 10
        for candidate in range(1, cap + 1):
            if candidate not in used:
                return candidate
        # Trần đã kín: chọn speaker lịch sử có tổng duration NGẮN nhất (nhiều
        # khả năng là nhiễu) để tái sử dụng — không phá speaker chính.
        durations: Dict[int, float] = {}
        for seg in self.speaker_history:
            durations[seg.speaker_id] = durations.get(seg.speaker_id, 0.0) + seg.duration
        if durations:
            return min(durations, key=durations.get)
        return 1

    def _find_embedding_match(self, new_segments: List[SpeakerSegment]) -> Tuple[Optional[int], float]:
        if cosine_similarity is None:
            return None, 0.0

        new_embedding = self._centroid_embedding(new_segments)
        if new_embedding is None:
            return None, 0.0

        if self.speaker_memory and self.org_id and hasattr(self.speaker_memory, "find_best"):
            match = self.speaker_memory.find_best(self.org_id, new_embedding)
            if match:
                return match.speaker_id, match.similarity

        best_id = None
        best_similarity = 0.0
        historical_speaker_ids = set(seg.speaker_id for seg in self.speaker_history)
        for hist_id in historical_speaker_ids:
            historical_embedding = self._centroid_embedding([s for s in self.speaker_history if s.speaker_id == hist_id])
            if historical_embedding is None:
                continue
            similarity = cosine_similarity(new_embedding, historical_embedding)
            if similarity > best_similarity:
                best_id = hist_id
                best_similarity = similarity

        threshold = getattr(self.speaker_memory, "threshold", 0.55) if self.speaker_memory else 0.55
        if best_id is not None and best_similarity >= threshold:
            return best_id, best_similarity
        return None, best_similarity

    def _centroid_embedding(self, segments: List[SpeakerSegment]) -> Optional[List[float]]:
        """Compute centroid embedding from segment embeddings."""
        try:
            vectors = [seg.embedding for seg in segments if seg.embedding]
            if not vectors:
                return None

            # Filter out empty/zero-length arrays and NaN values
            valid_vectors = []
            for v in vectors:
                try:
                    arr = np.asarray(v, dtype=float)
                    if arr.size == 0 or not np.all(np.isfinite(arr)):
                        continue
                    valid_vectors.append(arr)
                except (TypeError, ValueError):
                    continue

            if not valid_vectors:
                logger.debug("No valid embedding vectors for centroid")
                return None

            centroid = np.mean(valid_vectors, axis=0)
            if not np.all(np.isfinite(centroid)):
                logger.debug("Centroid contains non-finite values")
                return None

            if normalize_embedding:
                return normalize_embedding(centroid)
            return centroid.astype(float).reshape(-1).tolist()
        except Exception as e:
            logger.debug(f"Failed to compute centroid embedding: {e}")
            return None
    
    def _calculate_overlap(
        self,
        segments_a: List[SpeakerSegment],
        segments_b: List[SpeakerSegment]
    ) -> float:
        """Calculate temporal overlap between two sets of segments."""
        if not segments_a or not segments_b:
            return 0.0
        
        duration_a = sum(seg.duration for seg in segments_a)
        duration_b = sum(seg.duration for seg in segments_b)
        
        overlap_duration = 0.0
        
        for seg_a in segments_a:
            for seg_b in segments_b:
                if seg_a.overlaps_with(seg_b):
                    overlap_start = max(seg_a.start, seg_b.start)
                    overlap_end = min(seg_a.end, seg_b.end)
                    overlap_duration += overlap_end - overlap_start
        
        total_duration = min(duration_a, duration_b)
        if total_duration == 0:
            return 0.0
        
        return overlap_duration / total_duration
    
    def _merge_overlapping_segments(
        self,
        segments: List[SpeakerSegment]
    ) -> List[SpeakerSegment]:
        """Merge overlapping segments from same speaker."""
        if not segments:
            return []
        
        sorted_segments = sorted(segments, key=lambda s: s.start)
        
        merged = []
        current = sorted_segments[0]
        
        for next_seg in sorted_segments[1:]:
            if current.speaker_id == next_seg.speaker_id and current.overlaps_with(next_seg):
                current = current.merge_with(next_seg)
            else:
                merged.append(current)
                current = next_seg
        
        merged.append(current)
        
        return merged
    
    def get_speaker_at_time(self, timestamp: float) -> Optional[int]:
        """Get speaker ID at specific timestamp."""
        for seg in self.speaker_history:
            if seg.start <= timestamp <= seg.end:
                return seg.speaker_id
        
        return None
    
    def get_segments_in_range(
        self,
        start_time: float,
        end_time: float
    ) -> List[SpeakerSegment]:
        """Get speaker segments in time range."""
        segments = []
        
        for seg in self.speaker_history:
            if seg.end > start_time and seg.start < end_time:
                segments.append(seg)
        
        return segments
    
    def reset(self):
        """Reset diarization state."""
        self.speaker_history.clear()
        self.last_run_time = 0.0
        self.audio_offset = 0.0
        self.total_runs = 0
        
        logger.debug("StreamingDiarization reset")
    
    def get_stats(self) -> Dict[str, Any]:
        """Get diarization statistics."""
        num_speakers = len(set(seg.speaker_id for seg in self.speaker_history))
        
        return {
            'total_runs': self.total_runs,
            'num_speakers': num_speakers,
            'num_segments': len(self.speaker_history),
            'time_since_last_run': time.time() - self.last_run_time if self.last_run_time > 0 else 0
        }
