"""Test chống phình speaker: _map_speaker_ids + _next_speaker_id."""
import importlib.util
import sys

# Load trực tiếp module (bỏ qua cohere_asr/__init__ kéo torch)
spec = importlib.util.spec_from_file_location(
    'streaming_diarization', 'cohere_asr/streaming_diarization.py'
)
mod = importlib.util.module_from_spec(spec)
sys.modules['streaming_diarization'] = mod
spec.loader.exec_module(mod)

StreamingDiarization = mod.StreamingDiarization
SpeakerSegment = mod.SpeakerSegment


def make_diar(max_speakers=4):
    d = StreamingDiarization(diarization_model=None, max_speakers=max_speakers)
    return d


def test_first_run_keeps_ids():
    d = make_diar()
    segs = [SpeakerSegment(1, 0.0, 4.0), SpeakerSegment(2, 4.5, 8.0)]
    merged = d._merge_with_history(segs)
    d.speaker_history = merged
    ids = {s.speaker_id for s in merged}
    assert ids == {1, 2}, f'expected {{1,2}}, got {ids}'
    print('PASS: lần đầu giữ nguyên ID')


def test_same_speaker_no_growth():
    d = make_diar()
    d.speaker_history = [SpeakerSegment(1, 0.0, 10.0)]
    # pyannote chạy lại trên cửa sổ 8-12s, trả label cục bộ 1 cùng vùng
    new = [SpeakerSegment(1, 8.0, 12.0)]
    mapping = d._map_speaker_ids(new)
    assert mapping[1] == 1, f'expected map 1->1, got {mapping}'
    print('PASS: cùng vùng -> map về speaker cũ, không tăng ID')


def test_cap_max_speakers():
    d = make_diar(max_speakers=3)
    # History đã kín 3 speaker
    d.speaker_history = [
        SpeakerSegment(1, 0.0, 30.0),
        SpeakerSegment(2, 0.0, 30.0),
        SpeakerSegment(3, 0.0, 30.0),
    ]
    # Speaker mới hoàn toàn, không overlap, không embedding -> phải tái sử
    # dụng ID ngắn nhất (3 có duration 30 = bằng 1,2... min() trả 1 trong
    # trường hợp hòa; quan trọng là KHÔNG tạo ID 4)
    new = [SpeakerSegment(9, 100.0, 105.0)]
    mapping = d._map_speaker_ids(new)
    assert mapping[9] in {1, 2, 3}, f'phải tái sử dụng ID cũ, got {mapping}'
    assert all(v <= 3 for v in mapping.values()), f'vượt max_speakers: {mapping}'
    print(f'PASS: chạm trần max_speakers -> tái sử dụng ID (map={mapping})')


def test_overlap_relative_threshold():
    d = make_diar()
    # History speaker 1 nói 0-60s, speaker 2 nói 60-120s
    d.speaker_history = [SpeakerSegment(1, 0.0, 60.0), SpeakerSegment(2, 60.0, 120.0)]
    # Cửa sổ mới 55-65s: 5s trên speaker 1, 5s trên speaker 2 -> pyannote
    # gộp thành 1 label cục bộ. Overlap tương đối giúp chọn đúng.
    new = [SpeakerSegment(1, 55.0, 65.0)]
    mapping = d._map_speaker_ids(new)
    # 50% chồng speaker 1, 50% chồng speaker 2 — không đạt 0.35 tuyệt đối
    # cho cả hai... thực tế mỗi cái đạt 0.5 của new_duration -> chọn max
    assert mapping[1] in {1, 2}, f'phải map về 1 hoặc 2, got {mapping}'
    print(f'PASS: cửa sổ vắt qua 2 speaker -> chọn overlap cao nhất (map={mapping})')


if __name__ == '__main__':
    test_first_run_keeps_ids()
    test_same_speaker_no_growth()
    test_cap_max_speakers()
    test_overlap_relative_threshold()
    print('\nALL DIARIZATION TESTS PASS')
