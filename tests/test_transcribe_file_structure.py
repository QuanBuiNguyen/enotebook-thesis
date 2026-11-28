"""Test chống tái phát cho ba lỗi đã vá ngày 2026-10-03 (docs/release-transcribe-file-2026-10-03.md).

Chỉ đọc mã nguồn `server/cohere_server.py` và kiểm CẤU TRÚC — không cần máy chủ, GPU hay CSDL:

  Bất biến 1 (lỗi thật đã đo được 2 điểm DER): bộ TÁCH GIỌNG phải nhận audio TRƯỚC khi lọc phổ, còn
    PHIÊN ÂM nhận audio SAU khi lọc phổ. Kiểm ở CẢ HAI tuyến (bất đồng bộ và `/transcribe_file`).
  Bất biến 2: khối dựng kết quả của `/transcribe_file` phải nằm TRONG vòng lặp duyệt từng tệp, và lệnh
    `append` ở mức vòng lặp (không nằm trong `if return_segments`) — nếu không thì yêu cầu nhiều tệp chỉ
    trả tệp cuối, và `return_segments=false` trả `results` rỗng.
  Bất biến 3: không gọi hàm không tồn tại `transcribe_batch` (đã gây HTTP 500 cho mọi yêu cầu nhiều tệp).
  Bất biến 4: KHÔNG BỊA nhãn người nói — không còn nhãn cứng kiểu `"SPEAKER_1"` trong mã (chú thích thì
    được), vì khi không có dữ liệu tách giọng thì nhãn phải là "chưa xác định".
  Bất biến 5: tách giọng không đòi VAD (`use_diar`, không phải `use_diar and use_vad`) — bật tắt giọng mà
    tắt VAD từng khiến mọi đoạn bị dán nhãn bịa.

Chạy:
    python3 tests/test_transcribe_file_structure.py                        # chạy như script
    python3 tests/test_transcribe_file_structure.py <đường dẫn tệp khác>   # thử trên bản cũ
    python3 -m pytest tests/test_transcribe_file_structure.py              # như test thường
Test TỰ KHOE nó đã kiểm được gì (số dòng, số phép kiểm) để không "xanh giả".
"""
import ast
import os
import re
import sys

GOC = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DUONG_MAC_DINH = os.path.join(GOC, "server", "cohere_server.py")


