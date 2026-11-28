#!/usr/bin/env python3
"""NHÓM 1 — nhận chữ tiếng Việt trên FLEURS (audio + bản chép chuẩn, KHÔNG cần gán nhãn người nói).

Chạy trong container một-lần (mount repo ở /repo, thư mục FLEURS ở /f, CSDL ở /data):
  docker run --rm --network host -v <repo>:/repo:ro -v <fleurs>:/f:ro \
    -v cohere_streaming_web_backend-data:/data -e CONFIG_ID=10 \
    --entrypoint python3 cohere-asr:v2.0.0 -u /repo/scripts/fleurs_cham.py

Gọi THẲNG dịch vụ ASR (http://127.0.0.1:2001/transcribe_file) với ĐÚNG bộ tham số đường tệp mà backend Go
gửi (đọc từ `user_asr_configs`), theo lô 10 tệp. Chấm: WER (thước dự án), CER (giữ dấu), thay/bỏ/thêm, và
tách riêng lỗi DẤU (thanh điệu), SỐ/ngày tháng, từ PHỦ ĐỊNH, và tên riêng (theo chữ hoa ở bản chép gốc).

Lưu ý phạm vi: FLEURS là LỜI ĐỌC, không phải audio họp ⇒ phải báo riêng, không trộn với số của đường tệp
trên audio họp.
"""
import json
import os
import re
import sqlite3
import sys
import time
import unicodedata
import urllib.request
from pathlib import Path

sys.path.insert(0, "/repo")
from tests.test_metrics import calculate_wer, normalize_text  # noqa: E402

DB = os.environ.get("ENOTEBOOK_DB", "/data/enotebook.db")
CONFIG_ID = int(os.environ.get("CONFIG_ID", "10"))
ASR = os.environ.get("ASR_URL", "http://127.0.0.1:2001/transcribe_file")
W = Path(os.environ.get("FLEURS_DIR", "/f"))
LO = int(os.environ.get("LO", "10"))
RA = Path(os.environ.get("OUT_DIR", "/app/out"))
TSV = Path(os.environ.get("TSV", "/f/test.tsv"))

PHU_DINH = {"không", "ko", "chẳng", "chưa", "đừng", "chớ", "đâu", "nào", "chả", "chứ"}
SO_TU = {"một", "hai", "ba", "bốn", "năm", "sáu", "bảy", "tám", "chín", "mười", "trăm", "nghìn",
         "triệu", "tỷ", "tỉ", "không", "linh", "lẻ", "mươi", "chục"}


def khong_dau(s):
    s = unicodedata.normalize("NFD", s)
    s = "".join(c for c in s if unicodedata.category(c) != "Mn")
    return unicodedata.normalize("NFC", s.replace("đ", "d").replace("Đ", "D"))


def tok(s):
    return normalize_text(s or "").split()


def edit(ref, hyp):
    """Trả (S, D, I, N, các cặp thay-thế) bằng Levenshtein trên từ."""
    n, m = len(ref), len(hyp)
    d = [[0] * (m + 1) for _ in range(n + 1)]
    for i in range(n + 1):
        d[i][0] = i
    for j in range(m + 1):
        d[0][j] = j
    for i in range(1, n + 1):
        for j in range(1, m + 1):
            d[i][j] = min(d[i - 1][j] + 1, d[i][j - 1] + 1,
                          d[i - 1][j - 1] + (ref[i - 1] != hyp[j - 1]))
    i, j, S, D, I, cap = n, m, 0, 0, 0, []
    while i > 0 or j > 0:
        if i > 0 and j > 0 and ref[i - 1] == hyp[j - 1] and d[i][j] == d[i - 1][j - 1]:
            i, j = i - 1, j - 1
        elif i > 0 and j > 0 and d[i][j] == d[i - 1][j - 1] + 1:
            S += 1
            cap.append((ref[i - 1], hyp[j - 1]))
            i, j = i - 1, j - 1
        elif i > 0 and d[i][j] == d[i - 1][j] + 1:
            D += 1
            cap.append((ref[i - 1], ""))
            i -= 1
        else:
            I += 1
            cap.append(("", hyp[j - 1]))
            j -= 1
    return S, D, I, n, cap


def cer(ref_s, hyp_s):
    a, b = ref_s or "", hyp_s or ""
    if not a:
        return 0.0, len(b)
    prev = list(range(len(b) + 1))
    for i, ca in enumerate(a, 1):
        cur = [i]
        for j, cb in enumerate(b, 1):
            cur.append(min(prev[j] + 1, cur[j - 1] + 1, prev[j - 1] + (ca != cb)))
        prev = cur
    return prev[-1] / len(a), prev[-1]


