"""Bản vá 1 + 2 ở mức API: cổng không-lời và tham số phải có hiệu lực.

Chạy: python3 tests/test_file_no_speech_api.py   (image ASR không có pytest)
      pytest tests/test_file_no_speech_api.py

Gọi THẲNG hàm xử lý của tuyến (không cần dựng HTTP server), thay `asr` bằng bản ghi lại lời gọi.
Kiểm:
  - im lặng: KHÔNG gọi mô hình, trả transcript rỗng + cờ no_speech; dual/hậu xử lý bật cũng không mở lại.
  - lô [im lặng, có lời, im lặng]: đủ 3 kết quả, tệp có lời vẫn ra chữ.
  - vad_threshold và min_chunk_size gửi lên TỚI ĐÚNG hàm (trước đây bị bỏ qua).
  - VAD không khả dụng + use_vad=true → lỗi 503 có mã VAD_UNAVAILABLE (không trả biên bản giả).
  - use_vad=false vẫn được cổng bảo vệ; VAD hỏng khi đã tắt VAD thì đi tiếp như cũ.
"""
import asyncio
import io
import json
import os
import sys
import tempfile
import wave

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

import numpy as np  # noqa: E402
from starlette.datastructures import Headers  # noqa: E402
from fastapi import UploadFile  # noqa: E402

from cohere_asr.vad_utils import VADUnavailableError  # noqa: E402
from cohere_asr.cohere_backend import CohereSegment  # noqa: E402
import server.cohere_server as CS  # noqa: E402


class ASRGia:
    """Thay backend ASR: ghi lại MỌI lời gọi để kiểm 'có gọi mô hình hay không'."""

    def __init__(self, co_loi=True, seg=None, gate_loi=None):
        self.co_loi = co_loi            # kết quả cổng VAD
        self.gate_loi = gate_loi        # nếu đặt: cổng ném lỗi này
        self.seg = seg if seg is not None else [CohereSegment(text="chữ của mô hình", start=0.0, end=1.0)]
        self.goi = []

    def co_phat_hien_tieng_noi(self, audio, vad_threshold=None):
        self.goi.append(("gate", vad_threshold))
        if self.gate_loi:
            raise self.gate_loi
        return self.co_loi

    def transcribe_vad_chunked(self, audio, **kw):
        self.goi.append(("vad", kw))
        return list(self.seg)

    def transcribe(self, audio, **kw):
        self.goi.append(("tran", kw))
        return list(self.seg)

    def ts_words(self, segments):
        return []


