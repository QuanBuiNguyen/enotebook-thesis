"""Ghép payload TCP (backend→ASR) từ pcap, bỏ mã hóa chunked, trích các trường form văn bản."""
import re
import sys
from collections import defaultdict

import dpkt


def _dechunk(rest):
    data, i = b"", 0
    while True:
        j = rest.find(b"\r\n", i)
        if j < 0:
            break
        n = int(rest[i:j].split(b";")[0] or b"0", 16)
        if n == 0:
            break
        data += rest[j + 2:j + 2 + n]
        i = j + 2 + n + 2
    return data


def form_fields(path):
    streams = defaultdict(dict)  # (sport) -> seq -> payload
    with open(path, "rb") as fh:
        for _, buf in dpkt.pcap.Reader(fh):
            eth = dpkt.ethernet.Ethernet(buf)
            ip = eth.data
            if not isinstance(ip, dpkt.ip.IP) or not isinstance(ip.data, dpkt.tcp.TCP):
                continue
            t = ip.data
            if t.data:
                streams[t.sport][t.seq] = bytes(t.data)
    out = []
    for sport, segs in streams.items():
        body = b"".join(segs[k] for k in sorted(segs))
        if b"POST /transcribe_file" not in body:
            continue
        hdr, _, rest = body.partition(b"\r\n\r\n")
        path = hdr.split(b" ")[1].decode()
        if b"chunked" in hdr.lower():
            try:
                rest = _dechunk(rest)
            except ValueError:
                # mất/trùng gói làm hỏng khung chunk: lấy giá trị nằm ngay sau dòng cỡ chunk
                got = re.findall(rb'name="([a-z_]+)"\r\n\r\n\r\n[0-9a-f]+\r\n(.*?)\r\n', rest, re.S)
                out.append({"path": path, "fallback": True,
                            "fields": [(k.decode(), v.decode("utf-8", "replace")) for k, v in got]})
                continue
        got = re.findall(rb'name="([a-z_]+)"\r\n\r\n(.*?)\r\n--', rest, re.S)
        out.append({"path": path, "fields": [(k.decode(), v.decode("utf-8", "replace")) for k, v in got
                                             if len(v) < 500]})
    return out


if __name__ == "__main__":
    import json
    print(json.dumps(form_fields(sys.argv[1]), ensure_ascii=False))
