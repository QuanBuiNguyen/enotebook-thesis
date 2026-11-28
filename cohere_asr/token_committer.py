"""
Token Committer - Confidence-based token commitment for streaming transcription

Decides when to commit tokens as finalized vs keep as pending buffer.
Balances latency (commit early) vs accuracy (wait for confirmation).
"""

from typing import List, Tuple, Optional, Dict, Any
from dataclasses import dataclass
import time
import logging

logger = logging.getLogger(__name__)


@dataclass
class Token:
    """Represents a transcription token with metadata"""
    text: str
    confidence: float = 1.0
    timestamp: Optional[float] = None
    committed: bool = False

    def __repr__(self):
        return f"Token('{self.text}', conf={self.confidence:.2f}, committed={self.committed})"


@dataclass
class CommitmentResult:
    """Result of token commitment decision"""
    committed_tokens: List[Token]
    pending_tokens: List[Token]
    commit_reason: str
    latency_ms: float

    def __repr__(self):
        return f"Commit({len(self.committed_tokens)} committed, {len(self.pending_tokens)} pending, reason={self.commit_reason})"


class TokenCommitter:
    """
    Manages token commitment strategy for streaming transcription.
    
    Strategies:
    1. Confidence-based: commit high-confidence tokens immediately
    2. Context-based: commit when new transcription agrees with buffer
    3. Time-based: force commit after timeout
    4. Boundary-based: commit at sentence/silence boundaries
    """
    
    def __init__(
        self,
        confidence_threshold: float = 0.95,
        commit_latency_target: float = 0.3,
        context_window: int = 10,
        force_commit_timeout: float = 5.0
    ):
        """
        Initialize token committer.
        
        Args:
            confidence_threshold: Minimum confidence to commit immediately (0.95 = 95%)
            commit_latency_target: Target latency for commits in seconds
            context_window: Number of previous tokens to use as context
            force_commit_timeout: Force commit after this many seconds
        """
        self.confidence_threshold = confidence_threshold
        self.commit_latency_target = commit_latency_target
        self.context_window = context_window
        self.force_commit_timeout = force_commit_timeout
        
        # State
        self.last_commit_time = time.time()
        self.pending_tokens: List[Token] = []
        self.committed_tokens: List[Token] = []
        
        logger.info(f"TokenCommitter initialized: conf_threshold={confidence_threshold}, latency_target={commit_latency_target}s")
    
    def should_commit(
        self,
        new_tokens: List[Token],
        context_tokens: Optional[List[Token]] = None
    ) -> CommitmentResult:
        """
        Decide which tokens to commit.
        
        Args:
            new_tokens: Newly transcribed tokens
            context_tokens: Previous context tokens (for agreement checking)
            
        Returns:
            CommitmentResult with committed and pending tokens
        """
        start_time = time.time()
        
        # Combine pending with new tokens
        all_tokens = self.pending_tokens + new_tokens
        
        if not all_tokens:
            return CommitmentResult([], [], "empty", 0.0)
        
        # Strategy 1: Sentence boundary (semantic) — ưu tiên như Azure Semantic Segmentation
        boundary_result = self._commit_at_boundary(all_tokens)
        if boundary_result:
            latency = (time.time() - start_time) * 1000
            return CommitmentResult(
                boundary_result[0],
                boundary_result[1],
                "sentence_boundary",
                latency
            )

        # Strategy 2: High confidence tokens
        high_conf_result = self._commit_high_confidence(all_tokens)
        if high_conf_result:
            latency = (time.time() - start_time) * 1000
            return CommitmentResult(
                high_conf_result[0],
                high_conf_result[1],
                "high_confidence",
                latency
            )
        
        # Strategy 3: Context agreement
        if context_tokens:
            context_result = self._commit_by_context(all_tokens, context_tokens)
            if context_result:
                latency = (time.time() - start_time) * 1000
                return CommitmentResult(
                    context_result[0],
                    context_result[1],
                    "context_agreement",
                    latency
                )
        
        # Strategy 4: Force commit on timeout
        time_since_last_commit = time.time() - self.last_commit_time
        if time_since_last_commit > self.force_commit_timeout:
            latency = (time.time() - start_time) * 1000
            return CommitmentResult(
                all_tokens,
                [],
                "timeout",
                latency
            )
        
        # No commit, keep all as pending
        latency = (time.time() - start_time) * 1000
        return CommitmentResult([], all_tokens, "pending", latency)
    
    def _commit_high_confidence(
        self,
        tokens: List[Token]
    ) -> Optional[Tuple[List[Token], List[Token]]]:
        """
        Commit tokens with confidence above threshold.
        
        Returns:
            Tuple of (committed, pending) or None
        """
        committed = []
        pending = []
        
        for token in tokens:
            if token.confidence >= self.confidence_threshold:
                committed.append(token)
            else:
                # Once we hit low confidence, rest are pending
                pending.extend(tokens[len(committed):])
                break
        
        if committed:
            logger.debug(f"High confidence commit: {len(committed)} tokens")
            return (committed, pending)
        
        return None
    
    def _commit_by_context(
        self,
        tokens: List[Token],
        context_tokens: List[Token]
    ) -> Optional[Tuple[List[Token], List[Token]]]:
        """
        Commit tokens that agree with previous context.
        
        If new transcription matches buffer text, commit the matching part.
        """
        if not context_tokens or not tokens:
            return None
        
        # Get recent context (last N tokens)
        recent_context = context_tokens[-self.context_window:]
        
        # Check how many tokens match
        match_count = 0
        for i, token in enumerate(tokens):
            if i >= len(recent_context):
                break
            if token.text.lower() == recent_context[i].text.lower():
                match_count += 1
            else:
                break
        
        # If significant match (>50%), commit matching tokens
        if match_count > 0 and match_count >= len(recent_context) * 0.5:
            committed = tokens[:match_count]
            pending = tokens[match_count:]
            logger.debug(f"Context agreement commit: {match_count} tokens matched")
            return (committed, pending)
        
        return None
    
    def _commit_at_boundary(
        self,
        tokens: List[Token]
    ) -> Optional[Tuple[List[Token], List[Token]]]:
        """
        Commit tokens up to sentence boundary.

        Chỉ coi . ! ? là ranh giới câu. Dấu phẩy/chấm phẩy KHÔNG commit —
        tiếng Việt có dấu phẩy gần như mỗi mệnh đề; commit tại phẩy xé text
        thành vụn, phá mô hình stable-hypothesis và làm turn không gom được.
        """
        if not tokens:
            return None

        # Find last sentence boundary
        boundary_idx = -1
        for i, token in enumerate(tokens):
            text = token.text.strip()
            if text and text[-1] in '.!?':
                boundary_idx = i

        if boundary_idx >= 0:
            # Commit up to and including boundary
            committed = tokens[:boundary_idx + 1]
            pending = tokens[boundary_idx + 1:]
            logger.debug(f"Boundary commit: {len(committed)} tokens at punctuation")
            return (committed, pending)

        return None
    
    def commit_batch(
        self,
        tokens: List[Token],
        flush: bool = False
    ) -> Tuple[List[Token], List[Token]]:
        """
        Commit a batch of tokens.
        
        Args:
            tokens: Tokens to commit
            flush: If True, commit all tokens (finalization)
            
        Returns:
            Tuple of (committed, pending)
        """
        if flush:
            # Commit everything
            self.committed_tokens.extend(tokens)
            self.pending_tokens.clear()
            self.last_commit_time = time.time()
            logger.info(f"Flush commit: {len(tokens)} tokens")
            return (tokens, [])
        
        # Use normal commitment strategy
        result = self.should_commit(tokens)
        
        if result.committed_tokens:
            self.committed_tokens.extend(result.committed_tokens)
            self.pending_tokens = result.pending_tokens
            self.last_commit_time = time.time()
            logger.debug(f"Batch commit: {result}")
        else:
            self.pending_tokens = result.pending_tokens
        
        return (result.committed_tokens, result.pending_tokens)
    
    def get_buffer_text(self) -> str:
        """Get text from pending tokens."""
        return ' '.join([t.text for t in self.pending_tokens])
    
    def get_committed_text(self) -> str:
        """Get text from committed tokens."""
        return ' '.join([t.text for t in self.committed_tokens])
    
    def get_all_text(self) -> str:
        """Get all text (committed + pending)."""
        all_tokens = self.committed_tokens + self.pending_tokens
        return ' '.join([t.text for t in all_tokens])

    def seed_context(self, text: str):
        """Seed dedup context after WS reconnect.

        Lưu tail của phiên trước làm committed tokens (mỗi từ một token)
        để n-gram dedup khử từ lặp khi ASR phát lại đoạn đang nói dở
        sau khi stream nối lại.
        """
        words = (text or '').split()
        if not words:
            return
        self.committed_tokens.extend(Token(text=w, confidence=1.0, committed=True) for w in words)

    def reset(self):
        """Reset committer state."""
        self.pending_tokens.clear()
        self.committed_tokens.clear()
        self.last_commit_time = time.time()
        logger.debug("TokenCommitter reset")
    
    def get_stats(self) -> Dict[str, Any]:
        """Get commitment statistics."""
        return {
            'committed_count': len(self.committed_tokens),
            'pending_count': len(self.pending_tokens),
            'time_since_last_commit': time.time() - self.last_commit_time,
            'avg_confidence': self._calculate_avg_confidence()
        }
    
    def _calculate_avg_confidence(self) -> float:
        """Calculate average confidence of all tokens."""
        all_tokens = self.committed_tokens + self.pending_tokens
        if not all_tokens:
            return 0.0
        
        total_conf = sum(t.confidence for t in all_tokens)
        return total_conf / len(all_tokens)


class SimpleTokenCommitter:
    """
    Simplified token committer for basic use cases.
    
    Commits tokens immediately without complex strategies.
    Useful for testing or low-latency scenarios where accuracy is less critical.
    """
    
    def __init__(self):
        self.committed_tokens: List[str] = []
    
    def commit(self, tokens: List[str]):
        """Commit tokens immediately."""
        self.committed_tokens.extend(tokens)
    
    def get_text(self) -> str:
        """Get committed text."""
        return ' '.join(self.committed_tokens)
    
    def reset(self):
        """Reset state."""
        self.committed_tokens.clear()