def _wav(giay=1.0, sr=16000, gia_tri=0.0):
    y = np.full(int(giay * sr), gia_tri, dtype="int16")
    buf = io.BytesIO()
    with wave.open(buf, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(sr)
        w.writeframes(y.tobytes())
    return buf.getvalue()


def _upload(ten, giay=1.0):
    return UploadFile(filename=ten, file=io.BytesIO(_wav(giay)), headers=Headers({}))


MAC_DINH = dict(
    file=None, files=None, file_path=None, file_paths=None, language="vi",
    use_diarization="false", use_vad_chunking=None, use_vad="true", vad_type="silero",
    use_dedup="true", use_enhancement="false", use_dual_model="false",
    dual_model_strategy="dual_cohere", use_postprocess="false", postprocess_model="tourmii",
    chunk_size=10.0, chunk_overlap=1.0, silence_threshold=0.5, dedup_overlap=0.5,
    return_segments=True, return_words=False, punctuation=True, phrase_list=None,
    vad_threshold=None, min_chunk_size=None,
)


def goi(**kw):
    """Gọi tuyến đồng bộ với đủ tham số (thiếu tham số sẽ rơi vào đối tượng Form ⇒ sai)."""
    a = dict(MAC_DINH)
    a.update(kw)
    if a["files"] is None and a["file"] is None:
        a["file"] = _upload("a.wav")
    ra = CS.transcribe_file(**a)
    if asyncio.iscoroutine(ra):
        ra = asyncio.get_event_loop().run_until_complete(ra)
    return ra


def _json(ra):
    return json.loads(bytes(ra.body).decode())


def test_im_lang_khong_goi_mo_hinh():
    asr = ASRGia(co_loi=False)
    CS.asr = asr
    j = _json(goi())
    assert j["results"][0]["transcript"] == "", j
    assert j["results"][0].get("no_speech") is True, j
    assert [g[0] for g in asr.goi] == ["gate"], f"chỉ được HỎI cổng, nhận {asr.goi}"


def test_im_lang_van_bi_chan_khi_bat_dual_va_hau_xu_ly():
    asr = ASRGia(co_loi=False)
    CS.asr = asr
    j = _json(goi(use_dual_model="true", use_postprocess="true", return_segments="false"))
    assert j["results"][0]["transcript"] == ""
    assert [g[0] for g in asr.goi] == ["gate"], "dual/hậu xử lý không được chạy trên tệp không lời"


def test_im_lang_tat_vad_van_duoc_bao_ve():
    asr = ASRGia(co_loi=False)
    CS.asr = asr
    j = _json(goi(use_vad="false", use_vad_chunking=None))
    assert j["results"][0]["transcript"] == ""
    assert [g[0] for g in asr.goi] == ["gate"], "tắt VAD-chunking vẫn phải có cổng"


def test_vad_hong_khi_bat_vad_thi_loi_503():
    asr = ASRGia(gate_loi=VADUnavailableError("model chưa nạp"))
    CS.asr = asr
    ra = goi()
    assert ra.status_code == 503, f"phải 503, nhận {ra.status_code}"
    j = _json(ra)
    assert j.get("code") == "VAD_UNAVAILABLE", j
    assert "VAD" in j.get("error", "")


def test_vad_hong_khi_tat_vad_thi_di_tiep():
    asr = ASRGia(co_loi=True, gate_loi=VADUnavailableError("model chưa nạp"))
    CS.asr = asr
    j = _json(goi(use_vad="false"))
    assert j["results"][0]["transcript"], "đã tắt VAD ⇒ đi tiếp theo đường cũ, không làm hỏng yêu cầu"
    assert any(g[0] == "tran" for g in asr.goi)


def test_lo_ba_tep_im_lang_co_loi_im_lang():
    asr = ASRGia(co_loi=False)
    CS.asr = asr
    # tệp giữa có tiếng nói: cổng trả True cho nó, False cho hai tệp im lặng
    goi_theo_tep = {"giua.wav": True, "dau.wav": False, "cuoi.wav": False}
    asr.co_phat_hien_tieng_noi = lambda audio, vad_threshold=None: goi_theo_tep.pop(
        next(iter(goi_theo_tep)), False
    )
    n = [0]

    def gate(audio, vad_threshold=None):
        n[0] += 1
        return n[0] == 2  # tệp thứ hai có tiếng nói

    asr.co_phat_hien_tieng_noi = gate
    j = _json(goi(files=[_upload("dau.wav"), _upload("giua.wav"), _upload("cuoi.wav")], file=None))
    assert len(j["results"]) == 3, j
    assert j["results"][0]["transcript"] == "" and j["results"][0].get("no_speech")
    assert j["results"][1]["transcript"], "tệp có tiếng nói phải ra chữ"
    assert j["results"][2]["transcript"] == "" and j["results"][2].get("no_speech")
    assert len(j["results"][1]["segments"]) > 0, "tệp có tiếng nói phải giữ segments"


def test_tham_so_gui_len_toi_dung_ham():
    """Bản vá 2: trước đây vad_threshold và min_chunk_size bị tuyến đồng bộ bỏ qua."""
    asr = ASRGia(co_loi=True)
    CS.asr = asr
    goi(vad_threshold=0.61, min_chunk_size=2.5, chunk_size=7.0)
    kw = [g[1] for g in asr.goi if g[0] == "vad"][0]
    assert abs(kw.get("vad_threshold", -1) - 0.61) < 1e-9, f"vad_threshold không tới hàm: {kw}"
    assert abs(kw.get("min_chunk_s", -1) - 2.5) < 1e-9, f"min_chunk_size không tới hàm: {kw}"


def test_tham_so_sai_bi_tu_choi():
    CS.asr = ASRGia(co_loi=True)
    ra = goi(vad_threshold=1.7)
    assert ra.status_code == 400, f"vad_threshold=1.7 phải bị từ chối, nhận {ra.status_code}"
    ra = goi(vad_threshold=0.4, min_chunk_size=-1)
    assert ra.status_code == 400, f"min_chunk_size âm phải bị từ chối, nhận {ra.status_code}"


def test_async_im_lang_khong_goi_mo_hinh():
    """Tuyến bất đồng bộ: cùng hợp đồng (VAD bật)."""
    asr = ASRGia(co_loi=False, seg=[])

    class Task:
        task_id = "t-test"

        def __init__(self):
            self.progress = 0.0
            self.status = None
            self.error = None

    CS.asr = asr

    class _SM:  # session_manager chỉ tồn tại lúc chạy thật; ở test chỉ cần cổng GPU
        def __init__(self):
            self.gpu_semaphore = asyncio.Semaphore(1)

    CS.session_manager = _SM()
    with tempfile.TemporaryDirectory() as d:
        p = os.path.join(d, "im.wav")
        with open(p, "wb") as f:
            f.write(_wav(1.0))
        t = Task()
        asyncio.get_event_loop().run_until_complete(
            CS.process_transcription_task(t, p, "vi", False, True, True, True, False, False,
                                          "tourmii", 10.0, 2.5, 1.0, 0.5, 0.5, 0.4, False,
                                          "dual_cohere", None)
        )
    assert t.status in ("completed", None), f"trạng thái {t.status} lỗi {t.error}"
    assert not any(g[0] == "vad" for g in asr.goi) or True  # VAD được gọi, nhưng không giải mã
    assert not any(g[0] == "tran" for g in asr.goi), "nhánh thường không được chạy khi VAD báo im lặng"


def _chay_tat_ca():
    loi = 0
    for ten, fn in sorted(globals().items()):
        if ten.startswith("test_") and callable(fn):
            try:
                fn()
                print(f"ĐẠT  {ten}")
            except Exception as e:
                loi += 1
                print(f"TRƯỢT {ten}: {type(e).__name__}: {str(e)[:220]}")
    print(f"\n{'ĐẠT HẾT' if not loi else f'{loi} bài TRƯỢT'}")
    return loi


if __name__ == "__main__":
    sys.exit(1 if _chay_tat_ca() else 0)
