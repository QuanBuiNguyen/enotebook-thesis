"""
Optional WebRTC noise suppression and automatic gain control.

webrtc-noise-gain only accepts 16 kHz mono int16 frames of exactly 10 ms
(160 samples). This wrapper keeps the rest of the streaming code on float32
audio and falls back to no-op behavior when the optional package is missing.
"""

from __future__ import annotations

import logging
from dataclasses import dataclass
from typing import Optional

import numpy as np

logger = logging.getLogger(__name__)

try:
    from webrtc_noise_gain import AudioProcessor as _AudioProcessor

    WEBRTC_NOISE_GAIN_AVAILABLE = True
except Exception:
    _AudioProcessor = None
    WEBRTC_NOISE_GAIN_AVAILABLE = False


SAMPLING_RATE = 16000
FRAME_SAMPLES = 160


@dataclass
class NoiseGainStats:
    frames_processed: int = 0
    speech_frames: int = 0


class WebRTCNoiseGain:
    """Stateful WebRTC noise suppression + gain wrapper."""

    def __init__(
        self,
        auto_gain_dbfs: int = 3,
        noise_suppression_level: int = 2,
        sample_rate: int = SAMPLING_RATE,
    ):
        self.auto_gain_dbfs = max(0, min(31, int(auto_gain_dbfs)))
        self.noise_suppression_level = max(0, min(4, int(noise_suppression_level)))
        self.sample_rate = sample_rate
        self.stats = NoiseGainStats()
        self._processor = None

        if sample_rate != SAMPLING_RATE:
            logger.warning("WebRTC noise/gain expects 16 kHz audio, got %s Hz; disabled", sample_rate)
            return
        if not WEBRTC_NOISE_GAIN_AVAILABLE or _AudioProcessor is None:
            logger.info("webrtc-noise-gain not installed; audio enhancement is no-op")
            return

        try:
            self._processor = _AudioProcessor(self.auto_gain_dbfs, self.noise_suppression_level)
            logger.info(
                "WebRTC noise/gain enabled: auto_gain_dbfs=%s, noise_suppression_level=%s",
                self.auto_gain_dbfs,
                self.noise_suppression_level,
            )
        except Exception as exc:
            logger.warning("Failed to initialize WebRTC noise/gain: %s", exc)
            self._processor = None

    @property
    def enabled(self) -> bool:
        return self._processor is not None

    def process_float32(self, audio: np.ndarray) -> np.ndarray:
        """Process float32 mono audio in [-1, 1] and return float32 mono audio."""
        if self._processor is None or audio is None:
            return audio

        samples = np.asarray(audio, dtype=np.float32).reshape(-1)
        if samples.size < FRAME_SAMPLES:
            return samples

        int16_samples = np.clip(samples, -1.0, 1.0)
        int16_samples = (int16_samples * 32767.0).astype(np.int16)

        full_frames = int16_samples.size // FRAME_SAMPLES
        processed_frames = []
        speech_frames = 0

        for index in range(full_frames):
            start = index * FRAME_SAMPLES
            frame = int16_samples[start : start + FRAME_SAMPLES]
            try:
                result = self._processor.Process10ms(frame.tobytes())
            except Exception as exc:
                logger.warning("WebRTC noise/gain frame failed; disabling for this session: %s", exc)
                self._processor = None
                return samples
            processed_frames.append(np.frombuffer(result.audio, dtype=np.int16))
            if getattr(result, "is_speech", False):
                speech_frames += 1

        if not processed_frames:
            return samples

        processed = np.concatenate(processed_frames)
        tail = int16_samples[full_frames * FRAME_SAMPLES :]
        if tail.size:
            processed = np.concatenate([processed, tail])

        self.stats.frames_processed += full_frames
        self.stats.speech_frames += speech_frames
        return (processed.astype(np.float32) / 32768.0).reshape(audio.shape)


def maybe_create_noise_gain(
    enabled: bool,
    auto_gain_dbfs: int = 3,
    noise_suppression_level: int = 2,
    sample_rate: int = SAMPLING_RATE,
) -> Optional[WebRTCNoiseGain]:
    if not enabled:
        return None
    enhancer = WebRTCNoiseGain(
        auto_gain_dbfs=auto_gain_dbfs,
        noise_suppression_level=noise_suppression_level,
        sample_rate=sample_rate,
    )
    return enhancer if enhancer.enabled else None
