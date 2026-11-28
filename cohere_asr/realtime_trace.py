"""Ghi vết văn bản theo TỪNG TẦNG của đường realtime — mặc định TẮT.

Mục đích (docs/ke-hoach-sua-asr-2026-10-04.md, bản vá 3): khi một phiên realtime sinh chữ THỪA, cần biết
tầng nào sinh ra nó: mô hình → khử trùng lặp → hậu xử lý → chốt token → gửi WebSocket → (Go lưu CSDL).
Chỉ GHI, không sửa gì; tắt thì chi phí bằng 0 (một lần đọc biến môi trường).

Bật:  ENOTEBOOK_RT_TRACE=1            (toàn tiến trình)
      ENOTEBOOK_RT_TRACE_DIR=/app/logs/rt_trace   (mặc định)

Mỗi phiên một tệp `<dir>/rt_<session>.jsonl`, mỗi dòng một mốc:
  {"t": giờ, "phien": session, "tang": tên tầng, "so_tu": n, "van_ban": "...",
   "doan": [{"start","end","text"}], "them": {...}}

QUY TẮC: gọi `ghi()` TRƯỚC khi tầng sau sửa `seg.text` tại chỗ — nếu không, bản ghi của tầng trước bị
tầng sau viết đè và phép so từng tầng mất giá trị.
"""
import json
import os
import threading
import time
from datetime import datetime

_lock = threading.Lock()
_bat = False
_dir = None
_da_tao = set()


def _doc_bat():
    return os.environ.get("ENOTEBOOK_RT_TRACE", "0") == "1"


def mo():
    """Đọc lại công tắc + thư mục (gọi ở đầu mỗi phiên). Trả True nếu đang bật."""
    global _bat, _dir
    _bat = _doc_bat()
    _dir = os.environ.get("ENOTEBOOK_RT_TRACE_DIR", "/app/logs/rt_trace")
    if _bat:
        try:
            os.makedirs(_dir, exist_ok=True)
        except Exception:
            _bat = False  # không ghi được thì thôi, không làm hỏng phiên
    return _bat


def dang_bat() -> bool:
    return _bat


def _rut_gon_seg(segs):
    ra = []
    for s in (segs or []):
        try:
            ra.append({
                "start": round(float(getattr(s, "start", 0.0)), 3),
                "end": round(float(getattr(s, "end", 0.0)), 3),
                "text": getattr(s, "text", "") or "",
            })
        except Exception:
            ra.append({"text": str(s)[:200]})
    return ra


def ghi(tang, phien=None, chunks=None, segs=None, van_ban=None, them=None):
    """Ghi một mốc. Không bao giờ ném lỗi ra ngoài (chẩn đoán không được làm hỏng phiên)."""
    if not _bat:
        return
    try:
        if van_ban is None and segs:
            van_ban = " ".join((getattr(s, "text", "") or "") for s in segs)
        ban_ghi = {
            "t": datetime.now().isoformat(timespec="milliseconds"),
            "phien": str(phien or ""),
            "tang": tang,
            "so_tu": len((van_ban or "").split()),
            "van_ban": van_ban or "",
        }
        if segs is not None:
            ban_ghi["doan"] = _rut_gon_seg(segs)
        if chunks:
            try:
                ban_ghi["khoang_mau"] = [
                    [int(c.start_sample), int(c.end_sample)] for c in chunks
                ]
            except Exception:
                ban_ghi["khoang_mau"] = [[getattr(c, "start_time", None),
                                          getattr(c, "end_time", None)] for c in chunks]
        if them:
            ban_ghi["them"] = them
        ten = os.path.join(_dir, f"rt_{str(phien or 'khong-phien')[:40]}.jsonl")
        with _lock:
            with open(ten, "a", encoding="utf-8") as f:
                f.write(json.dumps(ban_ghi, ensure_ascii=False) + "\n")
    except Exception:
        pass
