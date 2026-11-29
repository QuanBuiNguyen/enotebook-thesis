"""D3 (2026-11-29): vùng tiếng nói VAD dài hơn chunk_size phải bị cắt thành các khung ≤ chunk_size,
cắt tại điểm xác suất tiếng nói thấp nhất. Ca chính mô phỏng id15 trên A01 (vad_threshold 0,20):
một vùng VAD 182,3–218,3 s (35,9 s), chunk_size 10 s, min_chunk_size 5 s."""
import numpy as np

from cohere_asr.cohere_backend import SAMPLING_RATE, CohereASR

FRAME = 512 / SAMPLING_RATE


def _asr():
    return object.__new__(CohereASR)


def _probs_with_dips(length_s, dips_s):
    """Chuỗi xác suất 0,9 ở mọi khung, trừ các điểm lặng 0,05 tại dips_s (tính từ đầu đoạn)."""
    p = np.full(int(length_s / FRAME), 0.9)
    for d in dips_s:
        p[int(d / FRAME)] = 0.05
    return p


def test_vung_dai_id15_a01_bi_cat_khong_qua_chunk_size():
    total = 230.0
    audio = np.zeros(int(total * SAMPLING_RATE), dtype=np.float32)
    start, end = 182.3, 218.2
    ts = [{"start": int(start * SAMPLING_RATE), "end": int(end * SAMPLING_RATE)}]
    # điểm lặng giữa câu, tính từ đầu vùng; đều nằm trong cửa sổ cắt hợp lệ (mảnh sau vẫn ≤ 10 s)
    dips = [7.3, 16.1, 26.0]

    def prob_fn(seg):
        return _probs_with_dips(len(seg) / SAMPLING_RATE, dips)

    out = _asr()._build_chunks_from_vad(audio, ts, chunk_size_s=10.0, overlap_s=1.0, silence_threshold_s=0.3,
                                        min_chunk_s=5.0, prob_fn=prob_fn)
    durs = [b - a for a, b, _ in out]
    assert max(durs) <= 10.0 + 1e-9, durs
    assert abs(sum(durs) - (end - start)) < 0.01  # không mất âm thanh
    cuts = [round(a - start, 2) for a, _, _ in out[1:]]
    for c, d in zip(cuts, dips):  # cắt đúng điểm lặng (sai số ≤ 1 khung)
        assert abs(c - d) <= FRAME, (cuts, dips)


def test_khong_co_prob_fn_van_cat_theo_do_dai():
    audio = np.zeros(int(40 * SAMPLING_RATE), dtype=np.float32)
    out = _asr()._split_long_chunks(audio, [(0.0, 36.0, audio)], chunk_size_s=10.0, min_chunk_s=5.0)
    assert max(b - a for a, b, _ in out) <= 10.0 + 1e-9
    assert out[0][0] == 0.0 and out[-1][1] == 36.0


def test_manh_khong_ngan_hon_min_chunk_khi_co_the():
    # 11 s, chunk 10, min 5 ⇒ 2 mảnh, mỗi mảnh 5–6 s (không để mảnh 1 s bị bước gộp dán lại thành 11 s)
    audio = np.zeros(int(12 * SAMPLING_RATE), dtype=np.float32)
    out = _asr()._split_long_chunks(audio, [(0.0, 11.0, audio)], chunk_size_s=10.0, min_chunk_s=5.0,
                                    prob_fn=lambda seg: np.full(int(len(seg) / 512), 0.9))
    durs = [b - a for a, b, _ in out]
    assert len(durs) == 2 and all(5.0 - 1e-9 <= d <= 10.0 + 1e-9 for d in durs), durs


def test_khung_ngan_giu_nguyen():
    audio = np.zeros(int(20 * SAMPLING_RATE), dtype=np.float32)
    ch = [(0.0, 4.0, audio[:64000]), (5.0, 15.0, audio[80000:240000])]
    out = _asr()._split_long_chunks(audio, ch, chunk_size_s=10.0, min_chunk_s=3.5)
    assert [(a, b) for a, b, _ in out] == [(0.0, 4.0), (5.0, 15.0)]


def test_diem_lang_ngoai_cua_so_khong_duoc_chon():
    # 19,8 s: cửa sổ cắt hợp lệ là [9,8; 10] s. Điểm lặng ở 9,0 s ⇒ cắt 9,0 sẽ để mảnh sau 10,8 s > 10 ⇒ không chọn.
    audio = np.zeros(int(21 * SAMPLING_RATE), dtype=np.float32)
    out = _asr()._split_long_chunks(audio, [(0.0, 19.8, audio)], chunk_size_s=10.0, min_chunk_s=5.0,
                                    prob_fn=lambda seg: _probs_with_dips(len(seg) / SAMPLING_RATE, [9.0]))
    durs = [b - a for a, b, _ in out]
    assert max(durs) <= 10.0 + 1e-9 and 9.8 - 1e-9 <= out[0][1] <= 10.0 + 1e-9, durs
