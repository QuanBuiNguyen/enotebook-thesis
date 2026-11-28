import importlib.util
import sys
from pathlib import Path

import numpy as np


def load_noise_gain_module():
    root = Path(__file__).resolve().parents[1]
    path = root / "cohere_asr" / "noise_gain.py"
    spec = importlib.util.spec_from_file_location("noise_gain", path)
    module = importlib.util.module_from_spec(spec)
    sys.modules["noise_gain"] = module
    spec.loader.exec_module(module)
    return module


def test_webrtc_noise_gain_noop_when_dependency_missing():
    module = load_noise_gain_module()
    module._AudioProcessor = None
    module.WEBRTC_NOISE_GAIN_AVAILABLE = False

    enhancer = module.WebRTCNoiseGain()
    audio = np.linspace(-0.5, 0.5, module.FRAME_SAMPLES, dtype=np.float32)

    assert enhancer.enabled is False
    assert np.allclose(enhancer.process_float32(audio), audio)


def test_webrtc_noise_gain_processes_10ms_frames():
    module = load_noise_gain_module()

    class Result:
        def __init__(self, audio):
            self.audio = audio
            self.is_speech = True

    class FakeProcessor:
        def __init__(self, auto_gain_dbfs, noise_suppression_level):
            self.auto_gain_dbfs = auto_gain_dbfs
            self.noise_suppression_level = noise_suppression_level

        def Process10ms(self, audio):
            samples = np.frombuffer(audio, dtype=np.int16)
            boosted = np.clip(samples.astype(np.int32) * 2, -32768, 32767).astype(np.int16)
            return Result(boosted.tobytes())

    module._AudioProcessor = FakeProcessor
    module.WEBRTC_NOISE_GAIN_AVAILABLE = True

    enhancer = module.WebRTCNoiseGain(auto_gain_dbfs=3, noise_suppression_level=2)
    audio = np.ones(module.FRAME_SAMPLES * 2 + 7, dtype=np.float32) * 0.1
    processed = enhancer.process_float32(audio)

    assert enhancer.enabled is True
    assert processed.shape == audio.shape
    assert processed[: module.FRAME_SAMPLES * 2].mean() > audio[: module.FRAME_SAMPLES * 2].mean()
    assert np.allclose(processed[-7:], audio[-7:], atol=1e-4)
    assert enhancer.stats.frames_processed == 2
    assert enhancer.stats.speech_frames == 2


if __name__ == "__main__":
    test_webrtc_noise_gain_noop_when_dependency_missing()
    test_webrtc_noise_gain_processes_10ms_frames()
