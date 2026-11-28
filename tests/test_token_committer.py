"""
Simple test runner for TokenCommitter

Usage: python tests/test_token_committer.py
"""

import sys
import os
import time
sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from cohere_asr.token_committer import (
    Token,
    TokenCommitter,
    SimpleTokenCommitter
)


def test_token_creation():
    """Test Token dataclass"""
    token = Token(text="hello", confidence=0.95, timestamp=1.0)
    assert token.text == "hello"
    assert token.confidence == 0.95
    print("  [OK] test_token_creation")


def test_token_committer_initialization():
    """Test TokenCommitter initialization"""
    committer = TokenCommitter(
        confidence_threshold=0.95,
        commit_latency_target=0.3
    )
    assert committer.confidence_threshold == 0.95
    print("  [OK] test_token_committer_initialization")


def test_commit_high_confidence():
    """Test high confidence token commitment"""
    committer = TokenCommitter(confidence_threshold=0.9)
    
    tokens = [
        Token("hello", confidence=0.95),
        Token("world", confidence=0.92),
        Token("test", confidence=0.85),
    ]
    
    result = committer.should_commit(tokens)
    
    assert len(result.committed_tokens) == 2
    assert result.committed_tokens[0].text == "hello"
    assert result.pending_tokens[0].text == "test"
    assert result.commit_reason == "high_confidence"
    print("  [OK] test_commit_high_confidence")


def test_commit_at_boundary():
    """Test commitment at sentence boundary"""
    committer = TokenCommitter(confidence_threshold=0.99)
    
    tokens = [
        Token("this", confidence=0.8),
        Token("is", confidence=0.8),
        Token("sentence.", confidence=0.8),
        Token("more", confidence=0.8),
    ]
    
    result = committer.should_commit(tokens)
    
    assert len(result.committed_tokens) == 3
    assert result.committed_tokens[-1].text == "sentence."
    assert result.commit_reason == "sentence_boundary"
    print("  [OK] test_commit_at_boundary")


def test_force_commit_timeout():
    """Test force commit after timeout"""
    committer = TokenCommitter(
        confidence_threshold=0.99,
        force_commit_timeout=0.1
    )
    
    tokens = [Token("test", confidence=0.5)]
    
    # First attempt - should be pending
    result1 = committer.should_commit(tokens)
    assert result1.commit_reason == "pending"
    
    # Wait for timeout
    time.sleep(0.15)
    
    # Second attempt - should force commit
    result2 = committer.should_commit(tokens)
    assert result2.commit_reason == "timeout"
    print("  [OK] test_force_commit_timeout")


def test_commit_batch():
    """Test batch commitment"""
    committer = TokenCommitter(confidence_threshold=0.9)
    
    tokens = [
        Token("hello", confidence=0.95),
        Token("world", confidence=0.92),
    ]
    
    committed, pending = committer.commit_batch(tokens)
    
    assert len(committed) == 2
    assert len(committer.committed_tokens) == 2
    print("  [OK] test_commit_batch")


def test_commit_batch_flush():
    """Test batch commitment with flush"""
    committer = TokenCommitter()
    
    tokens = [
        Token("test", confidence=0.5),
        Token("tokens", confidence=0.5),
    ]
    
    committed, pending = committer.commit_batch(tokens, flush=True)
    
    assert len(committed) == 2
    assert len(pending) == 0
    print("  [OK] test_commit_batch_flush")


def test_get_buffer_text():
    """Test getting buffer text"""
    committer = TokenCommitter()
    committer.pending_tokens = [Token("pending"), Token("text")]
    
    text = committer.get_buffer_text()
    assert text == "pending text"
    print("  [OK] test_get_buffer_text")


def test_get_committed_text():
    """Test getting committed text"""
    committer = TokenCommitter()
    committer.committed_tokens = [Token("committed"), Token("text")]
    
    text = committer.get_committed_text()
    assert text == "committed text"
    print("  [OK] test_get_committed_text")


def test_get_all_text():
    """Test getting all text"""
    committer = TokenCommitter()
    committer.committed_tokens = [Token("hello")]
    committer.pending_tokens = [Token("world")]
    
    text = committer.get_all_text()
    assert text == "hello world"
    print("  [OK] test_get_all_text")


def test_reset():
    """Test committer reset"""
    committer = TokenCommitter()
    committer.committed_tokens = [Token("test")]
    committer.pending_tokens = [Token("pending")]
    
    committer.reset()
    
    assert len(committer.committed_tokens) == 0
    assert len(committer.pending_tokens) == 0
    print("  [OK] test_reset")


def test_get_stats():
    """Test getting statistics"""
    committer = TokenCommitter()
    committer.committed_tokens = [Token("test", confidence=0.9), Token("tokens", confidence=0.95)]
    committer.pending_tokens = [Token("pending", confidence=0.8)]
    
    stats = committer.get_stats()
    
    assert stats['committed_count'] == 2
    assert stats['pending_count'] == 1
    assert 'avg_confidence' in stats
    print("  [OK] test_get_stats")


def test_simple_token_committer():
    """Test SimpleTokenCommitter"""
    committer = SimpleTokenCommitter()
    
    committer.commit(["hello", "world"])
    assert committer.get_text() == "hello world"
    
    committer.commit(["test"])
    assert committer.get_text() == "hello world test"
    
    committer.reset()
    assert committer.get_text() == ""
    print("  [OK] test_simple_token_committer")


def test_pending_tokens_accumulate():
    """Test that pending tokens accumulate"""
    committer = TokenCommitter(confidence_threshold=0.99)
    
    # First batch - low confidence, stays pending
    tokens1 = [Token("first", confidence=0.5)]
    result1 = committer.should_commit(tokens1)
    
    # Should be 1 pending
    assert len(result1.pending_tokens) == 1
    
    print("  [OK] test_pending_tokens_accumulate")


def test_vietnamese_punctuation():
    """Test commitment with Vietnamese punctuation"""
    committer = TokenCommitter(confidence_threshold=0.99)
    
    tokens = [
        Token("Xin", confidence=0.8),
        Token("chào.", confidence=0.8),
        Token("Tôi", confidence=0.8),
    ]
    
    result = committer.should_commit(tokens)
    
    assert result.commit_reason == "sentence_boundary"
    assert len(result.committed_tokens) == 2
    print("  [OK] test_vietnamese_punctuation")


def main():
    print("=" * 60)
    print("TokenCommitter Tests")
    print("=" * 60)
    
    tests = [
        test_token_creation,
        test_token_committer_initialization,
        test_commit_high_confidence,
        test_commit_at_boundary,
        test_force_commit_timeout,
        test_commit_batch,
        test_commit_batch_flush,
        test_get_buffer_text,
        test_get_committed_text,
        test_get_all_text,
        test_reset,
        test_get_stats,
        test_simple_token_committer,
        test_pending_tokens_accumulate,
        test_vietnamese_punctuation,
    ]
    
    passed = 0
    failed = 0
    
    for test in tests:
        try:
            test()
            passed += 1
        except Exception as e:
            print(f"  [FAIL] {test.__name__}: {e}")
            failed += 1
    
    print("=" * 60)
    print(f"Results: {passed} passed, {failed} failed")
    print("=" * 60)
    
    return failed == 0


if __name__ == "__main__":
    success = main()
    sys.exit(0 if success else 1)