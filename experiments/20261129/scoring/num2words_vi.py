"""Đổi chữ số ra chữ tiếng Việt cho PHÉP CHẤM PHỤ (exploratory). Không thay VN-EVAL-2 (bản khóa giữ chữ số).

Quy tắc (cố định, ghi trong summary.md):
1. Số có dấu chấm ngăn nghìn `2.725.229` → số nguyên 2725229. Số thập phân dấu phẩy `3,5` → "ba phẩy năm".
2. `%` sau số → "phần trăm".
3. Đọc số nguyên theo nhóm 3 chữ số với đơn vị nghìn / triệu / tỷ:
   - nhóm khác 0 đứng sau nhóm đầu đọc đủ hàng trăm ("không trăm") và "linh" khi hàng chục = 0;
   - 10–19: "mười", "mười một", …, 15 → "mười lăm";
   - hàng chục ≥ 2: "<chục> mươi"; đơn vị 1 → "mốt", 4 → "tư", 5 → "lăm";
   - 0 → "không".
   Ví dụ: 15 → mười lăm; 31 → ba mươi mốt; 2026 → hai nghìn không trăm hai mươi sáu; 105 → một trăm linh năm.
4. Áp cho CẢ văn bản chuẩn và văn bản hệ thống, rồi chuẩn hóa VN-EVAL-2 như thường.
"""
import re

D = ["không", "một", "hai", "ba", "bốn", "năm", "sáu", "bảy", "tám", "chín"]


def _read3(n, full):
    h, t, u = n // 100, (n // 10) % 10, n % 10
    w = []
    if full or h:
        w += [D[h], "trăm"]
    if t == 0:
        if u:
            if full or h:
                w.append("linh")
            w.append(D[u])
    elif t == 1:
        w.append("mười")
        if u:
            w.append("lăm" if u == 5 else D[u])
    else:
        w += [D[t], "mươi"]
        if u:
            w.append({1: "mốt", 4: "tư", 5: "lăm"}.get(u, D[u]))
    return w


def read_int(n):
    if n == 0:
        return "không"
    units = ["", "nghìn", "triệu", "tỷ"]
    groups = []
    while n:
        groups.append(n % 1000)
        n //= 1000
    words, started = [], False
    for i in range(len(groups) - 1, -1, -1):
        g = groups[i]
        if g == 0:
            continue
        words += _read3(g, full=started)
        if units[i % 4]:
            words.append(units[i % 4])
        if i >= 4:  # nghìn tỷ trở lên: đủ cho dữ liệu này
            words.append("tỷ")
        started = True
    return " ".join(words)


def verbalize(text):
    text = re.sub(r"(\d+)\s*%", r"\1 phần trăm", text)
    text = re.sub(r"\b(\d+),(\d+)\b", lambda m: f"{read_int(int(m.group(1)))} phẩy {' '.join(D[int(c)] for c in m.group(2))}"
                  if len(m.group(2)) <= 2 else m.group(0), text)
    text = re.sub(r"\d{1,3}(?:\.\d{3})+(?!\d)", lambda m: read_int(int(m.group(0).replace(".", ""))), text)
    text = re.sub(r"\d+", lambda m: read_int(int(m.group(0))), text)
    return text


if __name__ == "__main__":
    cases = {"15": "mười lăm", "31": "ba mươi mốt", "10": "mười", "2026": "hai nghìn không trăm hai mươi sáu",
             "105": "một trăm linh năm", "24": "hai mươi tư", "2.725.229":
             "hai triệu bảy trăm hai mươi lăm nghìn hai trăm hai mươi chín", "3,5": "ba phẩy năm",
             "0": "không", "1000000": "một triệu", "1989": "một nghìn chín trăm tám mươi chín", "50%": "năm mươi phần trăm"}
    for k, v in cases.items():
        assert verbalize(k) == v, (k, verbalize(k), v)
    print("ok", len(cases))
