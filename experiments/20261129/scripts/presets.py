"""Tạo preset thực nghiệm qua API sản phẩm (POST /api/user-configs), sao từ id1 rồi đổi đúng các trường chỉ định.
Ghi bằng chứng (payload, phản hồi, bản đọc lại) vào logs/presets/."""
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import exp_lib as L  # noqa: E402

FIELDS = ["use_vad", "use_dedup", "use_enhancement", "use_diarization", "use_postprocess", "use_dual_model",
          "dual_model_strategy", "vad_threshold", "chunk_size", "chunk_overlap", "silence_threshold",
          "dedup_overlap", "language", "postprocess_model", "min_chunk_size", "buffer_max_duration",
          "force_commit_timeout", "diarization_interval", "diarization_min_audio", "min_speakers",
          "max_speakers", "dedup_min_ngram", "dedup_max_ngram", "diarization_overlap", "phrase_list",
          "use_webrtc_ns", "use_spectral_gating"]
OUT = L.EXP / "logs" / "presets"
OUT.mkdir(parents=True, exist_ok=True)


def find_by_name(name):
    for c in L.api("GET", "/api/user-configs").json():
        if c["name"] == name:
            return c
    return None


def ensure(name, base_id=1, **over):
    got = find_by_name(name)
    if got:
        return got
    base = L.get_preset(base_id)
    payload = {k: base[k] for k in FIELDS}
    payload.update(over)
    payload.update(name=name, is_default=False, is_default_file=False, is_default_realtime=False)
    r = L.api("POST", "/api/user-configs", json=payload)
    body = r.json()
    back = L.get_preset(body["id"]) if r.status_code < 300 else None
    diff = {k: (base[k], back[k]) for k in FIELDS if back and base[k] != back[k]}
    (OUT / f"{name}.json").write_text(json.dumps({"payload": payload, "status": r.status_code, "response": body,
                                                  "read_back": back, "diff_vs_base": diff, "base_id": base_id,
                                                  "created_at": L.now_iso()}, ensure_ascii=False, indent=1))
    if r.status_code >= 300:
        raise SystemExit(f"create {name} failed: {r.status_code} {body}")
    for k, v in over.items():
        assert abs(float(back[k]) - float(v)) < 1e-9 if isinstance(v, (int, float)) and not isinstance(v, bool) else back[k] == v, (k, v, back[k])
    return back


if __name__ == "__main__":
    import ast
    name = sys.argv[1]
    over = {k: ast.literal_eval(v) for k, v in (a.split("=", 1) for a in sys.argv[2:])}
    print(json.dumps({k: v for k, v in ensure(name, **over).items() if k in ("id", "name", "use_spectral_gating", "use_enhancement", "min_chunk_size", "vad_threshold", "silence_threshold")}, ensure_ascii=False))
