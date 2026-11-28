"""Phép kiểm chạy được cho lớp phiên âm Nemotron (không cần model thật).

Chèn một "recognizer" giả vào `_SHARED_RECOGNIZERS` nên không phải nạp model 653 MB, chạy trong vài giây.
Kiểm bốn điều dễ sai nhất: mốc thời gian tuyệt đối, chỉ trả đoạn MỚI, phát hiện khoảng lặng, và chốt cuối.
"""
import asyncio
import os
import sys
import tempfile

import numpy as np

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from cohere_asr import nemotron_transcriber as nt  # noqa: E402


class FakeResult:
    def __init__(self, text, timestamps):
        self.text = text
        self.timestamps = timestamps
        self.tokens = text.split()


class FakeStream:
    def set_option(self, *a, **k):
        return None

    def accept_waveform(self, sr, samples):
        FakeRecognizer.fed_samples += int(len(samples))


class FakeRecognizer:
    """Giả lập sherpa-onnx: mỗi lần gọi get_result_all trả một câu, start_time đếm theo mẫu đã nạp."""

    fed_samples = 0
    reset_count = 0
    endpoint_now = False

    def create_stream(self):
        return FakeStream()

    def is_ready(self, stream):
        return False

    def decode_stream(self, stream):
        return None

    def is_endpoint(self, stream):
        return FakeRecognizer.endpoint_now

    def get_result_all(self, stream):
        return FakeResult("xin chào các đồng chí", [0.1, 0.5])

    def start_time(self, stream):
        return 0.0  # mốc nền cố định để phép kiểm tất định

    def reset(self, stream):
        FakeRecognizer.reset_count += 1
        FakeRecognizer.endpoint_now = False  # model thật hết ngắt lượt sau khi reset


def _transcriber_with_fake():
    FakeRecognizer.fed_samples = 0
    FakeRecognizer.reset_count = 0
    FakeRecognizer.endpoint_now = False
    model_dir = tempfile.mkdtemp(prefix="fake-model-")
    t = nt.NemotronStreamingTranscriber(model_dir=model_dir)
    nt._SHARED_RECOGNIZERS[(model_dir, t.num_threads, t.rule1, t.rule2)] = FakeRecognizer()
    return t


def test_moc_thoi_gian_tuyet_doi_va_chi_tra_doan_moi():
    t = _transcriber_with_fake()
    t.insert_audio(np.zeros(nt.SAMPLE_RATE, dtype=np.float32))  # 1 giây
    FakeRecognizer.endpoint_now = True

    r = asyncio.run(t.process_iter())
    seg = r.segments[0]
    assert seg.text == "xin chào các đồng chí"
    # start_time = 1,0 - 1,0 = 0,0 ⇒ mốc phải là 0,1 .. 0,5 (tương đối + nền)
    assert abs(seg.start - 0.1) < 0.01 and abs(seg.end - 0.5) < 0.01, (seg.start, seg.end)

    # lần gọi sau KHÔNG được trả lại chính đoạn đó
    FakeRecognizer.endpoint_now = False
    assert asyncio.run(t.process_iter()) is None


def test_reset_sau_moi_lan_ngat_luot():
    t = _transcriber_with_fake()
    t.insert_audio(np.zeros(nt.SAMPLE_RATE, dtype=np.float32))
    FakeRecognizer.endpoint_now = True
    asyncio.run(t.process_iter())
    assert FakeRecognizer.reset_count == 1, "phải reset luồng sau khi chốt lượt"


def test_phat_hien_khoang_lang():
    t = _transcriber_with_fake()
    t.insert_audio(np.zeros(int(nt.SAMPLE_RATE * 4), dtype=np.float32))  # 4 giây im lặng
    r = asyncio.run(t.process_iter())
    assert r is not None and r.idle_break is True, "im lặng ≥3s phải báo idle_break"


def test_chot_cuoi_co_dem_khoang_lang():
    t = _transcriber_with_fake()
    t.insert_audio(np.zeros(nt.SAMPLE_RATE, dtype=np.float32))
    before = FakeRecognizer.fed_samples
    r = asyncio.run(t.finish())
    them = FakeRecognizer.fed_samples - before
    assert them >= int(nt.SAMPLE_RATE * t.PAD_SILENCE_SECONDS), "phải đệm khoảng lặng trước khi chốt"
    assert r.segments and r.segments[0].text


def test_reset_xoa_trang_thai():
    t = _transcriber_with_fake()
    t.insert_audio(np.zeros(nt.SAMPLE_RATE, dtype=np.float32))
    t.reset()
    assert t._pending == [] and t._committed == [] and t._session_samples == 0
