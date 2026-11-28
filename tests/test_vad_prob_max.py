"""Phép đo xác suất VAD: phải trả CỰC ĐẠI THẬT, không dừng sớm, không reset mỗi cửa sổ.

Phản ví dụ do người rà soát đưa ra (04/10/2026): chuỗi [0,39 · 0,90 · 0,10] với bản cũ trả 0,39 (bỏ qua 0,90
vì dừng ngay khi vượt threshold). Bản cũ còn reset trạng thái MỖI cửa sổ và chỉ lấy ~8 cửa sổ rời ⇒ mọi so
sánh p_max giữa hai loại audio bằng hàm đó là không hợp lệ.

Chạy: python3 tests/test_vad_prob_max.py
"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

import numpy as np  # noqa: E402
import torch  # noqa: E402

from cohere_asr.vad_utils import SILERO_CHUNK_SIZE, SileroVAD  # noqa: E402


class ModelGia:
    """Model giả trả đúng chuỗi xác suất được cho, đếm số lần gọi và số lần reset."""

    def __init__(self, chuoi):
        self.chuoi = list(chuoi)
        self.i = 0
        self.reset = 0
        self.goi = 0

    def reset_states(self):
        self.reset += 1

    def __call__(self, x, sr):
        v = self.chuoi[min(self.i, len(self.chuoi) - 1)]
        self.i += 1
        self.goi += 1
        return torch.tensor(float(v))


def _vad(model, threshold=0.38):
    v = object.__new__(SileroVAD)
    v.model = model
    v.sampling_rate = 16000
    v.threshold = threshold
    v.utils = None
    v.min_speech_duration = 0.2
    v.min_silence_duration = 0.5
    return v


def test_khong_dung_som_lay_cuc_dai_that():
    m = ModelGia([0.39, 0.90, 0.10])
    v = _vad(m)
    p = v.get_speech_probability(np.zeros(SILERO_CHUNK_SIZE * 3, dtype="float32"))
    assert abs(p - 0.90) < 1e-6, f"phải là cực đại thật 0,90 — nhận {p} (bỏ qua khung vượt threshold?)"
    assert m.goi == 3, f"phải chạy HẾT 3 khung, nhận {m.goi} lần gọi"
    assert m.reset == 1, f"chỉ được reset trạng thái MỘT lần ở đầu, nhận {m.reset}"


def test_chuoi_lien_tuc_du_moi_khung():
    m = ModelGia([0.1, 0.2, 0.95, 0.3])
    v = _vad(m)
    s = v.speech_prob_series(np.zeros(SILERO_CHUNK_SIZE * 4, dtype="float32"))
    assert len(s) == 4, f"chuỗi phải dài bằng số khung, nhận {len(s)}"
    assert abs(float(np.max(s)) - 0.95) < 1e-6
    assert abs(float(s[2]) - 0.95) < 1e-6, "phải giữ đúng giá trị từng khung"


def test_duoi_nguong_van_tra_cuc_dai():
    m = ModelGia([0.05, 0.11, 0.09])
    v = _vad(m)
    assert abs(v.get_speech_probability(np.zeros(SILERO_CHUNK_SIZE * 3, dtype="float32")) - 0.11) < 1e-6


if __name__ == "__main__":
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
    sys.exit(1 if loi else 0)
