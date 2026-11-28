#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
Generate 9 thesis figures with consistent academic style using matplotlib.
Style: Navy/SteelBlue palette, DejaVu Sans, flat clean design, 300 DPI.
"""

import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
from matplotlib.patches import FancyArrowPatch, FancyBboxPatch
import numpy as np
import os

# ── Style constants ──────────────────────────────────────────────────────────
NAVY       = "#1F4E78"
STEELBLUE  = "#4682B4"
LIGHTSTEEL  = "#B0C4DE"
PALE_BLUE  = "#D6E4F0"
BG_LIGHT   = "#F8F9FA"
WHITE      = "#FFFFFF"
DARK_TEXT  = "#1A1A1A"
GRAY       = "#9E9E9E"
GREEN      = "#2E7D32"
RED_ACCENT = "#D32F2F"

FONT = "DejaVu Sans"
OUT_DIR = os.path.join("docs", "thesis", "figures")

# ── Helpers ──────────────────────────────────────────────────────────────────

def setup_ax(w=8, h=5):
    fig, ax = plt.subplots(figsize=(w, h), dpi=300)
    fig.patch.set_facecolor(WHITE)
    ax.set_facecolor(WHITE)
    ax.axis("off")
    ax.set_xlim(0, w)
    ax.set_ylim(0, h)
    return fig, ax


def box(ax, x, y, w, h, text, fc=LIGHTSTEEL, ec=NAVY, lw=1.5,
        fontsize=9, fontweight="normal", text_color=DARK_TEXT,
        rounded=True, ha="center", va="center", pad=0.3):
    """Draw a rounded box with centered text (multi-line)."""
    style = "round,pad=0.05" if rounded else "square,pad=0"
    p = FancyBboxPatch((x, y), w, h, boxstyle=style,
                       facecolor=fc, edgecolor=ec, linewidth=lw,
                       zorder=3)
    ax.add_patch(p)
    ax.text(x + w / 2, y + h / 2, text, ha=ha, va=va,
            fontsize=fontsize, fontweight=fontweight, color=text_color,
            fontfamily=FONT, zorder=4, linespacing=1.3)
    return p


def arrow(ax, x1, y1, x2, y2, color=NAVY, lw=1.2, style="-|>"):
    a = FancyArrowPatch((x1, y1), (x2, y2), arrowstyle=style,
                        mutation_scale=12, linewidth=lw, color=color,
                        zorder=5, shrinkA=0, shrinkB=0)
    ax.add_patch(a)


def label(ax, x, y, text, fontsize=8, color=DARK_TEXT, ha="center",
          va="center", fontweight="normal"):
    ax.text(x, y, text, fontsize=fontsize, color=color, ha=ha, va=va,
            fontfamily=FONT, fontweight=fontweight, zorder=4)


def title(ax, text, y=4.85, fontsize=13):
    ax.text(4, y, text, fontsize=fontsize, color=NAVY, ha="center",
            va="center", fontfamily=FONT, fontweight="bold", zorder=4)


# ════════════════════════════════════════════════════════════════════════════
# FIGURE 1 — Architecture
# ═════════════════════════════════════════════════════════════════════════════

def fig_architecture():
    fig, ax = setup_ax(8, 5.5)
    title(ax, "Kiến trúc tổng thể hệ thống 3-tier", y=5.2)

    # Tier 1: Browser
    box(ax, 2.4, 4.1, 3.2, 0.75, "Browser\nHTMX + Alpine.js", fc=PALE_BLUE)
    label(ax, 4.0, 5.02, "Tier 1 — Presentation", fontsize=8, color=STEELBLUE, fontweight="bold")

    # Tier 2: Go Backend
    box(ax, 2.4, 2.8, 3.2, 0.75, "Go Backend\n(Fiber) :8080", fc=PALE_BLUE)
    label(ax, 4.0, 3.72, "Tier 2 — Business Logic", fontsize=8, color=STEELBLUE, fontweight="bold")

    # Tier 3: ASR
    box(ax, 2.4, 1.5, 3.2, 0.75, "FastAPI ASR\nServer :2001", fc=PALE_BLUE)
    label(ax, 4.0, 2.42, "Tier 3 — Data Processing", fontsize=8, color=STEELBLUE, fontweight="bold")

    # Vertical arrows between tiers
    arrow(ax, 4.0, 4.1, 4.0, 3.55)
    arrow(ax, 4.0, 2.8, 4.0, 2.25)

    # Translation service
    box(ax, 0.3, 0.2, 2.4, 0.7, "Translation\n:2002  (NLLB-200)", fc=LIGHTSTEEL)
    arrow(ax, 4.0, 1.5, 1.5, 0.9)

    # ChromaDB
    box(ax, 5.3, 0.2, 2.4, 0.7, "ChromaDB\nSpeaker Memory", fc=LIGHTSTEEL)
    arrow(ax, 4.0, 1.5, 6.5, 0.9)

    # Connection labels
    label(ax, 4.25, 3.83, "HTTP :8080", fontsize=7, color=GRAY)
    label(ax, 4.25, 2.53, "WS :8080→:2001", fontsize=7, color=GRAY)

    fig.tight_layout(pad=0.3)
    return fig, "fig-architecture.png"


# ═════════════════════════════════════════════════════════════════════════════
# FIGURE 2 — Realtime Pipeline
# ═════════════════════════════════════════════════════════════════════════════

def fig_rt_pipeline():
    fig, ax = setup_ax(8, 4.0)
    title(ax, "Luồng xử lý Realtime (Fig 2.2)", y=3.75)

    steps = [
        ("WS binary\nframe",        0.15),
        ("insert_audio\n()",        1.25),
        ("noise_gain\n(WebRTC)",    2.35),
        ("audio_buffer",            3.45),
        ("VAD chunk\n(Silero)",     4.55),
        ("Dual-model\nASR",         5.65),
        ("Dedupe +\nCommit",        6.75),
        ("Diarize +\nWS send",      7.35),
    ]

    bw, bh = 1.0, 0.9
    cy = 2.0  # vertical center
    for txt, x in steps:
        box(ax, x, cy, bw, bh, txt, fontsize=7.5)

    # arrows between steps
    for i in range(len(steps) - 1):
        x1 = steps[i][1] + bw
        x2 = steps[i + 1][1]
        arrow(ax, x1, cy + bh / 2, x2, cy + bh / 2, lw=1.0)

    fig.tight_layout(pad=0.3)
    return fig, "fig-rt-pipeline.png"


# ═════════════════════════════════════════════════════════════════════════════
# FIGURE 3 — Session lifecycle sequence (Realtime)
# ═════════════════════════════════════════════════════════════════════════════

def fig_seq_realtime():
    fig, ax = setup_ax(8, 5.5)
    title(ax, "Sơ đồ tuần tự — Session Lifecycle (Fig 2.3)", y=5.25)

    lanes = [("Browser", 1.2), ("Go Backend", 4.0), ("ASR Server", 6.8)]
    lane_w = 1.4

    # lane headers + vertical dashed lines
    for name, cx in lanes:
        box(ax, cx - lane_w / 2, 4.6, lane_w, 0.45, name, fontsize=9,
            fc=PALE_BLUE, fontweight="bold")
        ax.plot([cx, cx], [0.3, 4.55], ls="--", color=LIGHTSTEEL, lw=1, zorder=1)

    # messages: (y, from_lane_idx, to_lane_idx, label)
    msgs = [
        (4.0, 0, 1, "WS connect"),
        (3.5, 1, 1, "create_session()"),
        (3.0, 1, 1, "INITIALIZING → ACTIVE"),
        (2.5, 0, 1, "audio frames"),
        (2.0, 1, 2, "transcribe(chunk)"),
        (1.5, 2, 1, "TranscriptionResult"),
        (1.0, 1, 0, "WS send_json"),
        (0.6, 1, 2, "finalize → finish()"),
    ]

    for y, fr, to, txt in msgs:
        x1 = lanes[fr][1]
        x2 = lanes[to][1]
        if fr == to:
            offset = 0.5
            arrow(ax, x1, y + 0.05, x1 + offset, y + 0.05, lw=1.0)
            ax.plot([x1 + offset, x1 + offset], [y + 0.05, y - 0.12],
                    color=NAVY, lw=1.0, zorder=5)
            arrow(ax, x1 + offset, y - 0.12, x1, y - 0.12, lw=1.0)
            label(ax, x1 + offset / 2 + 0.55, y, txt, fontsize=7.5, ha="left")
        else:
            arrow(ax, x1, y, x2, y, lw=1.0)
            mid = (x1 + x2) / 2
            label(ax, mid, y + 0.12, txt, fontsize=7.5)

    fig.tight_layout(pad=0.3)
    return fig, "fig-seq-realtime.png"


# ═════════════════════════════════════════════════════════════════════════════
# FIGURE 4 — Upload flow sequence
# ═════════════════════════════════════════════════════════════════════════════

def fig_seq_upload():
    fig, ax = setup_ax(8, 5.0)
    title(ax, "Sơ đồ tuần tự — Upload & Transcribe", y=4.75)

    lanes = [("Browser", 1.0), ("Go Backend", 3.2), ("ASR Server", 5.4), ("Translation", 7.2)]
    lane_w = 1.2

    for name, cx in lanes:
        box(ax, cx - lane_w / 2, 4.1, lane_w, 0.45, name, fontsize=8,
            fc=PALE_BLUE, fontweight="bold")
        ax.plot([cx, cx], [0.3, 4.05], ls="--", color=LIGHTSTEEL, lw=1, zorder=1)

    msgs = [
        (3.6, 0, 1, "POST /meetings/transcribe"),
        (3.1, 1, 1, "create meeting\n(status=processing)"),
        (2.6, 1, 2, "STTClient.transcribe_file()\n→ POST /transcribe_file_async"),
        (2.1, 2, 1, "save transcript"),
        (1.6, 1, 1, "update transcript"),
        (1.1, 1, 3, "POST /api/meetings/:id/export"),
        (0.6, 3, 0, "DOCX file"),
    ]

    for y, fr, to, txt in msgs:
        x1 = lanes[fr][1]
        x2 = lanes[to][1]
        if fr == to:
            offset = 0.4
            arrow(ax, x1, y + 0.04, x1 + offset, y + 0.04, lw=1.0)
            ax.plot([x1 + offset, x1 + offset], [y + 0.04, y - 0.1],
                    color=NAVY, lw=1.0, zorder=5)
            arrow(ax, x1 + offset, y - 0.1, x1, y - 0.1, lw=1.0)
            label(ax, x1 + offset + 0.15, y, txt, fontsize=7, ha="left")
        else:
            arrow(ax, x1, y, x2, y, lw=1.0)
            mid = (x1 + x2) / 2
            label(ax, mid, y + 0.12, txt, fontsize=7, ha="center")

    fig.tight_layout(pad=0.3)
    return fig, "fig-seq-upload.png"


# ═════════════════════════════════════════════════════════════════════════════
# FIGURE 5 — Dual-Model
# ═════════════════════════════════════════════════════════════════════════════

def fig_dual_model():
    fig, ax = setup_ax(8, 4.0)
    title(ax, "Sơ đồ Dual-Model Transcription", y=3.75)

    bw, bh = 1.8, 0.7

    # input
    box(ax, 3.1, 3.0, 1.8, 0.6, "Audio Chunk", fc=PALE_BLUE, fontsize=9)

    # two paths
    box(ax, 1.0, 1.8, 2.5, 0.8,
        "Cohere cohere-transcribe\n-03-2026  (primary)", fontsize=8, fc=LIGHTSTEEL)
    box(ax, 4.5, 1.8, 2.5, 0.8,
        "Gipformer sherpa-onnx\n(secondary, Vietnamese)", fontsize=8, fc=LIGHTSTEEL)

    # convergence
    box(ax, 2.5, 0.8, 3.0, 0.6, "Agreement Scoring", fc=PALE_BLUE, fontsize=9)
    box(ax, 2.8, 0.0, 2.4, 0.55, "Select Best → Final Text", fc=PALE_BLUE, fontsize=9)

    # arrows
    arrow(ax, 4.0, 3.0, 2.25, 2.5)
    arrow(ax, 4.0, 3.0, 5.75, 2.5)
    arrow(ax, 2.25, 1.8, 4.0, 1.4)
    arrow(ax, 5.75, 1.8, 4.0, 1.4)
    arrow(ax, 4.0, 0.8, 4.0, 0.55)

    fig.tight_layout(pad=0.3)
    return fig, "fig-dual-model.png"


# ═════════════════════════════════════════════════════════════════════════════
# FIGURE 6 — VAD Chunking
# ═════════════════════════════════════════════════════════════════════════════

def fig_vad_chunking():
    fig, ax = setup_ax(8, 3.2)
    title(ax, "Chiến lược VAD Chunking", y=3.0)

    # timeline params
    y_top = 2.2
    y_bot = 1.4
    t_end = 7.5

    # speech/silence regions  (start_sec, end_sec, is_speech)
    regions = [
        (0.0, 1.0, True),
        (1.0, 1.8, False),
        (1.8, 3.5, True),
        (3.5, 4.2, False),
        (4.2, 5.8, True),
        (5.8, 6.3, False),
        (6.3, 7.2, True),
    ]

    for s, e, speech in regions:
        fc = GREEN if speech else GRAY
        ax.axvspan(s, e, ymin=0.32, ymax=0.62, facecolor=fc, alpha=0.15, zorder=2)
        mid = (s + e) / 2
        lbl = "speech" if speech else "silence"
        ax.text(mid, y_top + 0.15, lbl, fontsize=7, ha="center", va="bottom",
                color=fc, fontfamily=FONT)

    # chunk boundaries with labels
    chunks = [(0.0, 2.0, "Chunk 1"), (1.8, 3.8, "Chunk 2"),
              (3.6, 5.6, "Chunk 3"), (5.4, 7.0, "Chunk 4")]
    chunk_y = y_bot - 0.15

    for s, e, name in chunks:
        ax.axvline(s, ymin=0.08, ymax=0.3, color=STEELBLUE, lw=0.8, ls="--", zorder=3)
        ax.axvline(e, ymin=0.08, ymax=0.3, color=STEELBLUE, lw=0.8, ls="--", zorder=3)
        ax.plot([s, e], [chunk_y, chunk_y], color=STEELBLUE, lw=1.5, zorder=3)
        # arrow tips at chunk ends
        ax.plot(s, chunk_y, "|", color=STEELBLUE, markersize=6, zorder=4)
        ax.plot(e, chunk_y, "|", color=STEELBLUE, markersize=6, zorder=4)
        ax.text((s + e) / 2, chunk_y - 0.12, name, fontsize=7.5, ha="center",
                va="top", color=STEELBLUE, fontfamily=FONT, fontweight="bold")

    # overlap zone
    ax.axvspan(1.8, 2.0, ymin=0.08, ymax=0.62, facecolor="#E53935", alpha=0.12, zorder=2)
    ax.annotate("overlap\n0.4s", xy=(1.9, y_bot + 0.1), xytext=(0.45, 0.3),
                fontsize=7, color=RED_ACCENT, fontweight="bold",
                ha="center", fontfamily=FONT,
                arrowprops=dict(arrowstyle="-|>", color=RED_ACCENT, lw=0.8))

    # parameters
    label(ax, 0.3, 0.55, "silence_threshold = 0.25", fontsize=7, color=GRAY, ha="left")
    label(ax, 0.3, 0.35, "min_chunk_size = 2.5s", fontsize=7, color=GRAY, ha="left")

    fig.tight_layout(pad=0.3)
    return fig, "fig-vad-chunking.png"


# ═════════════════════════════════════════════════════════════════════════════
# FIGURE 7 — Speaker Memory Flow
# ═════════════════════════════════════════════════════════════════════════════

def fig_speaker_memory():
    fig, ax = setup_ax(8, 4.5)
    title(ax, "Luồng xử lý Speaker Memory", y=4.25)

    bw, bh = 2.0, 0.55

    # input
    box(ax, 3.0, 3.5, 2.0, 0.55, "New Audio Chunk", fc=PALE_BLUE)

    # diarization
    box(ax, 3.0, 2.7, 2.0, 0.55, "Diarization\n(SPEAKER_0, 1, …)", fontsize=8, fc=LIGHTSTEEL)

    # speaker profile lookup
    box(ax, 3.0, 1.85, 2.0, 0.55, "SpeakerProfile\nVector Search (ChromaDB)", fontsize=8, fc=LIGHTSTEEL)

    # decision diamond — represented as box with label
    box(ax, 3.25, 1.05, 1.5, 0.5, "Match?", fc="#E8EAF6", ec=NAVY, fontsize=9, fontweight="bold")

    # YES branch
    box(ax, 0.2, 0.1, 2.2, 0.55, "Use Existing\nSpeaker Name", fc=LIGHTSTEEL, fontsize=8)
    arrow(ax, 3.25, 1.3, 2.4, 0.38, lw=1.0)
    label(ax, 2.6, 0.65, "YES", fontsize=7.5, color=GREEN, fontweight="bold")

    # NO branch
    box(ax, 4.8, 0.1, 2.8, 0.55, "Register New SpeakerProfile\n+ SpeakerEmbedding", fontsize=7.5, fc=LIGHTSTEEL)
    arrow(ax, 4.75, 1.3, 5.2, 0.65, lw=1.0)
    label(ax, 5.2, 0.9, "NO", fontsize=7.5, color=RED_ACCENT, fontweight="bold")

    # save
    box(ax, 5.0, -0.6, 2.4, 0.5, "Save → ChromaDB + SQLite", fc=PALE_BLUE, fontsize=8)
    arrow(ax, 6.2, 0.1, 6.2, -0.1, lw=1.0)

    # arrows main flow
    arrow(ax, 4.0, 3.5, 4.0, 3.25)
    arrow(ax, 4.0, 2.7, 4.0, 2.4)
    arrow(ax, 4.0, 1.85, 4.0, 1.55)

    fig.tight_layout(pad=0.3)
    return fig, "fig-speaker-memory.png"


# ═════════════════════════════════════════════════════════════════════════════
# FIGURE 8 — Deployment Architecture
# ═════════════════════════════════════════════════════════════════════════════

def fig_deployment():
    fig, ax = setup_ax(8, 4.5)
    title(ax, "Kiến trúc Deployment Docker", y=4.25)

    bw, bh = 2.2, 0.6

    # outer docker-compose box
    dc = FancyBboxPatch((0.5, 0.3), 7.0, 3.5, boxstyle="round,pad=0.1",
                        facecolor=BG_LIGHT, edgecolor=NAVY, linewidth=1.8,
                        linestyle="--", zorder=1)
    ax.add_patch(dc)
    label(ax, 4.0, 3.65, "docker-compose.yml", fontsize=9, color=NAVY, fontweight="bold")

    # containers
    cx = 2.0
    box(ax, cx - bw / 2, 2.95, bw, bh, "enotebook-https\nnginx:1.27  :8443", fc=LIGHTSTEEL, fontsize=8)
    box(ax, cx - bw / 2, 2.1, bw, bh, "enotebook-backend\nGo Fiber  :8080", fc=LIGHTSTEEL, fontsize=8)

    # right side
    box(ax, 5.2, 2.95, bw, bh, "chroma 1.4.0\n(vector DB)", fc=LIGHTSTEEL, fontsize=8)
    box(ax, 5.2, 2.1, bw, bh, "cohere-asr  :2001\n[GPU]", fc=LIGHTSTEEL, fontsize=8)
    # GPU badge
    ax.text(5.2 + bw / 2 + 0.05, 2.1 + bh / 2, " ⚡GPU",
            fontsize=7, color=RED_ACCENT, fontweight="bold", va="center", ha="left",
            fontfamily=FONT, zorder=6)

    # translation
    box(ax, cx - bw / 2, 1.05, bw, bh,
        "translation  :2002\nNLLB-200  [CPU]", fc=LIGHTSTEEL, fontsize=8)

    # arrows
    arrow(ax, 4.0, 2.95, 4.0, 2.7)       # https → backend
    arrow(ax, 4.0, 2.1, 2.0, 1.6)        # backend → translation
    arrow(ax, 4.0, 2.1, 5.2, 1.6)        # backend → asr
    arrow(ax, 5.2, 2.1, 5.2, 1.6)        # asr → translation (vertical)
    arrow(ax, 6.3, 2.95, 6.3, 2.7, lw=0.8)  # chroma ↔ backend

    fig.tight_layout(pad=0.3)
    return fig, "fig-deployment.png"


# ═════════════════════════════════════════════════════════════════════════════
# FIGURE 9 — ER Database Diagram
# ═════════════════════════════════════════════════════════════════════════════

def _er_table(ax, x, y, name, cols, header_color=NAVY):
    """Draw an ER table with header and column rows."""
    row_h = 0.22
    w = 2.2
    h = 0.28 + len(cols) * row_h

    # header
    box(ax, x, y + h - 0.28, w, 0.28, name, fc=header_color, ec=NAVY,
        fontsize=8, fontweight="bold", text_color=WHITE, rounded=False)
    # body
    body = FancyBboxPatch((x, y), w, h - 0.28, boxstyle="square,pad=0",
                          facecolor=WHITE, edgecolor=NAVY, linewidth=1.0, zorder=3)
    ax.add_patch(body)
    for i, col in enumerate(cols):
        prefix = "PK " if col.startswith("PK:") else "FK " if col.startswith("FK:") else ""
        clean = col.replace("PK:", "").replace("FK:", "")
        txt = f"{prefix}{clean}"
        label(ax, x + 0.1, y + h - 0.28 - row_h * (i + 0.5), txt,
              fontsize=6.5, ha="left", va="center")
    return x + w / 2, y, w, h


def fig_er_database():
    fig, ax = setup_ax(8, 5.0)
    title(ax, "Sơ đồ ER — SQLite + GORM", y=4.8)

    # ── Auth domain ──
    _er_table(ax, 0.1, 2.0, "User", [
        "PK:id", "email", "password_hash", "org_id:FK"
    ])
    _er_table(ax, 0.1, 3.2, "Org", [
        "PK:id", "name", "owner_id:FK"
    ])
    label(ax, 0.8, 4.45, "Auth", fontsize=8, color=STEELBLUE, fontweight="bold")

    # ── Meeting domain ──
    _er_table(ax, 2.8, 2.5, "Meeting", [
        "PK:id", "title", "start_time", "end_time", "org_id:FK"
    ])
    _er_table(ax, 2.8, 1.2, "Transcript", [
        "PK:id", "content", "meeting_id:FK", "language"
    ])
    _er_table(ax, 2.8, 0.0, "Segment", [
        "PK:id", "text_json", "transcript_id:FK"
    ])
    _er_table(ax, 5.0, 1.2, "File", [
        "PK:id", "filename", "meeting_id:FK", "size"
    ])
    label(ax, 3.9, 4.45, "Meeting", fontsize=8, color=STEELBLUE, fontweight="bold")

    # ── Config / AI domain ──
    _er_table(ax, 5.0, 3.2, "AIProviderConfig", [
        "PK:id", "provider", "api_key", "model"
    ])
    _er_table(ax, 5.0, 2.5, "MeetingAISummary", [
        "PK:id", "meeting_id:FK", "summary"
    ])
    _er_table(ax, 5.0, 0.0, "UserAsrConfig", [
        "PK:id", "user_id:FK", "vad_enabled", "diarization"
    ])
    label(ax, 5.8, 4.45, "Config", fontsize=8, color=STEELBLUE, fontweight="bold")

    # ── Memory domain ──
    _er_table(ax, 0.1, 0.0, "SpeakerProfile", [
        "PK:id", "meeting_id:FK", "name"
    ])
    _er_table(ax, 0.1, 0.9, "SpeakerEmbedding", [
        "PK:id", "profile_id:FK", "vector"
    ])
    label(ax, 1.0, -0.3, "Memory", fontsize=8, color=STEELBLUE, fontweight="bold")

    # ── Simplified relationship lines (cardinality labels) ──
    # User 1:N Org
    ax.annotate("", xy=(1.2, 3.2), xytext=(1.2, 2.65),
                arrowprops=dict(arrowstyle="-|>", lw=0.8, color=NAVY))
    label(ax, 0.5, 2.93, "1 : N", fontsize=6, color=NAVY)

    # Org 1:N Meeting
    ax.annotate("", xy=(3.9, 2.5), xytext=(3.9, 3.15),
                arrowprops=dict(arrowstyle="-|>", lw=0.8, color=NAVY))

    # Meeting 1:1 Transcript
    ax.annotate("", xy=(3.9, 1.75), xytext=(3.9, 2.45),
                arrowprops=dict(arrowstyle="-|>", lw=0.8, color=NAVY))
    label(ax, 4.4, 2.1, "1:1", fontsize=6, color=NAVY)

    # Transcript 1:N Segment
    ax.annotate("", xy=(3.9, 0.55), xytext=(3.9, 1.15),
                arrowprops=dict(arrowstyle="-|>", lw=0.8, color=NAVY))
    label(ax, 4.4, 0.85, "1:N", fontsize=6, color=NAVY)

    fig.tight_layout(pad=0.3)
    return fig, "fig-er-database.png"


# ═════════════════════════════════════════════════════════════════════════════
# Main
# ═════════════════════════════════════════════════════════════════════════════

ALL_FIGS = [
    fig_architecture,
    fig_rt_pipeline,
    fig_seq_realtime,
    fig_seq_upload,
    fig_dual_model,
    fig_vad_chunking,
    fig_speaker_memory,
    fig_deployment,
    fig_er_database,
]


def main():
    os.makedirs(OUT_DIR, exist_ok=True)
    print(f"Generating {len(ALL_FIGS)} thesis figures …")

    for fig_fn in ALL_FIGS:
        fig, fname = fig_fn()
        path = os.path.join(OUT_DIR, fname)
        fig.savefig(path, dpi=300, facecolor=WHITE, edgecolor="none",
                    bbox_inches="tight", pad_inches=0.15)
        plt.close(fig)
        sz = os.path.getsize(path)
        print(f"  {fname:30s}  {sz:>8,} bytes")

    # summary
    print("\n── File list ──")
    for f in sorted(os.listdir(OUT_DIR)):
        if f.endswith(".png"):
            p = os.path.join(OUT_DIR, f)
            from PIL import Image
            im = Image.open(p)
            print(f"  {f:30s}  {im.size[0]}x{im.size[1]}  {os.path.getsize(p):>8,} B")


if __name__ == "__main__":
    main()