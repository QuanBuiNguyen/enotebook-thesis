"""LocalAgreement-2 — chính sách chốt câu kiểu "hai giả thuyết cùng đồng ý".

Nguồn: Liu et al., Interspeech 2020 (Low-Latency Sequence-to-Sequence … by Partial Hypothesis
Selection); Macháček et al., arXiv:2307.14743 (Whisper-Streaming) áp cho model offline bất kỳ.

Ý tưởng: KHÔNG chốt theo đồng hồ/khoảng lặng. Phiên âm lại một cửa sổ audio ĐANG LỚN DẦN; mỗi lần
so giả thuyết mới với giả thuyết trước trên CÙNG cửa sổ, chỉ CHỐT phần TIỀN TỐ CHUNG; phần chưa
đồng thuận để lần sau. Nhờ vậy điểm chốt bám theo nội dung (mô hình tự "nhất trí" mới chốt), tránh
cắt giữa từ như cắt theo đồng hồ.

Module này chỉ chứa: (1) so tiền tố chung có chuẩn hoá; (2) máy trạng thái cửa sổ (chốt bao nhiêu
từ, cắt audio tới mốc nào) — KHÔNG phụ thuộc torch/model nên test được ở mọi nơi.
"""
from __future__ import annotations

import re
import unicodedata
from dataclasses import dataclass, field
from typing import List, Optional, Sequence, Tuple


def norm_word(w: str) -> str:
    """Chuẩn hoá để so tiền tố: bỏ hoa/thường, bỏ dấu câu cuối từ, bỏ dấu tiếng Việt."""
    w = (w or "").strip().strip('.,!?;:"\'()[]{}…—–-').lower()
    w = unicodedata.normalize("NFKD", w)
    return "".join(c for c in w if not unicodedata.combining(c))


def common_prefix_len(a: Sequence[str], b: Sequence[str], max_n: Optional[int] = None) -> int:
    """Độ dài tiền tố CHUNG của hai dãy từ (so bằng `norm_word`)."""
    n = min(len(a), len(b))
    if max_n is not None:
        n = min(n, max_n)
    i = 0
    while i < n and norm_word(a[i]) == norm_word(b[i]):
        i += 1
    return i


@dataclass
class SegmentSpan:
    """Một đoạn máy cắt từ model: text + mốc thời gian (giây, trên trục phiên)."""

    text: str
    start: float
    end: float


@dataclass
class LocalAgreementState:
    committed: str = ""
    pending: str = ""
    #: số từ đã chốt TÍNH TỪ ĐẦU CỬA SỔ HIỆN TẠI (mốc so tiền tố, không đếm lặp)
    committed_words: int = 0
    #: tổng số từ đã chốt trong cả phiên (để thống kê)
    total_committed_words: int = 0
    last_hypothesis: List[str] = field(default_factory=list)
    #: mốc thời gian (trục phiên) của lần chốt gần nhất — audio trước mốc này đã chốt xong.
    committed_until: float = 0.0
    #: đoạn VỪA chốt ở lần update gần nhất: (text, start, end) — để tầng trên gửi kèm mốc thời gian
    #: (server cắt đoạn theo mốc người nói nên cần đúng start/end).
    last_commit: Optional[Tuple[str, float, float]] = None
    #: mốc thời gian từng từ của giả thuyết gần nhất (để chốt nốt phần chờ khi kết thúc phiên).
    last_hypothesis_spans: List[Tuple[float, float]] = field(default_factory=list)
    updates: int = 0
    agreements: int = 0


