"""Bản vá 1 — cổng "không có tiếng nói" cho đường tệp.

Chạy được CẢ HAI cách (image ASR không có pytest):
    python3 tests/test_vad_no_speech_gate.py
    pytest tests/test_vad_no_speech_gate.py

Hợp đồng được kiểm (theo docs/ke-hoach-sua-asr-2026-10-04.md):
  1. VAD chạy ĐƯỢC và không thấy tiếng nói  → KHÔNG gọi mô hình, trả rỗng.
  2. VAD KHÔNG khả dụng (thiếu model/lỗi)   → lỗi rõ (VADUnavailableError), KHÔNG giải mã cả tệp.
  3. VAD thấy tiếng nói                     → mô hình nhận ĐÚNG vùng audio, hành vi cũ giữ nguyên.
  4. VADChunkBuilder: không còn rơi về chia khung cố định khi VAD không thấy tiếng nói.
  5. Cổng dùng được cả khi tắt VAD-chunking (use_vad=false) — bảo vệ không lời không phụ thuộc chia khung.
"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

import numpy as np  # noqa: E402

import cohere_asr.cohere_backend as CB  # noqa: E402
import cohere_asr.chunk_builder as CH  # noqa: E402
from cohere_asr.vad_utils import VADUnavailableError  # noqa: E402


class VADGia:
    """VAD giả: trả về đúng thứ được yêu cầu, không cần torch."""

    def __init__(self, ket_qua=None, loi=None, threshold=None, **kw):
        self.ket_qua = ket_qua
        self.loi = loi
        self.threshold = threshold
        self.goi = 0

    # hợp đồng mới: `detect` lỗi rõ khi không khả dụng, `__call__` giữ nguyên (trả None)
    def detect(self, audio):
        self.goi += 1
        if self.loi:
            raise self.loi
        if self.ket_qua is None:
            raise VADUnavailableError("VAD giả: không khả dụng")
        return self.ket_qua

    def __call__(self, audio):
        self.goi += 1
        return self.ket_qua

    @property
    def available(self):
        return self.ket_qua is not None and self.loi is None


def _asr_gia():
    """CohereASR không nạp model: thay phần chia khung và giải mã bằng bản ghi lại lời gọi."""
    a = object.__new__(CB.CohereASR)
    a._loaded = True
    a.language = "vi"
    a._goi_giai_ma = []
    a._khung_dung = []

    def _build(audio, speech_timestamps, **kw):
        a._khung_dung.append(list(speech_timestamps))
        return [("khung", s) for s in speech_timestamps]

    def _impl(chunks, lang, punctuation, use_word_timestamps=False):
        a._goi_giai_ma.append(list(chunks))
        return [CB.CohereSegment(text="chữ", start=0.0, end=1.0)]

    a._build_chunks_from_vad = _build
    a._transcribe_impl = _impl
    return a


def test_khong_thay_tieng_noi_thi_khong_giai_ma():
    a = _asr_gia()
    CB.SileroVAD = lambda **kw: VADGia(ket_qua=[])
    ra = a.transcribe_vad_chunked(np.zeros(16000 * 60, dtype="float32"))  # 60 giây im lặng
    assert ra == [], f"phải trả rỗng, nhận {ra!r}"
    assert a._goi_giai_ma == [], "KHÔNG được gọi mô hình khi VAD không thấy tiếng nói"


def test_vad_khong_kha_dung_thi_loi_ro():
    a = _asr_gia()
    CB.SileroVAD = lambda **kw: VADGia(ket_qua=None)  # model None ⇒ không khả dụng
    try:
        a.transcribe_vad_chunked(np.zeros(16000 * 10, dtype="float32"))
    except VADUnavailableError:
        pass
    else:
        raise AssertionError("phải ném VADUnavailableError, KHÔNG được âm thầm giải mã cả tệp")
    assert a._goi_giai_ma == [], "VAD hỏng ⇒ không được giải mã"


def test_vad_loi_thi_loi_ro():
    """Lỗi BÊN TRONG bộ dò (khác 'không có lời') phải thành VADUnavailableError.

    Kiểm thẳng `SileroVAD.detect` (hàm chuyển lỗi thật), không qua stub — nếu stub tự ném thì
    không kiểm được gì về mã chuyển lỗi.
    """
    from cohere_asr.vad_utils import SileroVAD

    v = object.__new__(SileroVAD)
    v.threshold = 0.3
    v.model = object()  # model "có mặt" ⇒ lỗi sẽ đến từ lời gọi, không phải từ khâu nạp

    def _no(*a, **k):
        raise RuntimeError("bom nổ")

    v.get_speech_timestamps = _no
    v.utils = None
    try:
        v.detect(np.zeros(16000, dtype="float32"))
    except VADUnavailableError:
        pass
    else:
        raise AssertionError("lỗi bộ dò phải thành VADUnavailableError, không được coi là 'không có lời'")


def test_co_tieng_noi_thi_giai_ma_dung_vung():
    a = _asr_gia()
    spans = [{"start": 16000, "end": 32000}]  # giây 1 → 2
    CB.SileroVAD = lambda **kw: VADGia(ket_qua=spans)
    audio = np.zeros(16000 * 5, dtype="float32")
    ra = a.transcribe_vad_chunked(audio)
    assert len(a._goi_giai_ma) == 1, "có tiếng nói ⇒ phải giải mã"
    assert a._khung_dung[0] == spans, "mô hình phải nhận đúng vùng VAD báo"
    assert isinstance(ra, list) and ra, "phải trả đoạn như cũ"


def test_threshold_duoc_truyen_xuong_vad():
    """Bản vá 2 phụ thuộc: threshold gửi lên phải tới ĐÚNG hàm VAD."""
    a = _asr_gia()
    giu = {}

    def tao(**kw):
        giu.update(kw)
        return VADGia(ket_qua=[{"start": 0, "end": 16000}])

    CB.SileroVAD = tao
    a.transcribe_vad_chunked(np.zeros(16000 * 2, dtype="float32"), vad_threshold=0.61,
                             min_chunk_s=2.5)
    assert abs(giu.get("threshold", -1) - 0.61) < 1e-9, f"threshold không tới VAD: {giu}"


def test_chunk_builder_khong_roi_ve_chia_khung_co_dinh():
    CH.SileroVAD = lambda **kw: VADGia(ket_qua=[])
    cb = CH.VADChunkBuilder()
    ra = cb.build(np.zeros(16000 * 30, dtype="float32"))
    assert ra == [], f"không thấy tiếng nói ⇒ không khung nào, nhận {len(ra)} khung"


def test_chunk_builder_vad_hong_thi_loi_ro():
    CH.SileroVAD = lambda **kw: VADGia(ket_qua=None)
    cb = CH.VADChunkBuilder()
    try:
        cb.build(np.zeros(16000 * 10, dtype="float32"))
    except VADUnavailableError:
        pass
    else:
        raise AssertionError("VAD hỏng ⇒ phải lỗi rõ, không chia khung mù")


def test_cong_hoat_dong_khi_tat_vad_chunking():
    """use_vad=false vẫn phải có cổng bảo vệ không lời (hàm dùng chung)."""
    a = _asr_gia()
    CB.SileroVAD = lambda **kw: VADGia(ket_qua=[])
    assert a.co_phat_hien_tieng_noi(np.zeros(16000 * 5, dtype="float32")) is False
    CB.SileroVAD = lambda **kw: VADGia(ket_qua=[{"start": 0, "end": 16000}])
    assert a.co_phat_hien_tieng_noi(np.zeros(16000 * 5, dtype="float32")) is True
    CB.SileroVAD = lambda **kw: VADGia(ket_qua=None)
    try:
        a.co_phat_hien_tieng_noi(np.zeros(16000 * 5, dtype="float32"))
    except VADUnavailableError:
        pass
    else:
        raise AssertionError("cổng phải phân biệt được VAD hỏng với không có lời")


def _chay_tat_ca():
    loi = 0
    for ten, fn in sorted(globals().items()):
        if ten.startswith("test_") and callable(fn):
            try:
                fn()
                print(f"ĐẠT  {ten}")
            except Exception as e:
                loi += 1
                print(f"TRƯỢT {ten}: {type(e).__name__}: {e}")
    print(f"\n{'ĐẠT HẾT' if not loi else f'{loi} bài TRƯỢT'}")
    return loi


if __name__ == "__main__":
    sys.exit(1 if _chay_tat_ca() else 0)
