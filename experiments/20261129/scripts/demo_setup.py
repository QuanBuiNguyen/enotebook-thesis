#!/usr/bin/env python3
"""Mục 8: thư mục "Demo hội đồng" — đổi tên các cuộc họp A01 đã có (không tạo tác vụ ASR mới), hiệu đính thật
(theo văn bản chuẩn đã duyệt) và tạo tóm tắt. Ghi nhật ký vào demo/demo_setup.json."""
import json
import sqlite3
import sys
import time
from pathlib import Path

sys.path.insert(0, "/home/ptpm/thesis_transfer/thesis_software_tests_20261129")
import kt_lib as K  # noqa: E402

OUT = Path(__file__).resolve().parents[1] / "demo"
DB = "file:/var/lib/docker/volumes/cohere_streaming_web_backend-data/_data/enotebook.db?mode=ro"
a = K.admin()
log = {}
fl = a.req("GET", "/api/folders").json()["folders"]
fid = next((f["id"] for f in fl if f["name"] == "Demo hội đồng"), None)
if fid is None:
    a.req("POST", "/api/folders", json={"name": "Demo hội đồng"})
    fid = next(f["id"] for f in a.req("GET", "/api/folders").json()["folders"] if f["name"] == "Demo hội đồng")
log["folder_id"] = fid
MEET = {
    1287: "Demo 1 — Hội nghị A01 (15 phút): phiên âm từ tệp",
    1263: "Demo 2 — Hội nghị A01: họp trực tiếp, sau đó phiên âm lại",
    1264: "Demo 3 — Hội nghị A01: đã hiệu đính, có lịch sử phiên bản",
    1288: "Demo 4 — Hội nghị A01: tóm tắt có trích dẫn và việc cần làm",
}
for mid, title in MEET.items():
    r = a.req("PUT", f"/api/meetings/{mid}", json={"title": title, "description": "Dữ liệu thử: hội nghị công khai A01, bản chuẩn đã duyệt."})
    log[f"rename_{mid}"] = r.status_code
r = a.req("PUT", f"/api/folders/{fid}/meetings", json={"ids": list(MEET)})
log["assign"] = K.rec(r)
# hiệu đính thật trên 1264 theo văn bản chuẩn (reference_approved_0_900.txt)
FIX = {1: "Kính thưa đồng chí Tô Lâm, Tổng Bí thư Ban Chấp hành Trung ương Đảng Cộng sản Việt Nam, Chủ tịch nước Cộng hòa xã hội chủ nghĩa Việt Nam.",
       2: "Kính thưa các đồng chí Ủy viên Bộ Chính trị, nguyên Ủy viên Bộ Chính trị, Ủy viên Ban Bí thư, nguyên Ủy viên Ban Bí thư."}
tid = sqlite3.connect(DB, uri=True).execute("select id from transcripts where meeting_id=1264").fetchone()[0]
segs = a.req("GET", "/api/transcription/1264").json()["segments"]
for i, txt in FIX.items():
    if segs[i]["text"] != txt:
        r = a.req("POST", "/api/correction/segment", json={"transcript_id": tid, "segment_index": i, "text": txt})
        log[f"fix_seg{i}"] = r.status_code
        time.sleep(1)
if "--summary" in sys.argv:
    t0 = time.time()
    r = a.req("POST", "/api/meetings/1288/summary", headers={"Accept": "application/json"}, timeout=600)
    log["summary_1288"] = {"status": r.status_code, "s": round(time.time() - t0, 1)}
(OUT / "demo_setup.json").write_text(json.dumps(log, ensure_ascii=False, indent=1), encoding="utf-8")
print(json.dumps(log, ensure_ascii=False)[:800])
