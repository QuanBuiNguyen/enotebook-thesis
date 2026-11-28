import logging
import asyncio
import difflib
import concurrent.futures
import time
import numpy as np
from dataclasses import dataclass
from typing import List, Tuple, Optional

logger = logging.getLogger(__name__)

# Strategy constants
STRATEGY_COHERE = "cohere"
STRATEGY_GIPFORMER = "gipformer"
STRATEGY_DUAL_COHERE = "dual_cohere"
STRATEGY_DUAL_AUTO = "dual_auto"

STRATEGIES = [STRATEGY_COHERE, STRATEGY_GIPFORMER, STRATEGY_DUAL_COHERE, STRATEGY_DUAL_AUTO]

AGREEMENT_HIGH = 0.85
AGREEMENT_MEDIUM = 0.70


@dataclass
class DualModelResult:
    primary_text: str
    edge_text: str
    final_text: str
    agreement_score: float
    confidence: str
    strategy: str = STRATEGY_DUAL_COHERE
    latency_ms: float = 0.0


def _run_cohere_segments(backend, audio):
    try:
        segments = backend.transcribe(audio)
        return " ".join([s.text for s in segments]).strip()
    except Exception as e:
        logger.error(f"Cohere backend error: {e}")
        return ""


def _run_gipformer(backend, audio, sample_rate):
    try:
        return backend.transcribe(audio, sample_rate).strip()
    except Exception as e:
        logger.error(f"Gipformer backend error: {e}")
        return ""


def _select_dual_auto(primary_text: str, edge_text: str, agreement: float) -> Tuple[str, str]:
    if not primary_text and not edge_text:
        return "", "low"
    if not primary_text:
        return edge_text, "medium"
    if not edge_text:
        return primary_text, "medium"

    if agreement >= AGREEMENT_HIGH:
        return primary_text, "high"
    elif agreement >= AGREEMENT_MEDIUM:
        return primary_text, "medium"
    else:
        primary_words = len(primary_text.split())
        edge_words = len(edge_text.split())
        if edge_words > primary_words * 1.3:
            final = edge_text
            conf = "low"
            logger.info(
                f"DualModel auto-select: Gipformer (more words: {edge_words} vs {primary_words}, agreement={agreement:.3f})"
            )
        elif primary_words > edge_words * 1.3:
            final = primary_text
            conf = "low"
            logger.info(
                f"DualModel auto-select: Cohere (more words: {primary_words} vs {edge_words}, agreement={agreement:.3f})"
            )
        else:
            final = primary_text
            conf = "low"
        return final, conf


class DualModelEngine:
    def __init__(self, cohere_backend, gipformer_backend):
        self.cohere_backend = cohere_backend
        self.gipformer_backend = gipformer_backend

    def transcribe_dual(
        self,
        audio: np.ndarray,
        sample_rate: int = 16000,
        strategy: str = STRATEGY_DUAL_COHERE,
    ) -> DualModelResult:
        start = time.time()

        if strategy == STRATEGY_COHERE:
            primary_text = _run_cohere_segments(self.cohere_backend, audio)
            return DualModelResult(
                primary_text=primary_text,
                edge_text="",
                final_text=primary_text,
                agreement_score=1.0,
                confidence="high",
                strategy=strategy,
                latency_ms=(time.time() - start) * 1000,
            )

        if strategy == STRATEGY_GIPFORMER:
            edge_text = _run_gipformer(self.gipformer_backend, audio, sample_rate)
            return DualModelResult(
                primary_text="",
                edge_text=edge_text,
                final_text=edge_text,
                agreement_score=1.0,
                confidence="high",
                strategy=strategy,
                latency_ms=(time.time() - start) * 1000,
            )

        if not self.gipformer_backend:
            primary_text = _run_cohere_segments(self.cohere_backend, audio)
            return DualModelResult(
                primary_text=primary_text,
                edge_text="",
                final_text=primary_text,
                agreement_score=1.0,
                confidence="high",
                strategy=STRATEGY_COHERE,
                latency_ms=(time.time() - start) * 1000,
            )

        with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
            cohere_future = pool.submit(_run_cohere_segments, self.cohere_backend, audio)
            gipformer_future = pool.submit(_run_gipformer, self.gipformer_backend, audio, sample_rate)
            primary_text = cohere_future.result()
            edge_text = gipformer_future.result()

        latency_ms = (time.time() - start) * 1000
        agreement = compute_agreement(primary_text, edge_text)

        if strategy == STRATEGY_DUAL_COHERE:
            if not primary_text and edge_text:
                final_text, confidence = edge_text, "medium"
                agreement = 0.0
            else:
                final_text = primary_text
                confidence = "high" if agreement >= AGREEMENT_HIGH else "medium" if agreement >= AGREEMENT_MEDIUM else "low"
        elif strategy == STRATEGY_DUAL_AUTO:
            final_text, confidence = _select_dual_auto(primary_text, edge_text, agreement)
        else:
            final_text, confidence = primary_text, "low"

        return DualModelResult(
            primary_text=primary_text,
            edge_text=edge_text,
            final_text=final_text,
            agreement_score=agreement,
            confidence=confidence,
            strategy=strategy,
            latency_ms=latency_ms,
        )


def compute_agreement(text1: str, text2: str) -> float:
    import string

    def clean_words(t):
        t = t.lower()
        for p in string.punctuation:
            t = t.replace(p, " ")
        return t.split()

    w1 = clean_words(text1)
    w2 = clean_words(text2)

    if not w1 and not w2:
        return 1.0
    if not w1 or not w2:
        return 0.0

    matcher = difflib.SequenceMatcher(None, w1, w2)
    matches = sum(triple.size for triple in matcher.get_matching_blocks())
    total = max(len(w1), len(w2))

    return matches / total if total > 0 else 0.0
