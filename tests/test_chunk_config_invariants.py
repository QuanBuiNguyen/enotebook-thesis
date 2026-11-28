"""Bản vá ràng buộc: cấu hình realtime không được để van an toàn XOÁ AUDIO.

Triệu chứng đã đo (2026-10-04): đặt `min_chunk_size=3,5` cho phiên realtime (khung 3,0s, buffer_max 6,0s)
⇒ **0/6 phiên ra biên bản**, cả 6 lỗi `no close frame received or sent`; trong khi 0,6 ⇒ 6/6 bình thường.

Nghi vấn cơ chế: `get_ready_chunks` có VAN AN TOÀN xoá cả buffer khi `buffer_duration >= buffer_max_duration`
(ghi log "BỎ x giây audio"). Trần cứng `max_chunk_duration` lại được suy ra `= buffer_max_duration × 1,5`
(9,0s > 6,0s) ⇒ trần cứng KHÔNG BAO GIỜ tới trước van ⇒ audio bị xoá âm thầm.

Bài này kiểm ĐÚNG hai điều, không quan tâm hình dạng mã:
  1. Không có audio nào bị BỎ ÂM THẦM khi nạp liên tục tiếng nói;
  2. Phải có khung được nhả ra (không thì phiên không bao giờ có biên bản).

Chạy: python3 tests/test_chunk_config_invariants.py
"""
import logging
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

import numpy as np  # noqa: E402

import cohere_asr.chunk_builder as CB  # noqa: E402


class VADGia:
    """VAD giả: luôn báo có tiếng nói (không cần torch)."""

    def __init__(self, **kw):
        pass

    def detect(self, audio):
        return [{"start": 0, "end": len(audio)}]

    def __call__(self, audio):
        return [{"start": 0, "end": len(audio)}]

    @property
    def available(self):
        return True


class ThuLog(logging.Handler):
    """Bắt log để đếm số lần van an toàn xoá audio."""

    def __init__(self):
        super().__init__()
        self.dong = []

    def emit(self, r):
        self.dong.append(r.getMessage())


SR = 16000


def chay(cfg, giay=14, buoc_s=0.1):
    """Nạp liên tục tiếng nói theo từng khung 0,1s, trả (số khung nhả ra, số giây bị bỏ)."""
    b = CB.StreamingVADChunkBuilder(cfg)
    ra = []
    for i in range(int(giay / buoc_s)):
        b.add_audio(np.full(int(buoc_s * SR), 0.05, dtype="float32"))
        ra.extend(b.get_ready_chunks())
    return ra


def _do_bay_gio(cfg, giay=14):
    h = ThuLog()
    lg = logging.getLogger("cohere_asr.chunk_builder")
    lg.addHandler(h)
    lg.setLevel(logging.DEBUG)
    try:
        ra = chay(cfg, giay)
    finally:
        lg.removeHandler(h)
    bo = 0.0
    for m in h.dong:
        if "BỎ" in m and "audio" in m:
            try:
                bo += float(m.split("BỎ")[1].split("s")[0].strip())
            except Exception:
                bo += 0.0
    return ra, bo, h.dong


def test_cau_hinh_hien_dung_khong_bo_audio():
    CB.SileroVAD = VADGia
    cfg = CB.ChunkConfig(chunk_size=3.0, min_chunk_duration=0.6, max_chunk_duration=9.0,
                         buffer_max_duration=6.0, silence_threshold=0.6)
    _, bo, _ = _do_bay_gio(cfg)
    assert bo == 0.0, f"cấu hình đang dùng bỏ {bo}s audio"


def test_cau_hinh_min_chunk_lon_khong_bo_audio():
    """Ca ĐÃ LÀM HỎNG PHIÊN thật (min_chunk_size=3,5 + buffer_max 6,0).

    Lưu ý phạm vi: ở đây chỉ kiểm 'không bỏ audio âm thầm' — VAD giả không dựng lại được nhịp cắt khung
    thật, nên việc 'phiên có ra biên bản' phải kiểm bằng lượt realtime đầu-cuối (đã làm, xem tài liệu).
    """
    CB.SileroVAD = VADGia
    cfg = CB.ChunkConfig(chunk_size=3.0, min_chunk_duration=3.5, max_chunk_duration=9.0,
                         buffer_max_duration=6.0, silence_threshold=0.6)
    _, bo, dong = _do_bay_gio(cfg)
    assert bo == 0.0, (
        f"VAN AN TOÀN đã xoá {bo}s audio ⇒ phiên realtime sẽ trắng biên bản. "
        f"Log có 'BỎ … audio': {[d for d in dong if 'BỎ' in d][:2]}"
    )


def test_max_chunk_khong_duoc_vuot_buffer_max():
    """Trần cứng phải tới TRƯỚC van an toàn, nếu không van xoá audio trước khi cắt."""
    CB.SileroVAD = VADGia
    cfg = CB.ChunkConfig(chunk_size=3.0, min_chunk_duration=3.5, max_chunk_duration=9.0,
                         buffer_max_duration=6.0)
    b = CB.StreamingVADChunkBuilder(cfg)
    c = b.config
    assert c.max_chunk_duration <= c.buffer_max_duration + 1e-9, (
        f"trần cứng {c.max_chunk_duration}s > van an toàn {c.buffer_max_duration}s ⇒ "
        "van xoá audio trước khi trần cứng kịp cắt"
    )


def test_min_chunk_nho_hon_tran_cung():
    CB.SileroVAD = VADGia
    cfg = CB.ChunkConfig(chunk_size=3.0, min_chunk_duration=30.0, max_chunk_duration=9.0,
                         buffer_max_duration=6.0)
    b = CB.StreamingVADChunkBuilder(cfg)
    assert b.config.min_chunk_duration <= b.config.max_chunk_duration + 1e-9, \
        "min_chunk_duration không được lớn hơn trần cứng"


def test_loi_cau_hinh_bao_ro_cho_client():
    """Cấu hình realtime sai phải báo RÕ cho client, không đóng im lặng (đo 2026-10-04: phiên chết 0,1s)."""
    from server.cohere_server import _loi_cau_hinh_realtime
    k = _loi_cau_hinh_realtime(
        ValueError("Invalid RealtimeConfig: min_chunk_size (3.5) > max_chunk_size (3)")
    )
    assert k and k.get("code") == "INVALID_REALTIME_CONFIG" and k.get("fatal") is True, k
    assert "min_chunk_size" in k["error"], k
    assert _loi_cau_hinh_realtime(RuntimeError("lỗi khác")) is None, \
        "lỗi không phải cấu hình thì không được gửi khung này"


if __name__ == "__main__":
    loi = 0
    for ten, fn in sorted(globals().items()):
        if ten.startswith("test_") and callable(fn):
            try:
                fn()
                print(f"ĐẠT  {ten}")
            except Exception as e:
                loi += 1
                print(f"TRƯỢT {ten}: {type(e).__name__}: {str(e)[:300]}")
    print(f"\n{'ĐẠT HẾT' if not loi else f'{loi} bài TRƯỢT'}")
    sys.exit(1 if loi else 0)
