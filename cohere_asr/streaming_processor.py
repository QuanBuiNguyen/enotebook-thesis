"""
Hypothesis Buffer for streaming transcription
Kept after legacy engine removal.
"""

from typing import List, Optional
import logging

from .cohere_backend import CohereToken
from .text_postprocess import apply_punctuation_hotfix


logger = logging.getLogger(__name__)


class HypothesisBuffer:
    """Buffer to store and commit hypothesis tokens"""
    
    def __init__(self, confidence_validation: bool = False):
        self.confidence_validation = confidence_validation
        self.committed: List[CohereToken] = []
        self.buffer: List[CohereToken] = []
        self.new: List[CohereToken] = []
        self.last_committed_time: float = 0.0
        self.last_committed_word: Optional[str] = None
        
    def insert(self, new_tokens: List[CohereToken], offset: float):
        """Insert new tokens with time offset"""
        new_tokens = [token.with_offset(offset) for token in new_tokens]
        
        # Only keep truly new tokens
        self.new = [t for t in new_tokens if t.start > self.last_committed_time - 0.1]
        
        # Match with buffer to remove duplicates
        if self.new and self.buffer:
            first_new = self.new[0]
            if abs(first_new.start - self.last_committed_time) < 1:
                max_ngram = min(min(len(self.committed), len(self.buffer), 5))
                
                for i in range(1, max_ngram + 1):
                    committed_ngram = " ".join(t.text for t in self.committed[-i:])
                    new_ngram = " ".join(t.text for t in self.new[:i])
                    if committed_ngram == new_ngram:
                        for _ in range(i):
                            self.new.pop(0)
                        break
    
    def pop_committed(self, time: float):
        """Remove tokens ended before time"""
        while self.committed and self.committed[0].end <= time:
            self.committed.pop(0)
    
    def flush(self, flush_at: float = -1) -> List[CohereToken]:
        """Flush and commit tokens"""
        committed = []
        
        while self.new and self.buffer:
            current = self.new[0]
            buffer_head = self.buffer[0]

            # Confidence-based commit
            if self.confidence_validation and current.confidence and current.confidence > 0.95:
                committed.append(current)
                self.last_committed_word = current.text
                self.last_committed_time = current.end
                self.new.pop(0)
                self.buffer.pop(0)
            elif current.text == buffer_head.text:
                committed.append(current)
                self.last_committed_word = current.text
                self.last_committed_time = current.end
                self.buffer.pop(0)
                self.new.pop(0)
            else:
                break
        
        # Flush at timestamp
        if flush_at > 0:
            while self.new and self.buffer:
                token = self.new[0]
                if token.end <= flush_at:
                    committed.append(token)
                    self.last_committed_word = token.text
                    self.last_committed_time = token.end
                    self.new.pop(0)
                    self.buffer.pop(0)
                else:
                    break

            # Apply proper punctuation post-processing
            if committed:
                for token in committed:
                    token.text = apply_punctuation_hotfix(token.text)
        
        self.buffer = self.new
        self.new = []
        self.committed.extend(committed)
        
        return committed
    
    def get_buffer_text(self, sep: str = " ") -> str:
        """Get pending buffer text"""
        return sep.join(t.text for t in self.buffer)
