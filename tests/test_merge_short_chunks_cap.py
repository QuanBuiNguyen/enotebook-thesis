"""D1 (2026-11-29): gộp lùi khung cuối phải tôn trọng trần `max_chunk_s * 1.5` như vòng gộp xuôi."""
import numpy as np

from cohere_asr.cohere_backend import SAMPLING_RATE, CohereASR


def _chunks(spans, total_s=30.0):
    audio = np.zeros(int(total_s * SAMPLING_RATE), dtype=np.float32)
    return audio, [(a, b, audio[int(a * SAMPLING_RATE):int(b * SAMPLING_RATE)]) for a, b in spans]


def _merge(spans, min_s=3.5, max_s=10.0):
    audio, ch = _chunks(spans)
    out = CohereASR._merge_short_chunks(object.__new__(CohereASR), audio, ch, min_chunk_s=min_s, max_chunk_s=max_s)
    return [(round(a, 2), round(b, 2)) for a, b, _ in out]


def test_khung_cuoi_xa_khong_gop_qua_tran():
    # C03: hai câu ngắn cách nhau 25 s — trước đây thành một khung 0–28,3 s
    assert _merge([(0.0, 1.6), (26.4, 28.3)]) == [(0.0, 1.6), (26.4, 28.3)]


def test_khung_cuoi_gan_van_gop_lui():
    assert _merge([(0.0, 6.0), (6.5, 8.0)]) == [(0.0, 8.0)]


def test_gop_xuoi_khong_doi():
    assert _merge([(0.0, 1.0), (1.2, 2.0), (2.2, 5.0), (5.5, 10.0)]) == [(0.0, 5.0), (5.5, 10.0)]