class LocalAgreementCommitter:
    """Máy trạng thái LocalAgreement-2 cho một phiên.

    Cách dùng:
        st = LocalAgreementCommitter()
        # mỗi lần phiên âm cửa sổ [window_start, now]:
        committed_new, pending = st.update(segments)
        # -> dùng committed_new để gửi UI; nếu st.committed_until tiến thì cắt audio tới mốc đó
        #    rồi gọi st.start_new_window() vì cửa sổ mới bắt đầu lại từ sau mốc cắt.
    """

    def __init__(self, max_hypothesis_words: int = 400) -> None:
        self.state = LocalAgreementState()
        self.max_hypothesis_words = max_hypothesis_words

    def start_new_window(self, kept_committed_words: int = 0) -> None:
        """Cửa sổ audio đã bị cắt: neo so tiền tố đặt lại theo số từ ĐÃ CHỐT còn nằm trong audio giữ lại.

        `kept_committed_words`: số từ đã chốt mà audio của chúng VẪN còn trong cửa sổ mới (từ nằm
        trong đoạn bị cắt một phần). Nhờ vậy lần phiên âm sau đồng thuận lại phần đó nhưng KHÔNG
        chốt lặp.
        """
        st = self.state
        st.last_hypothesis = []
        st.committed_words = max(0, kept_committed_words)
        st.pending = ""

    def cut_plan(self, segments: Sequence[SegmentSpan]) -> Tuple[float, int]:
        """Tính mốc CẮT audio an toàn cho trạng thái hiện tại: (mốc giây, số từ chốt còn giữ lại).

        Mốc cắt = vị trí kết thúc ƯỚC LƯỢNG của từ chốt cuối cùng (ước lượng thấp, còn dư audio
        cũng không sao — phiên âm lại rồi bỏ qua nhờ neo). Neo giữ 1 từ cuối vì từ đó có thể nằm
        vắt qua mốc cắt.
        """
        st = self.state
        if st.committed_words <= 0:
            return 0.0, 0
        spans: List[Tuple[float, float]] = []
        for seg in segments:
            spans.extend([(seg.start, seg.end)] * len((seg.text or "").split()))
        if not spans:
            return st.committed_until, 1
        # Cắt LÙI 0,4s so với mốc ước lượng: bảo đảm từ chốt cuối cùng còn nguyên trong cửa sổ mới
        # (neo 1 từ mới có nghĩa) và không cắt vào đầu từ chưa chốt kế tiếp. Ước lượng nội suy có sai
        # số cỡ một phần tư từ, nên biên an toàn 0,4s là dư.
        return max(0.0, st.committed_until - 0.4), 1
        cut_time = spans[n][0]
        kept = sum(1 for i in range(min(n, len(spans))) if spans[i][0] >= cut_time)
        return max(cut_time, st.committed_until), kept

    # ── phần lõi ─────────────────────────────────────────────────────────
    def update(self, segments: Sequence[SegmentSpan]) -> Tuple[str, str]:
        """Nhận phiên âm mới của cửa sổ hiện tại; trả (từ vừa chốt, phần đang chờ).

        Chốt ĐƠN ĐIỆU: mỗi lần chỉ chốt thêm phần vượt qua mốc đã chốt của cửa sổ này
        (`committed_words`), không bao giờ chốt lặp lại tiền tố cũ.
        """
        hyp_words: List[str] = []
        word_starts: List[float] = []
        word_ends: List[float] = []
        for seg in segments:
            words = (seg.text or "").split()
            c = max(1, len(words))
            for j, w in enumerate(words):
                hyp_words.append(w)
                word_starts.append(seg.start + (seg.end - seg.start) * j / c)
                # Ước lượng TUYẾN TÍNH vị trí kết thúc của từng từ trong đoạn (model chỉ trả mốc đoạn).
                # Thà ước lượng THẤP (còn dư audio ⇒ phiên âm lại, vô hại) hơn CAO (cắt mất phần chưa chốt).
                word_ends.append(seg.start + (seg.end - seg.start) * (j + 1) / c)
        if len(hyp_words) > self.max_hypothesis_words:
            hyp_words = hyp_words[-self.max_hypothesis_words:]
            word_starts = word_starts[-self.max_hypothesis_words:]
            word_ends = word_ends[-self.max_hypothesis_words:]

        st = self.state
        st.updates += 1

        # Lần đầu của cửa sổ: chưa có gì để so → toàn bộ là phần chờ.
        st.last_hypothesis_spans = list(zip(word_starts, word_ends))

        if not st.last_hypothesis:
            st.last_hypothesis = hyp_words
            st.pending = " ".join(hyp_words)
            st.last_commit = None
            return "", st.pending

        n = common_prefix_len(hyp_words, st.last_hypothesis)
        st.last_hypothesis = hyp_words

        start = st.committed_words
        if n <= start:
            # Chưa đồng thuận vượt qua mốc đã chốt: giữ nguyên, chờ lần sau.
            st.pending = " ".join(hyp_words[start:])
            st.last_commit = None
            return "", st.pending

        newly = " ".join(hyp_words[start:n])
        if start < len(word_starts) and n - 1 < len(word_ends):
            st.last_commit = (newly, word_starts[start], word_ends[n - 1])
        else:
            st.last_commit = (newly, st.committed_until, st.committed_until)
        st.agreements += 1
        st.total_committed_words += n - start
        st.committed_words = n
        st.committed = (st.committed + " " + newly).strip()
        # Mốc audio đã chốt = mốc kết thúc của từ chốt cuối cùng.
        if n - 1 < len(word_ends):
            st.committed_until = max(st.committed_until, word_ends[n - 1])
        st.pending = " ".join(hyp_words[n:])
        return newly, st.pending

    # ── tiện ích ─────────────────────────────────────────────────────────
    def force_commit_pending(self) -> str:
        """Chốt nốt phần đang chờ (dùng khi kết thúc phiên / van xả).

        Ghi kèm `last_commit` (text, start, end) lấy từ mốc từng từ của giả thuyết gần nhất để tầng
        trên gửi được đoạn cuối có thời gian.
        """
        st = self.state
        tail = st.pending
        if tail:
            st.committed = (st.committed + " " + tail).strip()
            n_words = len(tail.split())
            start = st.committed_words
            st.committed_words += n_words
            spans = st.last_hypothesis_spans
            if spans and start < len(spans):
                end_idx = min(len(spans) - 1, start + n_words - 1)
                st.last_commit = (tail, spans[start][0], spans[end_idx][1])
                st.committed_until = max(st.committed_until, spans[end_idx][1])
            else:
                st.last_commit = (tail, st.committed_until, st.committed_until)
        else:
            st.last_commit = None
        st.pending = ""
        return tail

    def committed_with_pending(self) -> str:
        return (self.state.committed + " " + self.state.pending).strip()


def strip_repeats(text: str, min_repeat_words: int = 6) -> str:
    """Bỏ cụm bị LẶP LIỀN NHAU (model đôi khi lặp cả câu trên khung dài).

    Chỉ cắt khi cụm lặp dài ≥ `min_repeat_words` từ — lặp ngắn ("và và", "rất rất") là tiếng Việt
    nói thật, không cắt.
    """
    words = (text or "").split()
    if len(words) < min_repeat_words * 2:
        return text
    norm = [norm_word(w) for w in words]
    out: List[str] = []
    i = 0
    while i < len(words):
        matched = False
        for size in range(len(words) // 2, min_repeat_words - 1, -1):
            if i + 2 * size > len(words):
                continue
            if norm[i:i + size] == norm[i + size:i + 2 * size]:
                out.extend(words[i:i + size])
                i += 2 * size
                matched = True
                break
        if not matched:
            out.append(words[i])
            i += 1
    return re.sub(r"\s+", " ", " ".join(out)).strip()
