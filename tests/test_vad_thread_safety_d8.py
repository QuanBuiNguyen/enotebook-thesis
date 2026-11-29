"""D8: hai luồng gọi Silero VAD cùng lúc trên mô hình dùng chung.

Ca 1 (luôn chạy): mô hình giả phát hiện khi có hai lời gọi chồng nhau.
Ca 2 (khi nạp được Silero thật): hai luồng × nhiều lần gọi cho kết quả trùng với gọi tuần tự, không lỗi.
"""
import threading
import time

import numpy as np

from cohere_asr import vad_utils
from cohere_asr.vad_utils import SileroVAD


def _two_threads(fn, n=20):
    errors = []

    def work():
        try:
            for _ in range(n):
                fn()
        except Exception as e:  # noqa: BLE001
            errors.append(e)

    ts = [threading.Thread(target=work) for _ in range(2)]
    for t in ts:
        t.start()
    for t in ts:
        t.join()
    return errors


def test_hai_luong_khong_goi_chong_len_mo_hinh():
    state = {"inside": 0, "overlap": 0}

    def fake_get_speech_timestamps(audio, model, **kw):
        state["inside"] += 1
        if state["inside"] > 1:
            state["overlap"] += 1
        time.sleep(0.002)
        state["inside"] -= 1
        return [{"start": 0, "end": 16000}]

    vad = SileroVAD.__new__(SileroVAD)
    vad.threshold, vad.sampling_rate = 0.5, 16000
    vad.model, vad.get_speech_timestamps = object(), fake_get_speech_timestamps
    errors = _two_threads(lambda: vad(np.zeros(16000, dtype=np.float32)))
    assert not errors
    assert state["overlap"] == 0, f"{state['overlap']} lời gọi chồng nhau trên cùng mô hình"


def test_silero_that_hai_luong_ket_qua_nhu_tuan_tu():
    vad = SileroVAD(threshold=0.5)
    if not vad.available:
        print("SKIP: không nạp được Silero")
        return
    rng = np.random.default_rng(0)
    t = np.arange(16000 * 6) / 16000
    a = (0.3 * np.sin(2 * np.pi * 220 * t) * (np.sin(2 * np.pi * 0.5 * t) > 0)).astype(np.float32)
    b = (0.05 * rng.standard_normal(16000 * 6)).astype(np.float32)
    want_a, want_b = vad.detect(a), vad.detect(b)
    want_pa = vad.speech_prob_series(a)
    got = {"bad": 0}

    def call():
        if vad.detect(a) != want_a or vad.detect(b) != want_b:
            got["bad"] += 1
        if not np.allclose(vad.speech_prob_series(a), want_pa):
            got["bad"] += 1

    errors = _two_threads(call, n=10)
    assert not errors, errors[:1]
    assert got["bad"] == 0
    assert isinstance(vad_utils._VAD_INFER_LOCK, type(threading.RLock()))
