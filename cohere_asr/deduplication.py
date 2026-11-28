"""
Deduplication Engine - Remove overlapping text between chunks

Handles both batch deduplication (all segments at once) and
streaming deduplication (boundary-by-boundary).
"""

from typing import List, Tuple, Optional
from dataclasses import dataclass
import logging

logger = logging.getLogger(__name__)


@dataclass
class DeduplicationResult:
    """Result of deduplication operation"""
    original_count: int
    deduplicated_count: int
    removed_count: int

    def __repr__(self):
        return f"Dedup({self.original_count} → {self.deduplicated_count}, removed {self.removed_count})"


class DeduplicationEngine:
    """
    Engine for removing duplicate text between overlapping chunks.

    Uses n-gram matching to detect and remove overlapping content.
    Supports both batch (all segments) and streaming (per-boundary) modes.
    """

    def __init__(self, min_ngram: int = 5, max_ngram: int = 15):
        """
        Initialize deduplication engine.

        Args:
            min_ngram: Minimum n-gram size for overlap detection
            max_ngram: Maximum n-gram size for overlap detection
        """
        self.min_ngram = min_ngram
        self.max_ngram = max_ngram

    def deduplicate_batch(self, segments: List) -> Tuple[List, DeduplicationResult]:
        """
        Deduplicate all segments at once (batch mode).

        Args:
            segments: List of segments with .text attribute

        Returns:
            Tuple of (deduplicated_segments, result)
        """
        if not segments:
            return segments, DeduplicationResult(0, 0, 0)

        original_count = len(segments)
        deduplicated = []

        for i, seg in enumerate(segments):
            if i == 0:
                # First segment, keep as-is
                deduplicated.append(seg)
                continue

            # Deduplicate against previous segment
            prev_seg = deduplicated[-1]
            adjusted_prev, adjusted_curr = self.deduplicate_boundary(prev_seg, seg)

            # Update previous segment
            deduplicated[-1] = adjusted_prev

            # Add current segment if not empty
            if adjusted_curr and adjusted_curr.text.strip():
                deduplicated.append(adjusted_curr)

        result = DeduplicationResult(
            original_count=original_count,
            deduplicated_count=len(deduplicated),
            removed_count=original_count - len(deduplicated)
        )

        logger.debug(f"Batch deduplication: {result}")
        return deduplicated, result

    def deduplicate_boundary(self, prev_seg, curr_seg) -> Tuple:
        """
        Deduplicate boundary between two consecutive segments.

        Finds overlapping n-grams and removes duplicate text from current segment.

        Args:
            prev_seg: Previous segment (with .text attribute)
            curr_seg: Current segment (with .text attribute)

        Returns:
            Tuple of (adjusted_prev, adjusted_curr)
        """
        if not prev_seg or not curr_seg:
            return prev_seg, curr_seg

        prev_text = prev_seg.text.strip()
        curr_text = curr_seg.text.strip()

        if not prev_text or not curr_text:
            return prev_seg, curr_seg

        # Find overlap position
        overlap_pos = self.find_overlap_ngram(prev_text, curr_text)

        if overlap_pos > 0:
            # Remove overlapping text from current segment
            adjusted_text = curr_text[overlap_pos:].strip()

            # Create adjusted segment (preserve other attributes)
            adjusted_curr = self._copy_segment_with_text(curr_seg, adjusted_text)

            logger.debug(f"Dedup boundary: removed {overlap_pos} chars from current segment")
            return prev_seg, adjusted_curr

        # No overlap found
        return prev_seg, curr_seg

    def find_overlap_ngram(self, text1: str, text2: str) -> int:
        """
        Find overlapping n-gram between end of text1 and start of text2.

        Args:
            text1: First text (previous segment)
            text2: Second text (current segment)

        Returns:
            Position in text2 where overlap ends (0 if no overlap)
        """
        words1 = text1.split()
        words2 = text2.split()

        if not words1 or not words2:
            return 0

        def norm(w: str) -> str:
            # So sánh không phân biệt hoa/thường + bỏ dấu câu cuối từ:
            # ASR phiên dịch lại vùng overlap hay lệch viết hoa ("Bước vào"
            # vs "bước vào") — so khớp case-sensitive trước đây bỏ sót.
            import unicodedata
            w = w.lower().strip('.,!?;:"\'()[]{}…—–-')
            # Normalize Vietnamese diacritics for better matching
            # Decompose then remove combining marks for comparison
            nfkd = unicodedata.normalize('NFKD', w)
            return ''.join(c for c in nfkd if not unicodedata.combining(c))

        # Try different n-gram sizes (larger first for better matches)
        for n in range(min(self.max_ngram, len(words1), len(words2)), self.min_ngram - 1, -1):
            # Get last n words from text1
            ngram1 = ' '.join(norm(w) for w in words1[-n:])
            if not ngram1.strip():
                continue

            # Check if text2 starts with this n-gram
            ngram2 = ' '.join(norm(w) for w in words2[:n])

            if ngram1 == ngram2:
                # Found overlap, return position after n-gram in text2
                overlap_text = ' '.join(words2[:n])
                return len(overlap_text)

        return 0

    def _copy_segment_with_text(self, segment, new_text: str):
        """
        Create a copy of segment with updated text.

        Preserves all other attributes (start, end, confidence, etc.)
        """
        # Try to create new segment with same type
        try:
            # If segment is a dataclass or has __dict__
            if hasattr(segment, '__dict__'):
                new_seg = type(segment)(**segment.__dict__)
                new_seg.text = new_text
                return new_seg
            # If segment is a named tuple or similar
            elif hasattr(segment, '_replace'):
                return segment._replace(text=new_text)
            # Fallback: create simple object
            else:
                class SimpleSegment:
                    def __init__(self, text, start=0, end=0):
                        self.text = text
                        self.start = getattr(segment, 'start', start)
                        self.end = getattr(segment, 'end', end)

                return SimpleSegment(new_text)
        except Exception as e:
            logger.warning(f"Failed to copy segment: {e}, creating simple segment")

            class SimpleSegment:
                def __init__(self, text):
                    self.text = text
                    self.start = getattr(segment, 'start', 0)
                    self.end = getattr(segment, 'end', 0)

            return SimpleSegment(new_text)


