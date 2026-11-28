import os
import logging
import numpy as np
from typing import List, Dict, Optional

logger = logging.getLogger(__name__)

try:
    import sherpa_onnx
except ImportError:
    sherpa_onnx = None
    logger.warning("sherpa-onnx is not installed. GipformerBackend will not work. Run: pip install sherpa-onnx")

class GipformerBackend:
    """
    Gipformer-65M-RNNT backend using sherpa-onnx 1.13+ (Offline API).
    """
    def __init__(self, model_dir: str, num_threads: int = 4):
        self.model_dir = model_dir
        self.num_threads = num_threads
        self._loaded = False
        self.recognizer = None

    def load_model(self):
        if self._loaded:
            return self

        if sherpa_onnx is None:
            raise ImportError("sherpa-onnx library is required. Please install it.")

        encoder = os.path.join(self.model_dir, "encoder.int8.onnx")
        decoder = os.path.join(self.model_dir, "decoder.int8.onnx")
        joiner = os.path.join(self.model_dir, "joiner.int8.onnx")
        tokens = os.path.join(self.model_dir, "tokens.txt")

        if not os.path.exists(encoder):
            encoder = os.path.join(self.model_dir, "encoder.onnx")
            decoder = os.path.join(self.model_dir, "decoder.onnx")
            joiner = os.path.join(self.model_dir, "joiner.onnx")

        if not all(os.path.exists(f) for f in [encoder, decoder, joiner, tokens]):
            raise FileNotFoundError(f"Gipformer model files not found in {self.model_dir}")

        # Use factory method (sherpa-onnx 1.13+ API)
        self.recognizer = sherpa_onnx.OfflineRecognizer.from_transducer(
            encoder=encoder,
            decoder=decoder,
            joiner=joiner,
            tokens=tokens,
            num_threads=self.num_threads,
            decoding_method="greedy_search",
            max_active_paths=4,
        )
        self._loaded = True
        logger.info(f"Gipformer model loaded successfully from {self.model_dir}")
        return self

    def transcribe(self, audio: np.ndarray, sample_rate: int = 16000) -> str:
        if not self._loaded:
            self.load_model()

        if audio.dtype != np.float32:
            audio = audio.astype(np.float32)
        if np.max(np.abs(audio)) > 1.0:
            audio = audio / 32768.0

        # Create offline stream
        stream = self.recognizer.create_stream()
        stream.accept_waveform(sample_rate, audio)
        
        # Decode
        self.recognizer.decode_stream(stream)
        
        return stream.result.text
