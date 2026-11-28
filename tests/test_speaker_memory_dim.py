"""Chống tái phát: lệch chiều vector KHÔNG được xoá collection Chroma, và chỉ gọi Chroma một lần.

Bối cảnh (lỗi thật đã gây mất 80% nội dung ở phiên 104 phút): nhánh xử lý lệch chiều cũ gọi
`self._collection.delete(where={})` — xoá sạch collection, phá luôn hồ sơ giọng 256 chiều của đường
tệp — rồi trả rỗng, và lặp lại y hệt ở mỗi lần tìm người nói (mỗi ~8 giây, mỗi người nói).
"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from cohere_asr.speaker_memory import SpeakerMemory  # noqa: E402


class _FakeCollection:
    """Collection Chroma giả: luôn báo lỗi lệch chiều, ghi lại số lần bị gọi và bị xoá."""

    def __init__(self):
        self.queries = 0
        self.deleted = []

    def count(self):
        return 5

    def query(self, **kwargs):
        self.queries += 1
        raise RuntimeError("Collection expecting embedding with dimension of 256, got 192")

    def delete(self, where=None):
        self.deleted.append(where)


def _memory_with_fake_collection():
    memory = SpeakerMemory()
    memory._loaded = True
    memory._use_memory_backend = False
    memory._memory_records = {}
    memory._collection = _FakeCollection()
    return memory


def test_dimension_mismatch_khong_xoa_collection():
    memory = _memory_with_fake_collection()
    memory._search_chroma(1, [0.1] * 192, 1)
    assert memory._collection.deleted == [], "KHÔNG được xoá collection khi lệch chiều vector"


def test_lan_sau_khong_goi_chroma_nua():
    memory = _memory_with_fake_collection()
    memory._search_chroma(1, [0.1] * 192, 1)
    assert 192 in memory._chroma_bad_dims, "phải ghi nhớ chiều vector bị lệch"

    memory._search_chroma(1, [0.1] * 192, 1)
    assert memory._collection.queries == 1, "lần thứ hai phải dùng backend bộ nhớ, không gọi Chroma"


def test_chieu_khac_van_dung_chroma_binh_thuong():
    """Hồ sơ 256 chiều của đường tệp (pyannote) không được bị ảnh hưởng."""
    memory = _memory_with_fake_collection()
    memory._search_chroma(1, [0.1] * 192, 1)
    assert 192 in memory._chroma_bad_dims, "chiều 192 phải được ghi nhớ là lệch"

    memory._collection = _FakeCollection()
    memory._search_chroma(1, [0.1] * 256, 1)
    assert memory._collection.queries == 1, "chiều 256 vẫn phải đi đường Chroma"
