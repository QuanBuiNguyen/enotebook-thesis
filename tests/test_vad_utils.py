"""
Unit tests for vad_utils module
Sprint 5.2: VAD wrapper tests
"""

import pytest
import numpy as np


class TestVADConstants:
    """Test VAD constants are defined"""

    def test_vad_default_threshold(self):
        from cohere_asr.vad_utils import VAD_DEFAULT_THRESHOLD
        assert VAD_DEFAULT_THRESHOLD == 0.25

    def test_vad_min_speech_duration(self):
        from cohere_asr.vad_utils import VAD_MIN_SPEECH_DURATION_S
        assert VAD_MIN_SPEECH_DURATION_S == 0.3

    def test_vad_min_silence_duration(self):
        from cohere_asr.vad_utils import VAD_MIN_SILENCE_DURATION_S
        assert VAD_MIN_SILENCE_DURATION_S == 0.5

    def test_vad_sampling_rate(self):
        from cohere_asr.vad_utils import VAD_SAMPLING_RATE
        assert VAD_SAMPLING_RATE == 16000

    def test_silero_chunk_size(self):
        from cohere_asr.vad_utils import SILERO_CHUNK_SIZE
        assert SILERO_CHUNK_SIZE == 512

    def test_speech_prob_check_window(self):
        from cohere_asr.vad_utils import SPEECH_PROB_CHECK_WINDOW_S
        assert SPEECH_PROB_CHECK_WINDOW_S == 1.5

    def test_speech_prob_min_audio(self):
        from cohere_asr.vad_utils import SPEECH_PROB_MIN_AUDIO_S
        assert SPEECH_PROB_MIN_AUDIO_S == 0.1


class TestVADClasses:
    """Test VAD classes"""

    def test_silero_vad_init(self):
        from cohere_asr.vad_utils import SileroVAD
        vad = SileroVAD(threshold=0.5)
        assert vad.threshold == 0.5

    def test_silero_vad_callable(self):
        from cohere_asr.vad_utils import SileroVAD
        vad = SileroVAD()
        assert callable(vad)

    def test_fixed_vad_iterator_init(self):
        from cohere_asr.vad_utils import FixedVADIterator
        vad = FixedVADIterator()
        assert vad.chunk_size == 512

    def test_fixed_vad_iterator_buffer(self):
        from cohere_asr.vad_utils import FixedVADIterator
        vad = FixedVADIterator()
        assert hasattr(vad, 'buffer')
        assert isinstance(vad.buffer, np.ndarray)

    def test_vad_iterator_init(self):
        from cohere_asr.vad_utils import VADIterator
        vad = VADIterator()
        assert vad.threshold == 0.25


class TestVADAPI:
    """Test VAD API functions"""

    def test_run_get_speech_timestamps_function_exists(self):
        from cohere_asr.vad_utils import run_get_speech_timestamps
        assert callable(run_get_speech_timestamps)

    def test_get_vad_model_sync_exists(self):
        from cohere_asr.vad_utils import get_vad_model_sync
        assert callable(get_vad_model_sync)

    def test_async_vad_model_exists(self):
        from cohere_asr.vad_utils import get_vad_model
        assert callable(get_vad_model)


if __name__ == "__main__":
    pytest.main([__file__, "-v"])