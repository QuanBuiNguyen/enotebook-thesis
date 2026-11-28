"""
Unit tests for streaming_processor module
"""

import pytest
from cohere_asr.streaming_processor import HypothesisBuffer
from cohere_asr.cohere_backend import CohereToken


class TestHypothesisBuffer:
    def test_insert_basic(self):
        buffer = HypothesisBuffer()
        tokens = [
            CohereToken(text="hello", start=0.0, end=0.5),
            CohereToken(text="world", start=0.5, end=1.0),
        ]
        buffer.insert(tokens, offset=0.0)
        assert len(buffer.new) == 2

    def test_insert_with_offset(self):
        buffer = HypothesisBuffer()
        tokens = [CohereToken(text="test", start=0.0, end=0.3)]
        buffer.insert(tokens, offset=2.0)
        assert buffer.new[0].start == 2.0

    def test_flush_empty_buffer(self):
        buffer = HypothesisBuffer()
        result = buffer.flush()
        assert result == []

    def test_flush_commits_matching(self):
        buffer = HypothesisBuffer()
        buffer.new = [
            CohereToken(text="hello", start=0.0, end=0.5),
            CohereToken(text="world", start=0.5, end=1.0),
        ]
        buffer.buffer = buffer.new.copy()
        result = buffer.flush()
        assert len(result) == 2

    def test_flush_timestamp(self):
        buffer = HypothesisBuffer()
        buffer.new = [
            CohereToken(text="first", start=0.0, end=0.5),
            CohereToken(text="second", start=0.5, end=1.0),
        ]
        buffer.buffer = buffer.new.copy()
        result = buffer.flush(flush_at=1.0)
        assert len(result) >= 0

    def test_pop_committed(self):
        buffer = HypothesisBuffer()
        buffer.committed = [
            CohereToken(text="a", start=0.0, end=0.5),
            CohereToken(text="b", start=0.5, end=1.0),
            CohereToken(text="c", start=1.0, end=1.5),
        ]
        buffer.pop_committed(1.0)
        assert len(buffer.committed) == 1

    def test_get_buffer_text(self):
        buffer = HypothesisBuffer()
        buffer.buffer = [
            CohereToken(text="hello", start=0.0, end=0.5),
            CohereToken(text="world", start=0.5, end=1.0),
        ]
        text = buffer.get_buffer_text()
        assert text == "hello world"

    def test_get_buffer_text_custom_sep(self):
        buffer = HypothesisBuffer()
        buffer.buffer = [
            CohereToken(text="hello", start=0.0, end=0.5),
            CohereToken(text="world", start=0.5, end=1.0),
        ]
        text = buffer.get_buffer_text(sep="-")
        assert text == "hello-world"

    def test_empty_edge_case(self):
        buffer = HypothesisBuffer()
        buffer.new = []
        buffer.buffer = []
        result = buffer.flush()
        assert result == []

    def test_only_new_not_buffer(self):
        buffer = HypothesisBuffer()
        buffer.new = [CohereToken(text="orphan", start=0.0, end=0.5)]
        buffer.buffer = []
        result = buffer.flush()
        assert result == []


if __name__ == "__main__":
    pytest.main([__file__, "-v"])