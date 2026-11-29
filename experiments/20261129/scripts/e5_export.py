#!/usr/bin/env python3
"""E5 — kiểm xuất và tóm tắt trên các cuộc họp thử (chỉ đọc).

1. JSON: GET /api/transcription/:id so với hàng `transcripts` trong CSDL (đọc mode=ro): segments giống hệt?
2. DOCX: GET /api/meetings/:id/export, đọc bằng python-docx. Mỗi segment đã lưu (chuẩn hóa VN-EVAL-2)
   có xuất hiện theo đúng thứ tự trong văn bản DOCX (chuẩn hóa) không; tên người nói có trong DOCX không.
3. Phiên bản: GET /api/meetings/:id/revisions?format=json (số phiên bản, nguồn, số segment).
4. Tóm tắt: hàng `meeting_ai_summaries` mới nhất. Chỉ kiểm có kết quả và trích dẫn hợp lệ:
   segment_index nằm trong [0, số segment) và câu trích (quote) xuất hiện trong segment đó
   (so khớp sau chuẩn hóa; ghi cả tỉ lệ khớp mờ rapidfuzz.partial_ratio). Không chấm chất lượng tóm tắt.
Dùng: e5_export.py <meeting_id>...
"""
import io
import json
import sqlite3
import sys
from pathlib import Path

import docx
from rapidfuzz import fuzz

sys.path.insert(0, str(Path(__file__).resolve().parent))
import exp_lib as L  # noqa: E402

DB = "/var/lib/docker/volumes/cohere_streaming_web_backend-data/_data/enotebook.db"
norm = L.vn_eval2.normalize


def ro():
    return sqlite3.connect(f"file:{DB}?mode=ro", uri=True)


def check(mid):
    out = {"meeting_id": mid}
    api = L.api("GET", f"/api/transcription/{mid}").json()
    segs = api.get("segments") or []
    with ro() as c:
        row = c.execute("select segments, text from transcripts where meeting_id=? order by id limit 1", (mid,)).fetchone()
        sums = c.execute("select * from meeting_ai_summaries where meeting_id=? order by id desc limit 1", (mid,))
        cols = [d[0] for d in sums.description]
        srow = sums.fetchone()
    db_segs = json.loads(row[0]) if row and row[0] else []
    out["json"] = {"n_segments_api": len(segs), "n_segments_db": len(db_segs), "identical": segs == db_segs}
    # DOCX
    r = L.api("GET", f"/api/meetings/{mid}/export")
    out["docx_http"] = r.status_code
    d = docx.Document(io.BytesIO(r.content))
    paras = [p.text for p in d.paragraphs]
    for t in d.tables:
        for rr in t.rows:
            for cell in rr.cells:
                paras.append(cell.text)
    dtext = norm("\n".join(paras))
    pos, found, missing = 0, 0, []
    for i, s in enumerate(segs):
        q = norm(s.get("text") or "")
        if not q:
            continue
        k = dtext.find(q, pos)
        if k >= 0:
            found += 1
            pos = k + len(q)
        else:
            missing.append(i)
    speakers = sorted({s.get("speaker") for s in segs if s.get("speaker")})
    raw = "\n".join(paras)
    (L.EXP / "logs" / f"E5_export_{mid}.docx").write_bytes(r.content)
    out["docx"] = {"bytes": len(r.content), "n_paragraphs": len(d.paragraphs),
                   "segments_found_in_order": found, "segments_nonempty": sum(1 for s in segs if norm(s.get('text') or '')),
                   "missing_segment_idx": missing[:20],
                   "speaker_labels": {sp: (sp in raw) for sp in speakers}}
    rv = L.api("GET", f"/api/meetings/{mid}/revisions?format=json").json()
    out["revisions"] = [{k: v for k, v in x.items() if k != "snapshot_text"} for x in rv.get("revisions", [])]
    # tóm tắt
    if srow:
        sd = dict(zip(cols, srow))
        jl = lambda k: json.loads(sd[k]) if sd.get(k) else []  # noqa: E731
        payload = {"key_points": jl("key_points_json")}
        cites = jl("citations_json")
        chk = []
        for ct in cites:
            idx = ct.get("segment_index")
            ok_idx = isinstance(idx, int) and 0 <= idx < len(segs)
            seg = norm(segs[idx]["text"]) if ok_idx else ""
            qn = norm(ct.get("quote") or "")
            chk.append({"segment_index": idx, "index_in_range": ok_idx, "quote_exact_in_segment": bool(qn) and qn in seg,
                        "partial_ratio": round(fuzz.partial_ratio(qn, seg), 1) if ok_idx else None})
        out["summary"] = {"exists": True, "model": sd.get("model"), "review_status": sd.get("review_status"),
                          "overview_chars": len(sd.get("overview") or ""), "transcript_revision": sd.get("transcript_revision"),
                          "unverified_quotes": sd.get("unverified_quotes"), "rejected_citations": sd.get("rejected_citations"),
                          "n_key_points": len((payload or {}).get("key_points") or []),
                          "n_citations": len(cites), "citations": chk}
    else:
        out["summary"] = {"exists": False}
    return out


if __name__ == "__main__":
    res = [check(int(m)) for m in sys.argv[1:]]
    (L.EXP / "logs" / "E5_export_summary_checks.json").write_text(json.dumps(res, ensure_ascii=False, indent=1))
    for r in res:
        s = r["summary"]
        print(r["meeting_id"], "json", r["json"], "docx", {k: r["docx"][k] for k in ("segments_found_in_order", "segments_nonempty", "speaker_labels")},
              "rev", len(r["revisions"]), "summary", s.get("exists"), s.get("n_citations"),
              [(c["index_in_range"], c["quote_exact_in_segment"], c["partial_ratio"]) for c in s.get("citations", [])])
