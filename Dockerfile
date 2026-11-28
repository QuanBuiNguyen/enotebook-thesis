# syntax=docker/dockerfile:1.7

FROM nvidia/cuda:13.0.0-devel-ubuntu22.04 as builder

WORKDIR /app

RUN apt-get update && apt-get install -y --no-install-recommends \
    python3.10 python3-pip python3-venv \
    curl git ffmpeg libsndfile1 && \
    rm -rf /var/lib/apt/lists/*

RUN python3 -m venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"

RUN pip install --upgrade pip

# Install torch from cu130 index (requires host driver >= 580.65.06, CUDA 13.0)
RUN pip install torch==2.11.0 torchaudio==2.11.0 --index-url https://download.pytorch.org/whl/cu130

COPY requirements.txt .
RUN pip install -r requirements.txt
RUN pip install flash-attn>=2.8.0 --no-build-isolation || echo "flash-attn build failed (eager fallback will be used)"

ARG HF_TOKEN
RUN python3 -c "import torch; torch.hub.load('snakers4/silero-vad', 'silero_vad', trust_repo=True)"
RUN python3 -c "from huggingface_hub import snapshot_download; snapshot_download(repo_id='welcomyou/vibert-capu-onnx')"
RUN if [ -n "$HF_TOKEN" ]; then \
      python3 -c "from huggingface_hub import snapshot_download; snapshot_download(repo_id='tourmii/vietnamese-punc-cap-denorm-v1', token='$HF_TOKEN')" || \
      echo "Warning: tourmii pre-cache failed (will download at runtime if needed)"; \
      python3 -c "from huggingface_hub import snapshot_download; snapshot_download(repo_id='pyannote/speaker-diarization-community-1', token='$HF_TOKEN')" || \
      echo "Warning: pyannote community-1 pre-cache failed (will download at runtime)"; \
  else \
      echo "HF_TOKEN not provided, skipping gated model downloads"; \
    fi

FROM nvidia/cuda:13.0.0-runtime-ubuntu22.04

WORKDIR /app

RUN apt-get update && apt-get install -y --no-install-recommends \
    python3.10 python3-venv curl ffmpeg libsndfile1 && \
    rm -rf /var/lib/apt/lists/*

COPY --from=builder /opt/venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"
COPY --from=builder /root/.cache/torch /root/.cache/torch
COPY --from=builder /root/.cache/huggingface /root/.cache/huggingface

COPY cohere_asr ./cohere_asr
COPY server ./server
COPY utils ./utils
COPY web ./web

RUN mkdir -p transcripts ssl logs

ENV PYTHONUNBUFFERED=1 \
    CUDA_VISIBLE_DEVICES=0

EXPOSE 2001

HEALTHCHECK --interval=30s --timeout=10s --start-period=60s --retries=3 \
  CMD curl -f http://localhost:2001/health || exit 1

CMD ["/opt/venv/bin/python3", "-m", "server.cohere_server", "--host", "0.0.0.0", "--port", "2001"]
