"""
Speaker memory for cross-session speaker recognition.

The preferred backend is ChromaDB + ECAPA-TDNN embeddings, but this module is
safe to import and test without optional dependencies. If ChromaDB is not
installed it falls back to an in-memory cosine store, which is useful for local
development and CI.
"""

from __future__ import annotations

import logging
from dataclasses import dataclass
from typing import Any, Dict, List, Optional, Sequence

import numpy as np

logger = logging.getLogger(__name__)

try:
    import torch

    _TORCH_AVAILABLE = True
except ImportError:
    torch = None
    _TORCH_AVAILABLE = False

try:
    import chromadb
    from chromadb.config import Settings

    CHROMA_AVAILABLE = True
except ImportError:
    chromadb = None
    Settings = None
    CHROMA_AVAILABLE = False

import os as _os

CHROMA_URL = _os.environ.get("CHROMA_URL", "").strip()
CHROMA_HOST = _os.environ.get("CHROMA_HOST", "").strip() or None
CHROMA_PORT = int(_os.environ.get("CHROMA_PORT", "8000") or 8000)

COLLECTION_NAME = "speaker_embeddings"
ALIAS_COLLECTION_NAME = "speaker_aliases"
DEFAULT_THRESHOLD = 0.55

_ENCODER_LOADED = False
_encoder = None
_device = None


@dataclass
class SpeakerMatch:
    speaker_id: int
    display_name: str
    similarity: float
    source_label: str


@dataclass
class _MemoryRecord:
    vector: List[float]
    metadata: Dict[str, str]


def normalize_embedding(embedding: Any) -> Optional[List[float]]:
    """Return a flat float vector or None when the input is unusable."""
    if embedding is None:
        return None
    if _TORCH_AVAILABLE and isinstance(embedding, torch.Tensor):
        embedding = embedding.detach().cpu().numpy()
    try:
        vector = np.asarray(embedding, dtype=float).reshape(-1)
    except (TypeError, ValueError):
        return None
    if vector.size == 0 or not np.all(np.isfinite(vector)):
        return None
    return vector.astype(float).tolist()


def cosine_similarity(left: Sequence[float], right: Sequence[float]) -> float:
    """Compute cosine similarity for two vectors."""
    left_vec = np.asarray(left, dtype=float).reshape(-1)
    right_vec = np.asarray(right, dtype=float).reshape(-1)
    if left_vec.size == 0 or right_vec.size == 0 or left_vec.size != right_vec.size:
        return 0.0
    denom = np.linalg.norm(left_vec) * np.linalg.norm(right_vec)
    if denom == 0:
        return 0.0
    return float(np.dot(left_vec, right_vec) / denom)