class StreamingDeduplicator:
    """
    Stateful deduplicator for streaming scenarios.

    Maintains state of last segment to deduplicate against incoming segments.
    """

    def __init__(self, min_ngram: int = 5, max_ngram: int = 15):
        self.engine = DeduplicationEngine(min_ngram, max_ngram)
        self.last_segment = None
        self.total_processed = 0
        self.total_deduplicated = 0

    def process_segment(self, segment):
        """
        Process incoming segment, deduplicating against last segment.

        Args:
            segment: New segment to process

        Returns:
            Deduplicated segment (or None if completely duplicate)
        """
        if self.last_segment is None:
            # First segment
            self.last_segment = segment
            self.total_processed += 1
            return segment

        # Deduplicate against last segment
        _, adjusted = self.engine.deduplicate_boundary(self.last_segment, segment)

        self.total_processed += 1

        # Check if segment is empty after deduplication
        if not adjusted or not adjusted.text.strip():
            self.total_deduplicated += 1
            logger.debug(f"Segment completely duplicate, skipped")
            return None

        # Update last segment
        self.last_segment = adjusted

        return adjusted

    def reset(self):
        """Reset streaming state."""
        self.last_segment = None
        self.total_processed = 0
        self.total_deduplicated = 0

    def get_stats(self) -> dict:
        """Get deduplication statistics."""
        return {
            'total_processed': self.total_processed,
            'total_deduplicated': self.total_deduplicated,
            'dedup_rate': self.total_deduplicated / max(self.total_processed, 1)
        }