"""Test cho việc chia cửa sổ khi phục hồi dấu câu — chỗ đã gây mất nội dung thật.

Lỗi gốc: TourmiiProcessor.process tokenize cả biên bản với `truncation=True, max_length=512` rồi trả về
đúng phần đã cắt. Đo trên máy chủ: biên bản 1093 từ còn 452 từ (WER 30% → 71%). Test này khoá lại ba
tính chất: cửa sổ không vượt ngân sách token, không từ nào bị mất, và chốt an toàn chặn bản phục hồi
ngắn đi bất thường.

Không cần model: hàm chia cửa sổ nhận hàm đếm token từ bên ngoài.
"""

import importlib.util
import os
import sys
import types
import unittest

# Mô-đun cần `requests` (chỉ dùng trong vài hàm mạng, không liên quan phần đang test). Máy phát triển
# không cài requests, nên cắm một mô-đun rỗng để test chạy được ở mọi nơi; trên máy chủ thì có thật.
try:
    import requests  # noqa: F401
except ImportError:
    sys.modules["requests"] = types.ModuleType("requests")

# Nạp TRỰC TIẾP tệp mô-đun, không qua gói `cohere_asr`: gói này kéo theo cohere_backend → torch, thứ
# không có trên máy phát triển. Bản thân text_postprocess đã tự bảo vệ phần torch.
_MODULE_PATH = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "cohere_asr",
                            "text_postprocess.py")
_spec = importlib.util.spec_from_file_location("enote_text_postprocess", _MODULE_PATH)
_module = importlib.util.module_from_spec(_spec)
sys.modules["enote_text_postprocess"] = _module
_spec.loader.exec_module(_module)

POSTPROCESS_MIN_KEEP_RATIO = _module.POSTPROCESS_MIN_KEEP_RATIO
keeps_enough_content = _module.keeps_enough_content
split_text_for_model = _module.split_text_for_model


def words_count(text):
    return len(text.split())


class TestSplitTextForModel(unittest.TestCase):
    def test_van_ban_ngan_tra_ve_mot_cua_so(self):
        text = "xin chào các đồng chí hôm nay chúng ta họp"
        self.assertEqual(split_text_for_model(text, words_count, budget=50), [text])

    def test_khong_cua_so_nao_vuot_ngan_sach(self):
        text = " ".join("từ%d" % i for i in range(200))
        windows = split_text_for_model(text, words_count, budget=40)
        self.assertGreater(len(windows), 1)
        for window in windows:
            self.assertLessEqual(words_count(window), 40, "cửa sổ vượt ngân sách: %r" % window[:60])

    def test_khong_mat_tu_nao_va_giu_nguyen_thu_tu(self):
        text = " ".join("w%d" % i for i in range(500))
        windows = split_text_for_model(text, words_count, budget=64)
        self.assertEqual(" ".join(windows).split(), text.split())

    def test_cat_o_ranh_gioi_cau_khi_co_the(self):
        sentences = ["Câu số %d đủ ngắn để ghép." % i for i in range(20)]
        windows = split_text_for_model(" ".join(sentences), words_count, budget=30)
        for window in windows[:-1]:
            self.assertTrue(window.endswith((".", "!", "?", "…", ";", ":")),
                            "cửa sổ cắt giữa câu dù có ranh giới: %r" % window[-40:])

    def test_van_ban_khong_dau_cau_van_bi_cat(self):
        # Văn bản ASR chưa có dấu câu: KHÔNG được giả định là có câu.
        text = " ".join("từ%d" % i for i in range(300))
        windows = split_text_for_model(text, words_count, budget=50)
        self.assertGreater(len(windows), 3)
        for window in windows:
            self.assertLessEqual(words_count(window), 50)

    def test_cau_qua_dai_bi_cat_tiep(self):
        text = "từ " * 150 + "hết"
        windows = split_text_for_model(text.strip(), words_count, budget=30, probe_step=5)
        for window in windows:
            self.assertLessEqual(words_count(window), 30)
        self.assertEqual(" ".join(windows).split(), text.split())

    def test_rong_tra_ve_danh_sach_rong(self):
        self.assertEqual(split_text_for_model("   \n  ", words_count), [])


class TestKeepEnoughContent(unittest.TestCase):
    def test_giu_nguyen_khi_khong_hut(self):
        text = " ".join("w%d" % i for i in range(100))
        self.assertTrue(keeps_enough_content(text, text))

    def test_tu_choi_khi_hut_qua_nhieu(self):
        text = " ".join("w%d" % i for i in range(1000))
        truncated = " ".join("w%d" % i for i in range(450))
        self.assertFalse(keeps_enough_content(text, truncated))
        self.assertLess(450 / 1000, POSTPROCESS_MIN_KEEP_RATIO)

    def test_phuc_hoi_dai_hon_van_chap_nhan(self):
        text = " ".join("w%d" % i for i in range(100))
        self.assertTrue(keeps_enough_content(text, text + " thêm vài từ"))

    def test_van_ban_rong_luon_chap_nhan(self):
        self.assertTrue(keeps_enough_content("", ""))


if __name__ == "__main__":
    unittest.main(verbosity=2)