def truong_cau_hinh():
    """Đọc cấu hình ASR của người dùng và dựng ĐÚNG bộ trường backend Go gửi (meeting_handler.go).
    EP="use_enhancement=true,use_diarization=false" để A/B từng tham số."""
    ep = {}
    for ph in os.environ.get("EP", "").split(","):
        if "=" in ph:
            k, v = ph.split("=", 1)
            ep[k.strip()] = v.strip()
    con = sqlite3.connect(DB)
    con.row_factory = sqlite3.Row
    row = con.execute("select * from user_asr_configs where id = ?", (CONFIG_ID,)).fetchone()
    con.close()
    if not row:
        raise SystemExit(f"không thấy cấu hình ASR id={CONFIG_ID}")
    c = dict(row)

    def b(k, dv=False):
        v = c.get(k)
        return "true" if (dv if v is None else bool(v)) else "false"

    def f(k, dv=0.0):
        v = c.get(k)
        return f"{dv if v is None else float(v):.1f}"

    def i(k, dv=0):
        v = c.get(k)
        return f"{dv if v is None else int(v)}"

    truong = [
        ("language", str(c.get("language") or "vi")),
        ("phrase_list", str(c.get("phrase_list") or "")),
        ("use_diarization", b("use_diarization", False)),
        ("use_vad", b("use_vad")),
        ("use_dedup", b("use_dedup")),
        ("use_enhancement", b("use_enhancement")),
        ("use_webrtc_ns", b("use_webrtc_ns")),
        ("use_spectral_gating", b("use_spectral_gating")),
        ("use_postprocess", b("use_postprocess")),
        ("postprocess_model", str(c.get("postprocess_model") or "tourmii")),
        ("use_dual_model", b("use_dual_model")),
        ("dual_model_strategy", str(c.get("dual_model_strategy") or "dual_cohere")),
        ("vad_threshold", f"{float(c.get('vad_threshold') or 0.5):.2f}"),
        ("chunk_size", f("chunk_size")),
        ("min_chunk_size", f("min_chunk_size")),
        ("chunk_overlap", f("chunk_overlap")),
        ("silence_threshold", f("silence_threshold")),
        ("buffer_max_duration", f("buffer_max_duration")),
        ("force_commit_timeout", f("force_commit_timeout")),
        ("dedup_overlap", f("dedup_overlap")),
        ("min_speakers", i("min_speakers", 1)),
        ("max_speakers", i("max_speakers", 4)),
        ("punctuation", "true"),
    ]
    if ep:
        truong = [(k, ep.get(k, v)) for k, v in truong]
        for k, v in ep.items():  # tham số chưa có trong danh sách thì thêm vào
            if k not in [x[0] for x in truong]:
                truong.append((k, v))
    return truong


def goi_lo(ds, truong):
    """Gửi một lô tệp (multipart `files`) tới dịch vụ ASR."""
    b = "----fle" + os.urandom(6).hex()
    out = b""
    for p in ds:
        out += (f"--{b}\r\nContent-Disposition: form-data; name=\"files\"; filename=\"{p.name}\"\r\n"
                "Content-Type: audio/wav\r\n\r\n").encode()
        out += p.read_bytes() + b"\r\n"
    for k, v in truong:
        out += f"--{b}\r\nContent-Disposition: form-data; name=\"{k}\"\r\n\r\n{v}\r\n".encode()
    out += f"--{b}--\r\n".encode()
    req = urllib.request.Request(ASR, data=out, method="POST",
                                 headers={"Content-Type": "multipart/form-data; boundary=" + b})
    with urllib.request.urlopen(req, timeout=1800) as r:
        return json.loads(r.read().decode())