def kiem_tat_ca(duong, in_chi_tiet=True):
    """Chạy mọi phép kiểm trên tệp `duong`; trả về (danh sách lỗi, số phép kiểm, số dòng)."""
    if in_chi_tiet:
        print(f"Đọc: {duong}")
    src = open(duong, encoding="utf-8").read()
    dong = src.replace("\r\n", "\n").split("\n")
    if in_chi_tiet:
        print(f"   {len(dong)} dòng, {len(src)} ký tự")

    loi = []
    so_phep_kiem = [0]

    def kiem(ten, dieu_kien, chi_tiet=""):
        so_phep_kiem[0] += 1
        if dieu_kien:
            if in_chi_tiet:
                print(f"   ĐẠT  {ten}")
        else:
            loi.append(f"{ten} {chi_tiet}".strip())
            if in_chi_tiet:
                print(f"   SAI  {ten}  {chi_tiet}")

    def dong_co(chuoi):
        return [i for i, d in enumerate(dong, 1) if chuoi in d]

    # --- Chốt chống "xanh giả": tệp phải là tệp dịch vụ ASR thật ---------------------------
    kiem("tệp đúng là cohere_server.py",
         "async def transcribe_file" in src and "def process_transcription_task" in src)
    kiem("có ít nhất 1000 dòng", len(dong) > 1000, f"{len(dong)} dòng")

    # --- Bất biến 1a: tuyến bất đồng bộ -----------------------------------------------------
    copy_audio = dong_co("audio_pre_enhance = audio.copy()")
    gate_audio = dong_co("enhance_audio_spectral_gating, audio)")
    goi_diar = dong_co("_run_diarization, diar_proc, audio_pre_enhance,")
    goi_diar_cu = dong_co("_run_diarization, diar_proc, audio,")
    kiem("tuyến bất đồng bộ: có bản audio trước lọc phổ", len(copy_audio) == 1, str(copy_audio))
    kiem("tuyến bất đồng bộ: bản trước lọc phổ đứng TRƯỚC dòng lọc phổ",
         bool(copy_audio) and bool(gate_audio) and copy_audio[0] < gate_audio[0],
         f"copy={copy_audio} gate={gate_audio}")
    kiem("tuyến bất đồng bộ: tách giọng gọi bằng bản TRƯỚC lọc phổ", len(goi_diar) == 1, str(goi_diar))
    kiem("tuyến bất đồng bộ: KHÔNG còn chỗ nào gọi tách giọng bằng audio đã lọc phổ",
         not goi_diar_cu, str(goi_diar_cu))

    # --- Bất biến 1b: tuyến đồng bộ (/transcribe_file) ---------------------------------------
    copy_list = dong_co("audio_list_pre_enhance = list(audio_list)")
    gate_list = dong_co("audio_list = [enhance_audio_spectral_gating(audio) for audio in audio_list]")
    dung_list = dong_co("enumerate(audio_list_pre_enhance or audio_list)")
    kiem("tuyến đồng bộ: có bản danh sách trước lọc phổ", len(copy_list) == 1, str(copy_list))
    kiem("tuyến đồng bộ: bản trước lọc phổ đứng TRƯỚC dòng lọc phổ",
         bool(copy_list) and bool(gate_list) and copy_list[0] < gate_list[0],
         f"copy={copy_list} gate={gate_list}")
    kiem("tuyến đồng bộ: vòng lặp tách giọng dùng bản TRƯỚC lọc phổ", len(dung_list) == 1, str(dung_list))

    # --- Bất biến 3: không gọi hàm không tồn tại (kiểm LỜI GỌI, không kiểm chữ trong chú thích)
    goi_batch = [i for i, d in enumerate(dong, 1) if re.search(r"\.transcribe_batch\s*\(", d)]
    kiem("không còn GỌI `transcribe_batch` (hàm không tồn tại ⇒ 500 cho mọi yêu cầu nhiều tệp)",
         not goi_batch, f"còn ở dòng {goi_batch}")

    # --- Bất biến 4: không bịa nhãn người nói (quét HẰNG CHUỖI trong cây cú pháp) -----------
    # Dùng cây cú pháp nên bỏ qua được chú thích và chuỗi tài liệu (docstring) một cách chắc chắn.
    cay = ast.parse(src)
    id_docstring = set()
    for n in ast.walk(cay):
        if isinstance(n, (ast.Module, ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            if n.body and isinstance(n.body[0], ast.Expr) and isinstance(n.body[0].value, ast.Constant):
                id_docstring.add(id(n.body[0].value))
    nhan_bia = [c.lineno for c in ast.walk(cay)
                if isinstance(c, ast.Constant) and isinstance(c.value, str)
                and re.fullmatch(r"SPEAKER_\d+", c.value) and id(c) not in id_docstring]
    kiem("không còn nhãn người nói cứng kiểu \"SPEAKER_1\" trong mã (phải là chưa xác định)",
         not nhan_bia, f"còn ở dòng {nhan_bia}")

    # --- Bất biến 5: tách giọng không đòi VAD -----------------------------------------------
    kiem("tách giọng chạy độc lập với VAD",
         len(dong_co("if use_diar and len(audio_list) > 0:")) == 1
         and not dong_co("if use_diar and use_vad and len(audio_list) > 0:"))

    # --- Bất biến 2: cấu trúc khối dựng kết quả (kiểm bằng cây cú pháp) ---------------------
    cay = ast.parse(src)
    vong = None
    for n in ast.walk(cay):
        if isinstance(n, ast.For) and "results_batch" in dong[n.lineno - 1]:
            vong = n
            break
    kiem("tìm thấy vòng lặp duyệt results_batch", vong is not None)

    if vong is not None:
        khoi_if = [n for n in vong.body if isinstance(n, ast.If)
                   and getattr(n.test, "id", "") == "return_segments"]
        lenh_append = [n for n in vong.body if isinstance(n, ast.Expr)
                       and getattr(getattr(n.value, "func", None), "attr", "") == "append"]
        kiem("`if return_segments` nằm TRONG vòng lặp (nếu không: nhiều tệp chỉ trả tệp cuối)",
             len(khoi_if) == 1, f"tìm được {len(khoi_if)}")
        kiem("lệnh `append(results)` ở MỨC VÒNG LẶP (nếu không: return_segments=false trả rỗng)",
             len(lenh_append) == 1, f"tìm được {len(lenh_append)}")
        if lenh_append and khoi_if:
            kiem("append không nằm bên trong khối if",
                 lenh_append[0].lineno > khoi_if[0].end_lineno)

    return loi, so_phep_kiem[0], len(dong)


def test_cohere_server_structure():
    """Điểm vào cho pytest: bản mã hiện tại phải qua hết mọi phép kiểm."""
    loi, so_phep_kiem, _ = kiem_tat_ca(DUONG_MAC_DINH, in_chi_tiet=False)
    assert not loi, "cấu trúc mất bất biến: " + "; ".join(loi)
    assert so_phep_kiem >= 15, f"quá ít phép kiểm ({so_phep_kiem}) — nghi test bị rỗng"


def main():
    duong = sys.argv[1] if len(sys.argv) > 1 else DUONG_MAC_DINH
    loi, so_phep_kiem, so_dong = kiem_tat_ca(duong)
    print()
    print(f"══ {so_phep_kiem - len(loi)}/{so_phep_kiem} phép kiểm ĐẠT ({so_dong} dòng đã đọc)")
    if loi:
        print("CÁC PHÉP KIỂM SAI:")
        for t in loi:
            print("   -", t)
        return 1
    print("XONG-TEST-CAU-TRUC")
    return 0


if __name__ == "__main__":
    sys.exit(main())