class SpeakerMemory:
    """Speaker embedding storage and search.

    ChromaDB is used when installed. Otherwise, a process-local in-memory store
    keeps the same API usable for tests and local development.
    """

    def __init__(self, persist_dir: str = ".chromadb", threshold: float = DEFAULT_THRESHOLD):
        self.persist_dir = persist_dir
        self.threshold = threshold
        self._chroma_client = None
        #: các CHIỀU vector đã biết là không khớp collection Chroma
        self._chroma_bad_dims = set()
        self._collection = None
        self._alias_collection = None
        self._loaded = False
        self._use_memory_backend = not CHROMA_AVAILABLE
        self._memory_records: Dict[str, _MemoryRecord] = {}

    @property
    def backend(self) -> str:
        if self._use_memory_backend:
            return "memory"
        return "chromadb" if self._loaded else "unloaded"

    def load(self):
        if self._loaded:
            return self
        if self._use_memory_backend:
            self._loaded = True
            logger.info("SpeakerMemory using in-memory backend; install chromadb for persistence")
            return self

        try:
            if CHROMA_URL:
                self._chroma_client = chromadb.HttpClient(
                    host=CHROMA_URL.replace("http://", "").replace("https://", "").split(":")[0].split("/")[0] or "chroma",
                    port=int(CHROMA_URL.split(":")[-1].split("/")[0]) if ":" in CHROMA_URL else 8000,
                    settings=Settings(anonymized_telemetry=False),
                )
                logger.info("SpeakerMemory connecting via HttpClient to %s", CHROMA_URL)
            elif CHROMA_HOST:
                self._chroma_client = chromadb.HttpClient(
                    host=CHROMA_HOST,
                    port=CHROMA_PORT,
                    settings=Settings(anonymized_telemetry=False),
                )
                logger.info("SpeakerMemory connecting via HttpClient to %s:%s", CHROMA_HOST, CHROMA_PORT)
            else:
                self._chroma_client = chromadb.PersistentClient(
                    path=self.persist_dir,
                    settings=Settings(anonymized_telemetry=False),
                )
            self._collection = self._chroma_client.get_or_create_collection(
                name=COLLECTION_NAME,
                metadata={"hnsw:space": "cosine"},
            )
            self._alias_collection = self._chroma_client.get_or_create_collection(
                name=ALIAS_COLLECTION_NAME,
            )
            self._loaded = True
            try:
                cnt = self._collection.count()
            except Exception:
                cnt = "?"
            logger.info("SpeakerMemory loaded: %s embeddings, backend=%s", cnt, "http" if (CHROMA_URL or CHROMA_HOST) else self.persist_dir)
        except Exception as exc:
            logger.error("Failed to load ChromaDB speaker memory; falling back to memory backend: %s", exc)
            self._use_memory_backend = True
            self._loaded = True

        return self

    def get_embedding(self, audio: np.ndarray, sr: int = 16000) -> Optional[np.ndarray]:
        """Extract ECAPA-TDNN 192d embedding from an audio segment.

        This is intentionally lazy so importing the module does not download or
        initialize SpeechBrain models.
        """
        global _encoder, _device, _ENCODER_LOADED

        if not _ENCODER_LOADED:
            try:
                from speechbrain.inference.speaker import SpeakerRecognition

                _device = "cuda" if _TORCH_AVAILABLE and torch.cuda.is_available() else "cpu"
                _encoder = SpeakerRecognition.from_hparams(
                    source="speechbrain/spkrec-ecapa-voxceleb",
                    savedir="pretrained_models/spkrec-ecapa-voxceleb",
                    run_opts={"device": _device},
                )
                _ENCODER_LOADED = True
                logger.info("ECAPA-TDNN speaker encoder loaded on %s", _device)
            except Exception as exc:
                logger.error("Failed to load ECAPA-TDNN speaker encoder: %s", exc)
                return None

        try:
            if sr != 16000:
                logger.warning("Speaker embedding expected 16kHz audio, got %sHz", sr)
            waveform = torch.tensor(audio, dtype=torch.float32).reshape(1, -1)
            embedding = _encoder.encode_batch(waveform)
            return embedding.squeeze().detach().cpu().numpy()
        except Exception as exc:
            logger.error("Embedding extraction error: %s", exc)
            return None

    def enroll(
        self,
        org_id: int,
        speaker_id: int,
        display_name: str,
        embedding: Any,
        source_label: str = "",
        meeting_id: int = 0,
        source: str = "heuristic",
    ) -> bool:
        """Store a speaker embedding."""
        if not self._loaded:
            self.load()

        vector = normalize_embedding(embedding)
        if vector is None:
            logger.warning("SpeakerMemory enroll skipped: invalid embedding")
            return False

        doc_id = f"{org_id}_{speaker_id}_{meeting_id}_{source_label}_{len(self._memory_records)}"
        metadata = {
            "org_id": str(org_id),
            "speaker_id": str(speaker_id),
            "display_name": display_name,
            "source_label": source_label,
            "meeting_id": str(meeting_id),
            "source": source,
        }

        if self._use_memory_backend:
            self._memory_records[doc_id] = _MemoryRecord(vector=vector, metadata=metadata)
            return True

        try:
            self._collection.add(embeddings=[vector], ids=[doc_id], metadatas=[metadata])
            return True
        except Exception as exc:
            logger.error("SpeakerMemory enroll error: %s", exc)
            return False

    def search(self, org_id: int, embedding: Any, n_results: int = 5) -> List[SpeakerMatch]:
        """Search for closest speaker matches within one organization."""
        if not self._loaded:
            self.load()

        vector = normalize_embedding(embedding)
        if vector is None:
            return []
        if self._use_memory_backend:
            return self._search_memory(org_id, vector, n_results)
        return self._search_chroma(org_id, vector, n_results)

    def _search_memory(self, org_id: int, vector: List[float], n_results: int) -> List[SpeakerMatch]:
        matches: List[SpeakerMatch] = []
        for record in self._memory_records.values():
            if record.metadata.get("org_id") != str(org_id):
                continue
            similarity = cosine_similarity(vector, record.vector)
            if similarity >= self.threshold:
                matches.append(self._match_from_metadata(record.metadata, similarity))
        matches.sort(key=lambda match: match.similarity, reverse=True)
        return matches[: max(1, n_results)]

    def _search_chroma(self, org_id: int, vector: List[float], n_results: int) -> List[SpeakerMatch]:
        # Chiều này đã biết là lệch với collection (ví dụ ECAPA 192d vs collection 256d): dùng thẳng
        # backend trong bộ nhớ. KHÔNG gọi Chroma nữa (mỗi vòng gọi là một vòng mạng vô ích) và TUYỆT
        # ĐỐI KHÔNG xoá collection — hồ sơ 256d của đường tệp vẫn còn nguyên giá trị.
        if len(vector) in self._chroma_bad_dims:
            return self._search_memory(org_id, vector, n_results)
        try:
            count = self._collection.count()
            if count == 0:
                return []
            results = self._collection.query(
                query_embeddings=[vector],
                n_results=min(max(1, n_results), count),
                where={"org_id": str(org_id)},
            )
        except Exception as exc:
            error_msg = str(exc)
            if "dimension" in error_msg.lower():
                dim = len(vector)
                first = dim not in self._chroma_bad_dims
                self._chroma_bad_dims.add(dim)
                if first:
                    # Log MỘT LẦN cho mỗi chiều: trước đây nhánh này xoá sạch collection và lặp lại
                    # mỗi ~8 giây, vừa phá hồ sơ giọng 256 chiều của đường tệp vừa ngốn thời gian.
                    logger.warning(
                        "ChromaDB không dùng được cho vector %dd (collection lệch chiều). "
                        "Từ nay dùng backend trong bộ nhớ cho chiều này; KHÔNG xoá collection. Lỗi: %s",
                        dim, exc,
                    )
                return self._search_memory(org_id, vector, n_results)
            logger.error("SpeakerMemory search error: %s", exc)
            return []

        matches: List[SpeakerMatch] = []
        ids = results.get("ids") or []
        distances = results.get("distances") or []
        metadatas = results.get("metadatas") or []
        if not ids or not distances or not metadatas:
            return matches

        for index in range(len(ids[0])):
            distance = distances[0][index]
            # ChromaDB cosine space returns cosine distance: similarity = 1 - distance.
            similarity = max(0.0, 1.0 - float(distance))
            if similarity >= self.threshold:
                matches.append(self._match_from_metadata(metadatas[0][index], similarity))
        return matches

    def _match_from_metadata(self, metadata: Dict[str, Any], similarity: float) -> SpeakerMatch:
        return SpeakerMatch(
            speaker_id=int(metadata.get("speaker_id", 0)),
            display_name=str(metadata.get("display_name", "Unknown")),
            similarity=round(float(similarity), 4),
            source_label=str(metadata.get("source_label", "")),
        )

    def find_best(self, org_id: int, embedding: Any) -> Optional[SpeakerMatch]:
        matches = self.search(org_id, embedding, n_results=1)
        return matches[0] if matches else None

    def delete_speaker(self, org_id: int, speaker_id: int) -> int:
        """Delete all embeddings for a speaker and return number deleted."""
        if not self._loaded:
            self.load()

        if self._use_memory_backend:
            delete_ids = [
                record_id
                for record_id, record in self._memory_records.items()
                if record.metadata.get("org_id") == str(org_id)
                and record.metadata.get("speaker_id") == str(speaker_id)
            ]
            for record_id in delete_ids:
                del self._memory_records[record_id]
            return len(delete_ids)

        try:
            results = self._collection.get(
                where={"$and": [{"org_id": str(org_id)}, {"speaker_id": str(speaker_id)}]}
            )
            ids = results.get("ids") or []
            if ids:
                self._collection.delete(ids=ids)
            return len(ids)
        except Exception as exc:
            logger.error("SpeakerMemory delete error: %s", exc)
            return 0

    def count(self) -> int:
        if not self._loaded:
            self.load()
        if self._use_memory_backend:
            return len(self._memory_records)
        return self._collection.count()