def main():
    RA.mkdir(parents=True, exist_ok=True)
    # bản chép GỐC (có chữ hoa/dấu câu) để soi tên riêng
    goc = {}
    if TSV.exists():
        for ln in TSV.read_text(encoding="utf-8").splitlines()[1:]:
            parts = ln.split("\t")
            if len(parts) >= 4:
                goc[normalize_text(parts[3])] = parts[2]
    truong = truong_cau_hinh()
    print("Tham số gửi dịch vụ (đúng đường tệp):", dict(truong), flush=True)

    ds = sorted((W / "wav").glob("*.wav"), key=lambda p: int(p.stem) if p.stem.isdigit() else 0)
    ds = [p for p in ds if p.stem.isdigit() and (W / "ref" / f"{p.stem}.txt").exists()]
    print(f"{len(ds)} tệp · lô {LO}", flush=True)
    kq, t0 = [], time.time()
    for k in range(0, len(ds), LO):
        lo = ds[k:k + LO]
        try:
            j = goi_lo(lo, truong)
        except Exception as e:
            print(f"   lô {k//LO+1}: LỖI {str(e)[:90]}", flush=True)
            continue
        for r in j.get("results", []):
            ten = Path(r.get("filename", "")).stem
            kq.append({"ten": ten, "hyp": (r.get("transcript") or "").strip(),
                       "giay": r.get("duration_sec"), "thoi_gian_xu_ly": j.get("processing_time_sec")})
        print(f"   lô {k//LO+1}/{(len(ds)+LO-1)//LO}: {len(kq)} tệp · {time.time()-t0:.0f}s", flush=True)

    ten_bien = os.environ.get("TEN", "A_goc")
    (RA / f"fleurs_hyp_{ten_bien}.json").write_text(json.dumps(kq, ensure_ascii=False, indent=1),
                                                    encoding="utf-8")
    # ─── chấm ───
    T = {"n": 0, "S": 0, "D": 0, "I": 0, "N": 0, "cer_loi": 0, "cer_ky_tu": 0, "wer_tb": 0.0,
         "dau_loi": 0, "dau_tong": 0, "so_loi": 0, "so_tong": 0, "phu_loi": 0, "phu_tong": 0,
         "ten_loi": 0, "ten_tong": 0, "gy": 0.0, "tg": 0.0}
    vd = {"dau": [], "ten": [], "so": []}
    for it in kq:
        p = W / "ref" / f"{it['ten']}.txt"
        if not p.exists():
            continue
        ref_s, hyp_s = p.read_text(encoding="utf-8").strip(), it["hyp"]
        ref, hyp = tok(ref_s), tok(hyp_s)
        T["n"] += 1
        T["wer_tb"] += calculate_wer(normalize_text(ref_s), normalize_text(hyp_s)).get("wer", 0.0)
        T["cer_loi"] += cer(normalize_text(ref_s), normalize_text(hyp_s))[1]
        T["cer_ky_tu"] += len(normalize_text(ref_s))
        S, D, I, N, cap = edit(ref, hyp)
        T["S"] += S
        T["D"] += D
        T["I"] += I
        T["N"] += N
        raw = goc.get(normalize_text(ref_s), "")
        raw_w = raw.split()
        for a, bb in cap:
            if a and bb and khong_dau(a) == khong_dau(bb):
                T["dau_loi"] += 1
                if len(vd["dau"]) < 6:
                    vd["dau"].append(f"{a} → {bb}")
            if (a and (re.search(r"\d", a) or a in SO_TU)) or (bb and re.search(r"\d", bb)):
                T["so_loi"] += 1
                if len(vd["so"]) < 6:
                    vd["so"].append(f"{a or '(thiếu)'} → {bb or '(mất)'}")
            if a in PHU_DINH:
                T["phu_loi"] += 1
        for w in ref:
            if re.search(r"\d", w) or w in SO_TU:
                T["so_tong"] += 1
            if w in PHU_DINH:
                T["phu_tong"] += 1
        # tên riêng (proxy): từ viết HOA ở bản chép gốc, trừ đầu câu
        for idx, w in enumerate(raw_w):
            if idx == 0 or not w[:1].isupper():
                continue
            T["ten_tong"] += 1
            nw = normalize_text(w)
            if nw not in hyp:
                T["ten_loi"] += 1
                if len(vd["ten"]) < 6:
                    vd["ten"].append(w)
        T["gy"] += float(it.get("giay") or 0.0)
        T["tg"] += float(it.get("thoi_gian_xu_ly") or 0.0)

    N = max(1, T["N"])
    print("\n" + "=" * 74, flush=True)
    print(f"FLEURS vi_vn · {T['n']} câu · {T['gy']:.0f} giây audio · {T['N']} từ tham chiếu")
    print(f"  WER trung bình câu : {T['wer_tb']/max(1,T['n']):.2f}%")
    print(f"  Gộp theo từ        : {(T['S']+T['D']+T['I'])/N*100:.2f}%  "
          f"(thay {T['S']/N*100:.2f}% · bỏ {T['D']/N*100:.2f}% · thêm {T['I']/N*100:.2f}%)")
    print(f"  CER (giữ dấu)      : {T['cer_loi']/max(1,T['cer_ky_tu'])*100:.2f}%  ({T['cer_loi']}/{T['cer_ky_tu']} ký tự)")
    print(f"  Lỗi DẤU (thanh điệu, cùng chữ không dấu): {T['dau_loi']} lần  "
          f"({T['dau_loi']/max(1,T['S']+T['D']+T['I'])*100:.1f}% trong tổng lỗi)")
    print(f"  Số/ngày tháng      : sai {T['so_loi']} / {T['so_tong']} từ")
    print(f"  Từ PHỦ ĐỊNH        : sai {T['phu_loi']} / {T['phu_tong']} từ")
    print(f"  Tên riêng (proxy)  : hụt {T['ten_loi']} / {T['ten_tong']} từ viết hoa")
    print(f"  Ví dụ lỗi DẤU     : {' · '.join(vd['dau']) or '—'}")
    print(f"  Ví dụ lỗi SỐ      : {' · '.join(vd['so']) or '—'}")
    print(f"  Ví dụ tên riêng   : {' · '.join(vd['ten']) or '—'}")
    if T["tg"]:
        print(f"  Chi phí            : {T['gy']/max(1e-9,T['tg']):.1f}× thời gian thực")
    print("XONG-NHOM1")


if __name__ == "__main__":
    main()
