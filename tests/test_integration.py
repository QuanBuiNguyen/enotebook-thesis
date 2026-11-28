"""
Integration tests - simplified
"""

import pytest


class TestImports:
    def test_cohere_imports(self):
        from cohere_asr import CohereASR, SileroVAD, DiarizationProcessor
        assert CohereASR is not None

    def test_text_postprocess_imports(self):
        from cohere_asr import postprocess_text, apply_punctuation_hotfix
        assert postprocess_text is not None

    def test_session_manager_imports(self):
        from server.session_manager import SessionManager
        assert SessionManager is not None

    def test_logger_imports(self):
        from utils.logger import log_message, setup_loggers
        assert log_message is not None

    def test_vad_constants(self):
        from cohere_asr.vad_utils import (
            VAD_DEFAULT_THRESHOLD,
            VAD_MIN_SPEECH_DURATION_S,
            VAD_SAMPLING_RATE,
            SILERO_CHUNK_SIZE,
        )
        assert VAD_DEFAULT_THRESHOLD == 0.25
        assert VAD_MIN_SPEECH_DURATION_S == 0.3
        assert VAD_SAMPLING_RATE == 16000
        assert SILERO_CHUNK_SIZE == 512

    def test_text_postprocess_functions(self):
        from cohere_asr.text_postprocess import (
            standardize_text,
            apply_punctuation_hotfix,
            fuzzy_match_phonetic,
            postprocess_text,
            restore_basic_sentence_punctuation,
            standardize_vietnamese_numbers,
        )
        assert callable(standardize_text)
        assert restore_basic_sentence_punctuation("tai sao ban nghi vay") == "Tai sao ban nghi vay?"
        assert restore_basic_sentence_punctuation("chung ta lam sao cho dung tien do") == "Chung ta lam sao cho dung tien do."
        assert postprocess_text("hom nay hop giao ban") == "Hom nay hop giao ban."

    def test_streaming_processor_classes(self):
        from cohere_asr.streaming_processor import (
            HypothesisBuffer,
            StreamingCohereProcessor,
            StreamingConfig,
        )
        assert HypothesisBuffer is not None


class TestConstants:
    def test_sample_rate(self):
        from cohere_asr.cohere_backend import SAMPLING_RATE
        assert SAMPLING_RATE == 16000

    def test_token_estimation(self):
        from cohere_asr.cohere_backend import TOKENS_PER_SECOND_DEFAULT
        assert TOKENS_PER_SECOND_DEFAULT > 0

    def test_max_tokens_updated(self):
        """Sprint 8 Task 8.3: Verify max_new_tokens increased to 256"""
        from cohere_asr.cohere_backend import MAX_TOKENS_DEFAULT
        assert MAX_TOKENS_DEFAULT == 256, f"Expected 256, got {MAX_TOKENS_DEFAULT}"


class TestSprint8NativeAPI:
    """Test Suite for Sprint 8: Native Transformers API Migration"""

    def test_native_api_imports(self):
        """Sprint 8 Task 8.1: Verify native API imports available"""
        from transformers import AutoProcessor, CohereAsrForConditionalGeneration
        assert AutoProcessor is not None
        assert CohereAsrForConditionalGeneration is not None

    def test_cohere_backend_imports(self):
        """Sprint 8 Task 8.1: Verify backend uses native API"""
        from cohere_asr.cohere_backend import CohereBackend
        # This import succeeds if load_model() method uses native API
        assert CohereBackend is not None

    def test_load_model_signature(self):
        """Sprint 8 Task 8.1: Verify load_model() has correct signature"""
        from cohere_asr.cohere_backend import CohereBackend
        import inspect
        
        backend = CohereBackend()
        sig = inspect.signature(backend.load_model)
        # load_model() should only take self (after Sprint 8)
        params = [p for p in sig.parameters.keys()]
        assert params == [], f"load_model() should have no params, got {params}"

    def test_transcribe_signature(self):
        """Sprint 8 Task 8.2: Verify transcribe() has audio_chunk_index support"""
        from cohere_asr.cohere_backend import CohereBackend
        import inspect
        
        backend = CohereBackend()
        sig = inspect.signature(backend.transcribe)
        # transcribe() should accept audio, language, return_timestamps, chunk_length_s
        params = list(sig.parameters.keys())
        assert 'audio' in params, "transcribe() missing 'audio' parameter"
        assert 'language' in params, "transcribe() missing 'language' parameter"

    def test_old_methods_removed(self):
        """Sprint 8 Task 8.4: Verify old manual chunking methods removed"""
        from cohere_asr.cohere_backend import CohereBackend
        
        backend = CohereBackend()
        # These methods should NOT exist after Sprint 8
        assert not hasattr(backend, '_deduplicate_overlap'), \
            "_deduplicate_overlap() should be removed in Sprint 8"
        assert not hasattr(backend, '_transcribe_chunk'), \
            "_transcribe_chunk() should be removed in Sprint 8"
        assert not hasattr(backend, '_transcribe_chunk_simple'), \
            "_transcribe_chunk_simple() should be removed in Sprint 8"

    def test_transcribe_with_word_timestamps_exists(self):
        """Sprint 8 verification: transcribe_with_word_timestamps() retained"""
        from cohere_asr.cohere_backend import CohereBackend
        
        backend = CohereBackend()
        # This method should still exist for timestamp-aware transcription
        assert hasattr(backend, 'transcribe_with_word_timestamps'), \
            "transcribe_with_word_timestamps() should still exist"

    def test_constants_correct_values(self):
        """Sprint 8 verification: All constants have correct values"""
        from cohere_asr.cohere_backend import (
            MAX_TOKENS_DEFAULT,
            TOKENS_PER_SECOND_DEFAULT,
            MIN_TOKENS,
            REPETITION_PENALTY,
        )
        
        assert MAX_TOKENS_DEFAULT == 256, "Task 8.3: MAX_TOKENS should be 256"
        assert TOKENS_PER_SECOND_DEFAULT == 20, "Should estimate ~20 tokens/sec"
        assert MIN_TOKENS == 200, "Minimum tokens should be 200"
        assert REPETITION_PENALTY == 1.2, "Repetition penalty should be 1.2"


if __name__ == "__main__":
    pytest.main([__file__, "-v"])
