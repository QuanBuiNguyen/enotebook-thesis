"""Chặn hồi quy: 'Cụm từ ưu tiên' KHÔNG được thay bừa khi văn bản không khớp.

Lỗi thật gặp 01/10/2026: RapidFuzz trả điểm thang 0..100 còn ngưỡng so theo thang 0..1,
nên khi image có rapidfuzz thì MỌI cửa sổ từ đều "đạt" và cả biên bản bị thay bằng các
cụm từ đã đăng ký (đo trên 30 mẫu: WER 7,84% -> 134,58%). Test này chạy được cả khi
KHÔNG có rapidfuzz (đường difflib vốn đúng) — nó khoá hành vi, để bản có rapidfuzz không
tái phát.
"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from cohere_asr.text_postprocess import apply_phrase_list  # noqa: E402

PHRASES = ["Nguyễn Tân Cương", "Thái Nguyên", "Long Xuyên", "Trung ương", "Quốc hội"]


def test_text_without_matching_phrases_is_untouched():
    text = "Nếu mà hồi đó em đi dạy tiếng anh thì em sẽ nghĩ là em sẽ dạy tiếng anh lớp mấy"
    assert apply_phrase_list(text, PHRASES) == text


def test_unrelated_text_is_not_replaced_by_registered_phrases():
    text = "hôm nay trời đẹp chúng ta cùng nhau làm việc"
    out = apply_phrase_list(text, PHRASES)
    for phrase in PHRASES:
        assert phrase not in out, f"cụm {phrase!r} bị chèn vào văn bản không liên quan: {out!r}"


def test_normalized_equal_form_is_canonicalized():
    # Máy viết đúng âm nhưng sai dấu/hoa thường → phải thay bằng dạng chuẩn.
    out = apply_phrase_list("đoàn công tác thai nguyen hôm qua", ["Thái Nguyên"])
    assert "Thái Nguyên" in out


def test_distant_mishearing_is_left_alone_by_design():
    # Đánh đổi đã đo (01/10/2026): ngưỡng siết 0.98/0.95/0.92. "quân đội trung ương" chỉ đạt
    # ~0,80 khi so với "Quân ủy Trung ương" ⇒ KHÔNG thay (thà bỏ sót còn hơn sửa nhầm —
    # bản ngưỡng cũ đã làm WER 7,84% -> 134,58% khi bật cụm từ).
    text = "báo cáo của quân đội trung ương hôm nay"
    out = apply_phrase_list(text, ["Quân ủy Trung ương"])
    assert "Quân ủy Trung ương" not in out


def test_empty_inputs_are_noops():
    assert apply_phrase_list("", PHRASES) == ""
    assert apply_phrase_list("giữ nguyên câu này", []) == "giữ nguyên câu này"
