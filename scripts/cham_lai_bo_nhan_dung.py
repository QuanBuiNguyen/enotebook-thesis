"""Chấm lại biên bản realtime với quy tắc BỎ NHÃN ĐÚNG (bản vá 3, 2026-10-04).

Vì sao phải sửa: biên bản do Go dựng ghi nguyên văn `Người nói: <câu>` ở mỗi dòng. Quy tắc cũ chỉ xoá
`speaker[_ ]*\d+` nên bỏ sót 100% dạng tiếng Việt ⇒ mọi con số chèn/WER của đường realtime bị phồng.

Quy tắc mới:
  1) xoá nhãn ở ĐẦU DÒNG: `Người nói :` / `speaker_3:` / `SPEAKER_03`
  2) xoá nhãn còn sót GIỮA CÂU nếu có DẤU HAI CHẤM (dạng `Người nói:`) hoặc dạng `speaker_N`
     — không xoá chuỗi "người nói" trần, vì người dùng có thể nói đúng cụm đó.
In cả hai cách (cũ / mới) để thấy mức phồng, kèm WER + thay/bỏ/thêm.
"""
import json
import os
import re
import sys

sys.path.insert(0, os.environ.get("REPO", "/repo"))
from tests.test_metrics import calculate_wer, normalize_text  # noqa: E402

CU_DAU = re.compile(r"(?im)^\s*(?:người\s+nói|speaker[_\s]*\d+)\s*:?\s*")
CU_GIUA = re.compile(r"(?:người\s+nói\s*:|speaker[_\s]*\d+)", re.IGNORECASE)
CHI_SPEAKER = re.compile(r"speaker[_\s]*\d+", re.IGNORECASE)


def bo_nhan_moi(t):
    return CU_GIUA.sub(" ", CU_DAU.sub("", t or ""))


def bo_nhan_cu(t):
    return CHI_SPEAKER.sub(" ", CU_DAU.sub("", t or ""))


def tok(t):
    return normalize_text(t or "").split()


def sdi(ref, hyp):
    n, m = len(ref), len(hyp)
    if not n:
        return 0, 0, m, 0
    d = [[0] * (m + 1) for _ in range(n + 1)]
    for i in range(n + 1):
        d[i][0] = i
    for j in range(m + 1):
        d[0][j] = j
    for i in range(1, n + 1):
        for j in range(1, m + 1):
            d[i][j] = min(d[i - 1][j] + 1, d[i][j - 1] + 1,
                          d[i - 1][j - 1] + (ref[i - 1] != hyp[j - 1]))
    i, j, S, D, I = n, m, 0, 0, 0
    while i > 0 or j > 0:
        if i > 0 and j > 0 and ref[i - 1] == hyp[j - 1] and d[i][j] == d[i - 1][j - 1]:
            i, j = i - 1, j - 1
        elif i > 0 and j > 0 and d[i][j] == d[i - 1][j - 1] + 1:
            S += 1
            i, j = i - 1, j - 1
        elif i > 0 and d[i][j] == d[i - 1][j] + 1:
            D += 1
            i -= 1
        else:
            I += 1
            j -= 1
    return S, D, I, n


FLEURS = os.environ.get("FLEURS_DIR", "/f")
REF30 = os.environ.get("REF30_DIR", "/refs30")
DIRS = []
if os.path.isdir(FLEURS):
    DIRS.append({"ten": "FLEURS realtime (12 câu)", "hyp": "/app/out_rt_fleurs",
                 "ref": os.path.join(FLEURS, "ref"), "mau": list(range(1, 13))})
if os.path.isdir(REF30):
    DIRS.append({"ten": "Họp 30 mẫu realtime (5 mẫu)", "hyp": "/app/out_rt_hop",
                 "ref": REF30, "mau": [3, 7, 9, 12, 15]})
# A/B realtime: mỗi biến thể một thư mục
AB = os.environ.get("AB_DIR", "/app/ab_rt")
if os.path.isdir(AB) and os.path.isdir(FLEURS):
    for d in sorted(os.listdir(AB)):
        if os.path.isdir(os.path.join(AB, d)):
            DIRS.append({"ten": f"RT A/B {d}", "hyp": os.path.join(AB, d),
                         "ref": os.path.join(FLEURS, "ref"), "mau": [1, 2, 3, 4, 5, 6]})
for c in DIRS:
    mau = c["mau"]
    T = {"cu": 0.0, "moi": 0.0, "n": 0, "S": 0, "D": 0, "I": 0, "N": 0, "wc": 0, "wr": 0}
    for nn in mau:
        ph = os.path.join(c["hyp"], f"rt_off_{nn}.txt")
        pr = os.path.join(c["ref"], f"{nn}.txt")
        if not (os.path.exists(ph) and os.path.exists(pr)):
            continue
        hyp_raw = open(ph, encoding="utf-8").read()
        ref = open(pr, encoding="utf-8").read()
        T["cu"] += calculate_wer(normalize_text(ref), normalize_text(bo_nhan_cu(hyp_raw))).get("wer", 0.0)
        T["moi"] += calculate_wer(normalize_text(ref), normalize_text(bo_nhan_moi(hyp_raw))).get("wer", 0.0)
        r, h = tok(ref), tok(bo_nhan_moi(hyp_raw))
        S, D, I, N = sdi(r, h)
        T["S"] += S
        T["D"] += D
        T["I"] += I
        T["N"] += N
        T["wr"] += len(r)
        T["wc"] += len(h)
        T["n"] += 1
    n = max(1, T["n"])
    N = max(1, T["N"])
    print(f"{c['ten']:<34} {T['n']:>3} mẫu · WER cũ {T['cu']/n:>6.2f}% → MỚI {T['moi']/n:>6.2f}% "
          f"· thay {T['S']/N*100:>5.1f}% bỏ {T['D']/N*100:>4.1f}% THÊM {T['I']/N*100:>5.1f}% "
          f"· từ {T['wc']}/{T['wr']} = {T['wc']/max(1,T['wr'])*100:.0f}% tham chiếu")
print("XONG-CHAM-LAI")
