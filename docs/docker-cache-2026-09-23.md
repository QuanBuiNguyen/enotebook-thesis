# Docker build cache review

- **Audit:** `scripts/deploy_remote_gpu.sh` forced `--no-cache` for backend and ASR. No other forced Docker cache bypass or builder-cache prune was found in deployment scripts or the two Compose files. Reviewed GPU, CPU, backend and translation Dockerfiles.
- **Research:** [Docker Compose build reference](https://docs.docker.com/reference/cli/docker/compose/build/) confirms `--no-cache` disables image build caching.
- **Classification / decision:** Community Standard — remove both flags and reuse Docker layer cache by default. Keep existing layer ordering and backend npm/Go cache mounts.
- **Files:** modified `scripts/deploy_remote_gpu.sh`; added this report; removed no files.
- **Trade-off:** unchanged layers may be reused instead of re-running package/model downloads. A deliberate clean rebuild can still use `--no-cache` manually. Translation's `pip --no-cache-dir` controls pip's download cache, so it remains unchanged.
- **Verification:** `bash -n scripts/deploy_remote_gpu.sh` and `git diff --check` passed. A repeat search found no Docker `--no-cache` or Compose `no_cache:` setting in scripts, deploy or Compose files.
- **Known limitations:** no Docker executable available in this workspace session; no image build, timing benchmark or remote deployment was performed. Speedup depends on cache availability on the build host.
- **Next step:** use the updated GPU deployment script during the next normal deployment; inspect build output for cached layers.
