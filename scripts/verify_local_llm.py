"""Smoke-test a local OpenAI-compatible LLM without printing its API key."""
import argparse
import json
import os
import pathlib
import time
import urllib.error
import urllib.request


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default="http://127.0.0.1:8001/v1")
    parser.add_argument("--secret-file", help="Otherwise reads VLLM_API_KEY from the environment")
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    key = next(
        line.split("=", 1)[1].strip()
        for line in pathlib.Path(args.secret_file).read_text().splitlines()
        if line.startswith("VLLM_API_KEY=")
    ) if args.secret_file else os.environ["VLLM_API_KEY"]
    try:
        urllib.request.urlopen(args.url + "/models", timeout=10)
    except urllib.error.HTTPError as error:
        assert error.code == 401, error.code
    else:
        raise AssertionError("Unauthenticated model access was allowed")
    payload = {
        "model": "enotebook-local",
        "messages": [
            {"role": "system", "content": "Chỉ trả JSON hợp lệ. Không suy đoán thông tin không có trong biên bản."},
            {"role": "user", "content": (
                "Biên bản: Lan được giao hoàn thành báo cáo trước ngày 30/09/2026. "
                "Minh kiểm thử phần đăng nhập, chưa chốt hạn. Ngân sách chưa được quyết định. "
                "Trả JSON với các khóa: nguoi_bao_cao, han_bao_cao (YYYY-MM-DD), "
                "nguoi_kiem_thu, han_kiem_thu (null nếu không rõ), ngan_sach (null nếu không rõ)."
            )},
        ],
        "max_tokens": 256,
        "temperature": 0,
        "response_format": {"type": "json_object"},
    }
    request = urllib.request.Request(
        args.url + "/chat/completions",
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json", "Authorization": "Bearer " + key},
    )
    started = time.monotonic()
    with urllib.request.urlopen(request, timeout=120) as response:
        result = json.load(response)
    elapsed = round(time.monotonic() - started, 2)
    message = result["choices"][0]["message"]
    answer = json.loads(message["content"])
    assert answer["nguoi_bao_cao"] == "Lan", answer
    assert answer["han_bao_cao"] == "2026-09-30", answer
    assert answer["nguoi_kiem_thu"] == "Minh", answer
    assert answer["han_kiem_thu"] is None, answer
    assert answer["ngan_sach"] is None, answer
    assert not message.get("reasoning_content"), "Thinking was not disabled"
    evidence = {"passed": True, "seconds": elapsed, "answer": answer, "usage": result.get("usage")}
    pathlib.Path(args.output).write_text(json.dumps(evidence, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(evidence, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()
