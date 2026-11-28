# Ubuntu local LLM deployment — 2026-09-26

## Audit and scope

User authorized direct deployment to the existing Ubuntu host. Ubuntu 20.04.6,
Docker 28.1.1, Compose 2.35.1, 32 GiB RAM, RTX 4090 24 GiB (driver 580.126.09).
Existing ASR occupies about 6.4 GiB at idle. Existing services and data are retained.
Remote Dockerfile.translation has user modifications: do not overwrite or reset it.

## Design and research

- Community Standard: separate OpenAI-compatible inference service; pinned container
  and model snapshot, read-only model mount, bounded concurrency, healthcheck,
  private API key, restart policy and bounded logs.
- Experimental: Qwen3.5-9B INT4 and ASR sharing one RTX 4090. Requires concurrent
  workload verification; memory utilization is not hardware resource isolation.
- Runtime: vLLM v0.30.0 (registry verified); an image digest is recorded on the host
  after download. v0.18.2 was unavailable in the image registry and was not deployed.
- Model: cyankiwi/Qwen3.5-9B-AWQ-4bit at
  156edc4bbeb8d1910ee7be9196bafaf1bc052156. This is a third-party quantization of
  Qwen's model, using compressed-tensors. No remote Python model code is enabled.
- Start with 8192 context tokens, one concurrent generation, 1024 batched tokens,
  eager execution, text-only, thinking disabled and 45% GPU memory allocation.
- App-visible model name: `enotebook-local`; URL: `http://enotebook-llm:8000/v1`.
- Host port 8001 binds only to loopback. The API remains accessible inside the app
  Docker network and requires a generated API key.

Sources:
- https://docs.vllm.ai/en/latest/configuration/engine_args/
- https://docs.vllm.ai/projects/recipes/en/latest/Qwen/Qwen3.5.html
- https://huggingface.co/cyankiwi/Qwen3.5-9B-AWQ-4bit
- https://huggingface.co/docs/huggingface_hub/package_reference/environment_variables

## Files

- Added `docker-compose.llm.yml`: independent Compose project, no app image rebuild.
- Added `scripts/download_local_llm.py`: pinned snapshot download, LFS checksum
  verification and local manifest for transfer to disconnected installations.
- Added `scripts/verify_local_llm.py`: authentication and Vietnamese structured
  extraction smoke test, including absent deadlines/budget and disabled thinking.
- Modified `backend/internal/services/ai_service.go`: clarify that summary arrays
  contain strings, citation objects belong only in citations, and dates cannot be
  inferred from the meeting title. No database schema changes.
- Added this runbook.

## Installation

Prepare images and model on a connected machine. Transfer the model directory and
image archive when installing offline. Target driver/runtime must match the tested
hardware requirements; this is not a universal hardware bundle.

```sh
python3 scripts/download_local_llm.py --destination /path/to/models/qwen3.5-9b-awq
docker pull vllm/vllm-openai:v0.30.0
```

Create a private runtime file outside version control containing `VLLM_API_KEY`.
Create a deployment env file containing:

```dotenv
LOCAL_LLM_MODEL_DIR=/path/to/models/qwen3.5-9b-awq
LOCAL_LLM_SECRET_FILE=/private/path/llm-runtime.env
LOCAL_LLM_APP_NETWORK=cohere_streaming_web_default
LOCAL_LLM_IMAGE=vllm/vllm-openai:v0.30.0
```

Replace the image tag with its verified RepoDigest for exact reproducibility.
Use mode 600 for both env files. Do not print `docker compose config` without
filtering: resolved environment contains the private API key.

```sh
docker compose --env-file /private/path/llm-deploy.env -f docker-compose.llm.yml config --quiet
docker compose --env-file /private/path/llm-deploy.env -f docker-compose.llm.yml up -d --pull never
```

The existing `docker compose up -d --build` continues to operate the application.
The LLM has its own Compose project and automatically restarts with Docker.

On the deployed host, the env file is
`/mnt/usb/huong/enotebook-deploy/2026-09-26/llm-deploy.env` and the repo is
`/mnt/usb/huong/cohere_streaming_web`. The app `.env` seeds local AI for new users;
existing users retain their own provider settings. Admin's default is provider 3.

## Rollback

Select the previous AI connection in the application, then stop only the LLM:

```sh
docker compose --env-file /private/path/llm-deploy.env -f docker-compose.llm.yml stop llm
```

Do not remove application volumes. The existing AI provider is retained, and its
previous default setting is recorded privately before changing it.
Admin previously used provider 2 (OpenRouter). The old backend image remains as
`enotebook-backend:before-local-llm-20260926`; original app environment, database
snapshot and `ai_service.go` are backed up in the private deployment directory.
Restore the original environment as well when removing local AI defaults.

## Trade-offs and limitations

- Eager execution favors predictable memory/startup over maximum throughput.
- Local model files and offline environment flags prevent Hub downloads, but this
  deployment alone does not make all of E-Notebook air-gapped. ASR, diarization,
  embeddings, translation, browser assets and a cold start must also be audited.
- No cloud fallback or round-robin is implemented in this deployment.
- No claim of long-session concurrency capacity or Vietnamese accuracy benchmark.
- A short ASR sample misrecognized an English date phrase as "Italy"; the model
  repeated that ambiguity. Successful HTTP/JSON checks do not establish accuracy.
- Prompt clarification fixes the observed schema failure but is not a substitute
  for constrained JSON-schema generation in a future provider-capability design.
- Kubernetes packaging and a full offline distribution are subsequent work.

## Verification

Initial checks: Compose validation passed; model snapshot download completed with
checksums verified; vLLM loaded model weights using 7.55 GiB GPU memory.
Structured Vietnamese extraction passed (73 output tokens, 1.49 s cold request,
1.07 s repeated request); unauthenticated requests return 401.
The application's unsaved-provider test passed and provider 3 became admin's
default after verification. QA meeting 221 completed ASR in about 3.3 s with the
LLM resident, 100% progress and no task error.

- LLM restarted with zero attached Docker networks, then authenticated Vietnamese
  extraction passed inside the container in 1.43 s. The app network was restored.
  This proves the LLM's disconnected restart, not whole-product air-gap readiness.
- Concurrent LLM run: 2026-09-25 17:34:38.679–17:35:00.991 UTC, 1600 generated
  tokens in 22.31 s. QA ASR 222 started 17:34:40.728 and completed 17:34:43.011 UTC
  during this inference, 100% progress and no error.
- GPU after workload: 17763 MiB used of 24564 MiB. This is a point-in-time reading,
  not a measured peak or resource-isolation guarantee.
- Summary initially failed with object entries in key_points. Reproduced using
  the exact prompt and model; explicit type clarification produced string arrays.
- Backend tests, vet, build passed. Docker build used normal caching. Only the
  backend was recreated; ASR, translation, Chroma and HTTPS were not restarted.
- Summary save on QA 221/222 returned 200 in 1.48/2.69 s, model enotebook-local.
- Cross-meeting chat returned 200 in 1.39 s with a citation to QA meeting 221.
- Playwright actual login, provider default badge and Test connection succeeded;
  no browser page errors. Screenshot saved locally in the task's temporary files.
- vLLM healthy with no automatic restarts; ASR healthy.

## Next steps

Keep the pinned deployment as the Ubuntu baseline. Add provider fallback and
capability-aware structured output separately. Test longer Vietnamese recordings
and concurrent live sessions before increasing context or concurrency. Package
all model dependencies and run a whole-product disconnected cold-start drill
before describing this as a complete air-gapped distribution.
