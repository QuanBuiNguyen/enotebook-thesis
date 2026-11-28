"""Bản vá 3 — mô-đun ghi vết từng tầng phải: TẮT thì không ghi gì, BẬT thì ghi đúng, và bản ghi của
tầng trước KHÔNG bị tầng sau viết đè (vì tầng sau sửa `seg.text` tại chỗ).

Chạy: python3 tests/test_realtime_trace.py
"""
import json
import os
import sys
import tempfile

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from cohere_asr import realtime_trace as T  # noqa: E402


class Seg:
    def __init__(self, text, start=0.0, end=1.0):
        self.text = text
        self.start = start
        self.end = end


def _doc(duong):
    with open(duong, encoding="utf-8") as f:
        return [json.loads(x) for x in f if x.strip()]


def test_tat_thi_khong_ghi_gi():
    os.environ.pop("ENOTEBOOK_RT_TRACE", None)
    with tempfile.TemporaryDirectory() as d:
        os.environ["ENOTEBOOK_RT_TRACE_DIR"] = os.path.join(d, "rt")
        assert T.mo() is False, "mặc định phải TẮT"
        T.ghi("1_mo_hinh_tho", phien="p1", segs=[Seg("xin chào")])
        assert not os.path.exists(os.path.join(d, "rt")), "tắt thì không được tạo tệp/thư mục"


def test_bat_thi_ghi_du_truong():
    with tempfile.TemporaryDirectory() as d:
        os.environ["ENOTEBOOK_RT_TRACE"] = "1"
        os.environ["ENOTEBOOK_RT_TRACE_DIR"] = os.path.join(d, "rt")
        assert T.mo() is True
        T.ghi("1_mo_hinh_tho", phien="p2", segs=[Seg("xin chào bạn", 0.0, 2.5)],
               them={"dem": 1})
        p = os.path.join(d, "rt", "rt_p2.jsonl")
        assert os.path.exists(p), "bật thì phải có tệp theo phiên"
        b = _doc(p)[0]
        for k in ("t", "phien", "tang", "so_tu", "van_ban", "doan", "them"):
            assert k in b, f"thiếu trường {k}"
        assert b["so_tu"] == 3 and b["van_ban"] == "xin chào bạn"
        assert b["doan"][0]["start"] == 0.0 and b["doan"][0]["end"] == 2.5
        os.environ.pop("ENOTEBOOK_RT_TRACE", None)


def test_ban_ghi_tang_truoc_khong_bi_tang_sau_de():
    """Tầng hậu xử lý sửa `seg.text` TẠI CHỖ ⇒ bản ghi tầng khử trùng lặp phải giữ nguyên chữ gốc."""
    with tempfile.TemporaryDirectory() as d:
        os.environ["ENOTEBOOK_RT_TRACE"] = "1"
        os.environ["ENOTEBOOK_RT_TRACE_DIR"] = os.path.join(d, "rt")
        T.mo()
        seg = Seg("chữ thô của mô hình")
        T.ghi("2_sau_khu_trung_lap", phien="p3", segs=[seg])
        seg.text = "chữ đã bị hậu xử lý sửa"          # tầng sau viết đè
        T.ghi("3_sau_hau_xu_ly", phien="p3", segs=[seg])
        b = _doc(os.path.join(d, "rt", "rt_p3.jsonl"))
        assert len(b) == 2
        assert b[0]["tang"] == "2_sau_khu_trung_lap" and b[0]["van_ban"] == "chữ thô của mô hình", \
            f"bản ghi tầng trước bị đè: {b[0]['van_ban']!r}"
        assert b[1]["van_ban"] == "chữ đã bị hậu xử lý sửa"
        os.environ.pop("ENOTEBOOK_RT_TRACE", None)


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
