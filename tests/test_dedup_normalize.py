"""Test dedup normalization: bắt được overlap lệch hoa/thường + dấu câu."""
import sys
import types
from unittest.mock import MagicMock

# Stub torch + các heavy deps trước khi import package (chỉ test logic thuần)
for mod_name in ['torch', 'torchaudio', 'numpy']:
    if mod_name not in sys.modules:
        try:
            __import__(mod_name)
        except ImportError:
            sys.modules[mod_name] = MagicMock()

sys.path.insert(0, '.')

# Import trực tiếp module (bỏ qua package __init__ nặng)
import importlib.util
spec = importlib.util.spec_from_file_location(
    'deduplication', 'cohere_asr/deduplication.py')
dedup_mod = importlib.util.module_from_spec(spec)
spec.loader.exec_module(dedup_mod)
DeduplicationEngine = dedup_mod.DeduplicationEngine


class FakeSeg:
    def __init__(self, text):
        self.text = text
        self.start = 0.0
        self.end = 1.0
        self.confidence = 0.9


def test_case_sensitive_overlap():
    """Trước đây fail: 'Bước vào' vs 'bước vào' khác hoa thường."""
    eng = DeduplicationEngine(min_ngram=2, max_ngram=15)
    prev = FakeSeg("bạn sẽ chơi ở một đẳng cấp và Bước vào trạng thái này")
    curr = FakeSeg("Bước vào trạng thái này trong mỗi trận đấu bạn sẽ chơi tốt")
    pos = eng.find_overlap_ngram(prev.text, curr.text)
    assert pos > 0, f"FAIL: overlap không được phát hiện (pos={pos})"
    print(f"PASS case-insensitive: pos={pos}, removed={curr.text[:pos]!r}")


def test_punctuation_overlap():
    """Overlap có dấu câu cuối từ: 'thi đấu.' vs 'thi đấu'."""
    eng = DeduplicationEngine(min_ngram=2, max_ngram=15)
    prev = FakeSeg("mọi hành động đều diễn ra nhẹ nhàng và tự nhiên, thi đấu.")
    curr = FakeSeg("Thi đấu, nếu có thể bước vào trạng thái này")
    pos = eng.find_overlap_ngram(prev.text, curr.text)
    assert pos > 0, f"FAIL: punctuation overlap không phát hiện (pos={pos})"
    print(f"PASS punctuation: pos={pos}")


def test_no_false_positive():
    """Không xóa khi không có overlap thật."""
    eng = DeduplicationEngine(min_ngram=2, max_ngram=15)
    prev = FakeSeg("một hai ba bốn năm")
    curr = FakeSeg("sáu bảy tám chín mười")
    pos = eng.find_overlap_ngram(prev.text, curr.text)
    assert pos == 0, f"FAIL: false positive (pos={pos})"
    print("PASS no-false-positive")


def test_streaming_process():
    """StreamingDeduplicator end-to-end với overlap lệch hoa."""
    streaming = dedup_mod.StreamingDeduplicator(min_ngram=2, max_ngram=15)
    s1 = FakeSeg("bạn không cần phải nghĩ xem mình sẽ làm gì tiếp theo mà chỉ")
    out1 = streaming.process_segment(s1)
    assert out1 is not None
    s2 = FakeSeg("Mà chỉ đơn giản là hành động")
    out2 = streaming.process_segment(s2)
    assert out2 is not None, "FAIL: segment bị xóa nhầm"
    assert "hành động" in out2.text
    assert not out2.text.lower().startswith("mà chỉ đơn giản là hành động mà chỉ"), \
        f"FAIL: overlap không bị loại: {out2.text!r}"
    print(f"PASS streaming: out2={out2.text!r}")


if __name__ == '__main__':
    test_case_sensitive_overlap()
    test_punctuation_overlap()
    test_no_false_positive()
    test_streaming_process()
    print("\nALL DEDUP TESTS PASS")
