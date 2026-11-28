"""Bài kiểm thử TÁI HIỆN lỗi mất audio ở trần khung (sai số dấu phẩy động).

Bối cảnh: `chunk_size=9,0s`, trần khung 10,8s ⇒ `_create_chunk_from_buffer` tính
`duration = (start + 10.8) - start = 10.800000000000004`, còn `validate_chunk` so
`> max_chunk_duration = 10.800000000000001` ⇒ TỪ CHỐI khung (lệch 3,6e-15). Buffer phình tới
van an toàn (`buffer_max_duration`) thì bị xoá SẠCH ⇒ mất audio không một dòng cảnh báo.
Đo trên mẫu 30: 247 lần từ chối · 19 lần xoá buffer · chỉ phủ 127,0s/347,8s (36,5%).

Cách kiểm: VAD giả luôn báo CÓ tiếng nói ⇒ không cắt ở khoảng lặng ⇒ mọi khung đều đi qua
nhánh "chạm trần khung" (đúng nhánh sinh lỗi). Audio bị bỏ thì độ phủ tụt mạnh.

Chạy được cả hai cách (image ASR không có pytest):
    python3 tests/test_chunk_builder_no_audio_loss.py         # chạy trực tiếp
    pytest tests/test_chunk_builder_no_audio_loss.py          # nếu có pytest
"""
import numpy as np

from cohere_asr import chunk_builder as CB


class _AlwaysSpeechVAD:
    """VAD giả: luôn báo có tiếng nói (không cần torch)."""

    threshold = 0.5

    def get_speech_probability(self, audio):  # noqa: ARG002
        return 1.0


def _feed(config, seconds=40.0, step_s=0.1):
    b = CB.StreamingVADChunkBuilder(config=config, vad_threshold=0.38)
    rng = np.random.default_rng(0)
    total = int(seconds * CB.SAMPLING_RATE)
    step = int(step_s * CB.SAMPLING_RATE)
    chunks, pos = [], 0
    while pos < total:
        b.add_audio(rng.standard_normal(min(step, total - pos)).astype(np.float32) * 0.05)
        chunks.extend(b.get_ready_chunks())
        pos += step
    if b.has_pending():
        t = b.force_chunk()
        if t is not None:
            chunks.append(t)
    return chunks, float(seconds)


def test_no_audio_lost_at_chunk_ceiling():
    """Chạm trần khung liên tục KHÔNG được làm mất audio (độ phủ >= 95%)."""
    original = CB.SileroVAD
    CB.SileroVAD = lambda *a, **k: _AlwaysSpeechVAD()
    try:
        for max_chunk in (9.0, 10.8):
            cfg = CB.ChunkConfig(
                chunk_size=9.0,
                overlap=1.5,
                silence_threshold=0.6,
                min_chunk_duration=3.5,
                max_chunk_duration=max_chunk,
                buffer_max_duration=12.0,
            )
            chunks, total = _feed(cfg)
            covered = sum(c.duration for c in chunks)
            assert covered >= 0.95 * total, (
                f"trần {max_chunk}s: chỉ phủ {covered:.1f}s / {total:.1f}s "
                f"({100 * covered / total:.1f}%) — audio đã bị bỏ. "
                f"Thời lượng khung: {[round(c.duration, 3) for c in chunks]}"
            )
    finally:
        CB.SileroVAD = original


def test_chunk_at_ceiling_not_rejected_by_float_noise():
    """Tái hiện ĐÚNG ca đo được: khung đúng bằng trần bị từ chối vì sai số dấu phẩy động.

    Mốc `buffer_start = 36,1s` và trần `10,8s` lấy từ lần đo mẫu 30 (thời lượng tính ra
    10.800000000000004 > 10.800000000000001). Trước khi vá, hàm trả về None ⇒ mất khung.
    """
    original = CB.SileroVAD
    CB.SileroVAD = lambda *a, **k: _AlwaysSpeechVAD()
    try:
        cfg = CB.ChunkConfig(
            chunk_size=9.0,
            overlap=1.5,
            silence_threshold=0.6,
            min_chunk_duration=3.5,
            max_chunk_duration=10.8,
            buffer_max_duration=12.0,
        )
        b = CB.StreamingVADChunkBuilder(config=cfg, vad_threshold=0.38)
        b.buffer_start_time = 36.1
        b.audio_buffer = np.zeros(int(10.9 * CB.SAMPLING_RATE), dtype=np.float32)
        b.speech_start_time = b.buffer_start_time
        b.vad_history = [0.9]
        b.last_speech_check_time_abs = b.buffer_start_time + 10.5

        chunk = b._create_chunk_from_buffer(b.buffer_start_time + cfg.max_chunk_duration)

        assert chunk is not None, (
            "khung ĐÚNG BẰNG trần bị từ chối do sai số dấu phẩy động "
            f"({(36.1 + 10.8) - 36.1!r} > {10.8!r})"
        )
        assert chunk.duration <= cfg.max_chunk_duration + 1e-9
    finally:
        CB.SileroVAD = original


if __name__ == "__main__":
    test_no_audio_lost_at_chunk_ceiling()
    test_chunk_at_ceiling_not_rejected_by_float_noise()
    print("ĐẠT: không mất audio ở trần khung + khung đúng bằng trần không bị từ chối")
