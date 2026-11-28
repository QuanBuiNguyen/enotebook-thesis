"""
TEN VAD - Alternative VAD option

TEN VAD is a lightweight, fast voice activity detection model.
https://github.com/TEN-framework/ten-vad

Requirements:
    pip install ten-vad

Note: This is optional - Silero VAD is the default.
"""

import logging
from typing import Optional, List, Dict
import numpy as np

logger = logging.getLogger(__name__)

# Check if TEN VAD is available
TEN_VAD_AVAILABLE = False
try:
    from ten_vad import VAD as TEN_VAD_MODEL
    TEN_VAD_AVAILABLE = True
except ImportError:
    logger.warning("TEN VAD not available. Install with: pip install ten-vad")


class TEN_VAD:
    """TEN VAD wrapper for streaming transcription.
    
    Advantages over Silero:
    - Faster end-of-speech detection → Lower latency
    - Lightweight - Good for CPU real-time
    - Multilingual - Includes Vietnamese in FLEURS-VAD
    """
    
    def __init__(
        self,
        threshold: float = 0.5,
        min_speech_duration: float = 0.2,
        min_silence_duration: float = 0.6,
        speech_pad_ms: int = 300,
        sampling_rate: int = 16000,
    ):
        if not TEN_VAD_AVAILABLE:
            raise ImportError("TEN VAD not installed. Run: pip install ten-vad")
        
        self.threshold = threshold
        self.min_speech_duration = min_speech_duration
        self.min_silence_duration = min_silence_duration
        self.speech_pad_ms = speech_pad_ms
        self.sampling_rate = sampling_rate
        
        # TEN VAD uses 10ms frames (160 samples at 16kHz)
        self.hop_size = 160
        self.speech_pad_samples = int(speech_pad_ms * sampling_rate / 1000)
        
        # Initialize TEN VAD
        self.vad = TEN_VAD_MODEL()
        
        # Buffer for accumulating speech
        self.buffer = np.array([], dtype=np.float32)
        self.in_speech = False
        self.speech_start = 0.0
        self.total_samples = 0
        
        logger.info(f"TEN VAD initialized: threshold={threshold}, min_speech={min_speech_duration}s")
    
    def __call__(self, audio: np.ndarray) -> Optional[Dict]:
        """Process audio chunk, return speech segments if detected
        
        Returns:
            Dict with 'start' and 'end' in seconds, or None if no speech
        """
        self.buffer = np.concatenate([self.buffer, audio])
        
        segments = []
        
        while len(self.buffer) >= self.hop_size:
            chunk = self.buffer[:self.hop_size]
            self.buffer = self.buffer[self.hop_size:]
            
            # Get speech probability from TEN VAD
            prob = self.vad.detect(chunk)
            
            current_time = self.total_samples / self.sampling_rate
            
            if prob >= self.threshold:
                if not self.in_speech:
                    # Start of new speech
                    self.in_speech = True
                    self.speech_start = max(0, current_time - (self.speech_pad_samples / self.sampling_rate))
            else:
                if self.in_speech:
                    # End of speech
                    speech_duration = current_time - self.speech_start
                    
                    if speech_duration >= self.min_speech_duration:
                        # Apply padding
                        end_time = current_time + (self.speech_pad_samples / self.sampling_rate)
                        
                        segments.append({
                            'start': self.speech_start,
                            'end': end_time
                        })
                    
                    self.in_speech = False
            
            self.total_samples += len(chunk)
        
        return segments[0] if segments else None
    
    def finalize(self) -> Optional[Dict]:
        """Return any remaining speech segment at end of audio"""
        if self.in_speech and self.total_samples > 0:
            duration = (self.total_samples - (self.speech_start * self.sampling_rate)) / self.sampling_rate
            if duration >= self.min_speech_duration:
                return {
                    'start': self.speech_start,
                    'end': self.total_samples / self.sampling_rate
                }
        return None
    
    def reset(self):
        """Reset state for new session"""
        self.buffer = np.array([], dtype=np.float32)
        self.in_speech = False
        self.speech_start = 0.0
        self.total_samples = 0


def is_available() -> bool:
    """Check if TEN VAD is installed"""
    return TEN_VAD_AVAILABLE


# Factory function for compatibility with existing code
def create_vad(
    threshold: float = 0.5,
    min_speech_duration: float = 0.2,
    min_silence_duration: float = 0.6,
    speech_pad_ms: int = 300,
    sampling_rate: int = 16000,
) -> Optional[TEN_VAD]:
    """Create TEN VAD instance if available
    
    Returns None if TEN VAD is not installed
    """
    if not TEN_VAD_AVAILABLE:
        return None
    
    return TEN_VAD(
        threshold=threshold,
        min_speech_duration=min_speech_duration,
        min_silence_duration=min_silence_duration,
        speech_pad_ms=speech_pad_ms,
        sampling_rate=sampling_rate,
    )


if __name__ == "__main__":
    # Test TEN VAD
    if TEN_VAD_AVAILABLE:
        print("TEN VAD is available!")
        
        # Create instance
        vad = TEN_VAD(threshold=0.5)
        
        # Test with dummy audio
        test_audio = np.random.randn(16000).astype(np.float32) * 0.01  # 1 second silent
        result = vad(test_audio)
        print(f"Test result: {result}")
    else:
        print("TEN VAD not installed. Run: pip install ten-vad")