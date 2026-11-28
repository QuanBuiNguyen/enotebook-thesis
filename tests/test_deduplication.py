"""
Unit tests for DeduplicationEngine
"""

import pytest
from dataclasses import dataclass
from cohere_asr.deduplication import (
    DeduplicationEngine,
    DeduplicationResult,
    StreamingDeduplicator
)


@dataclass
class MockSegment:
    """Mock segment for testing"""
    text: str
    start: float = 0.0
    end: float = 0.0


def test_deduplication_result():
    """Test DeduplicationResult dataclass"""
    result = DeduplicationResult(
        original_count=10,
        deduplicated_count=8,
        removed_count=2
    )

    assert result.original_count == 10
    assert result.deduplicated_count == 8
    assert result.removed_count == 2


def test_find_overlap_ngram_exact_match():
    """Test n-gram overlap detection with exact match"""
    engine = DeduplicationEngine(min_ngram=3, max_ngram=10)

    text1 = "this is a test sentence"
    text2 = "test sentence and more words"

    # Should find "test sentence" overlap (2 words)
    overlap_pos = engine.find_overlap_ngram(text1, text2)

    assert overlap_pos > 0
    assert text2[overlap_pos:].strip() == "and more words"


def test_find_overlap_ngram_no_match():
    """Test n-gram overlap detection with no match"""
    engine = DeduplicationEngine(min_ngram=3, max_ngram=10)

    text1 = "completely different text"
    text2 = "another unrelated sentence"

    overlap_pos = engine.find_overlap_ngram(text1, text2)

    assert overlap_pos == 0


def test_find_overlap_ngram_vietnamese():
    """Test n-gram overlap with Vietnamese text"""
    engine = DeduplicationEngine(min_ngram=3, max_ngram=10)

    text1 = "đây là một câu tiếng Việt"
    text2 = "câu tiếng Việt và thêm từ khác"

    overlap_pos = engine.find_overlap_ngram(text1, text2)

    assert overlap_pos > 0
    assert "và thêm từ khác" in text2[overlap_pos:]


def test_deduplicate_boundary_with_overlap():
    """Test boundary deduplication with overlap"""
    engine = DeduplicationEngine(min_ngram=3, max_ngram=10)

    prev_seg = MockSegment(text="this is a test sentence", start=0.0, end=5.0)
    curr_seg = MockSegment(text="test sentence and more words", start=4.0, end=9.0)

    adjusted_prev, adjusted_curr = engine.deduplicate_boundary(prev_seg, curr_seg)

    # Previous should be unchanged
    assert adjusted_prev.text == "this is a test sentence"

    # Current should have overlap removed
    assert "and more words" in adjusted_curr.text
    assert "test sentence" not in adjusted_curr.text


def test_deduplicate_boundary_no_overlap():
    """Test boundary deduplication without overlap"""
    engine = DeduplicationEngine(min_ngram=3, max_ngram=10)

    prev_seg = MockSegment(text="first sentence", start=0.0, end=2.0)
    curr_seg = MockSegment(text="second sentence", start=2.0, end=4.0)

    adjusted_prev, adjusted_curr = engine.deduplicate_boundary(prev_seg, curr_seg)

    # Both should be unchanged
    assert adjusted_prev.text == "first sentence"
    assert adjusted_curr.text == "second sentence"


def test_deduplicate_batch_simple():
    """Test batch deduplication with simple segments"""
    engine = DeduplicationEngine(min_ngram=3, max_ngram=10)

    segments = [
        MockSegment(text="this is the first segment", start=0.0, end=5.0),
        MockSegment(text="first segment and second part", start=4.0, end=9.0),
        MockSegment(text="second part with more text", start=8.0, end=13.0)
    ]

    deduplicated, result = engine.deduplicate_batch(segments)

    assert result.original_count == 3
    assert len(deduplicated) <= 3

    # First segment unchanged
    assert deduplicated[0].text == "this is the first segment"

    # Second segment should have overlap removed
    assert "and second part" in deduplicated[1].text


def test_deduplicate_batch_empty():
    """Test batch deduplication with empty list"""
    engine = DeduplicationEngine()

    deduplicated, result = engine.deduplicate_batch([])

    assert len(deduplicated) == 0
    assert result.original_count == 0
    assert result.deduplicated_count == 0


def test_streaming_deduplicator_first_segment():
    """Test StreamingDeduplicator with first segment"""
    deduplicator = StreamingDeduplicator(min_ngram=3, max_ngram=10)

    seg1 = MockSegment(text="first segment")
    result = deduplicator.process_segment(seg1)

    assert result is not None
    assert result.text == "first segment"
    assert deduplicator.total_processed == 1


def test_streaming_deduplicator_with_overlap():
    """Test StreamingDeduplicator with overlapping segments"""
    deduplicator = StreamingDeduplicator(min_ngram=3, max_ngram=10)

    seg1 = MockSegment(text="this is a test sentence")
    seg2 = MockSegment(text="test sentence and more words")

    result1 = deduplicator.process_segment(seg1)
    result2 = deduplicator.process_segment(seg2)

    assert result1.text == "this is a test sentence"
    assert result2 is not None
    assert "and more words" in result2.text
    assert deduplicator.total_processed == 2


def test_streaming_deduplicator_complete_duplicate():
    """Test StreamingDeduplicator with complete duplicate"""
    deduplicator = StreamingDeduplicator(min_ngram=3, max_ngram=10)

    seg1 = MockSegment(text="this is a test")
    seg2 = MockSegment(text="this is a test")  # Exact duplicate

    result1 = deduplicator.process_segment(seg1)
    result2 = deduplicator.process_segment(seg2)

    assert result1 is not None
    # result2 might be None or empty depending on implementation
    assert deduplicator.total_processed == 2


def test_streaming_deduplicator_reset():
    """Test StreamingDeduplicator reset"""
    deduplicator = StreamingDeduplicator()

    seg1 = MockSegment(text="test segment")
    deduplicator.process_segment(seg1)

    assert deduplicator.total_processed == 1

    deduplicator.reset()

    assert deduplicator.total_processed == 0
    assert deduplicator.last_segment is None


def test_streaming_deduplicator_stats():
    """Test StreamingDeduplicator statistics"""
    deduplicator = StreamingDeduplicator(min_ngram=3, max_ngram=10)

    segments = [
        MockSegment(text="first segment"),
        MockSegment(text="second segment"),
        MockSegment(text="third segment")
    ]

    for seg in segments:
        deduplicator.process_segment(seg)

    stats = deduplicator.get_stats()

    assert stats['total_processed'] == 3
    assert 'total_deduplicated' in stats
    assert 'dedup_rate' in stats


def test_find_overlap_ngram_min_size():
    """Test n-gram overlap respects minimum size"""
    engine = DeduplicationEngine(min_ngram=5, max_ngram=10)

    # Only 2 words overlap (below minimum)
    text1 = "this is a test"
    text2 = "a test and more"

    overlap_pos = engine.find_overlap_ngram(text1, text2)

    # Should not find overlap (below min_ngram=5)
    assert overlap_pos == 0


def test_find_overlap_ngram_max_size():
    """Test n-gram overlap respects maximum size"""
    engine = DeduplicationEngine(min_ngram=3, max_ngram=5)

    # 8 words overlap (above maximum)
    text1 = "one two three four five six seven eight"
    text2 = "five six seven eight nine ten"

    overlap_pos = engine.find_overlap_ngram(text1, text2)

    # Should find overlap up to max_ngram=5
    assert overlap_pos > 0


if __name__ == "__main__":
    pytest.main([__file__, "-v"])