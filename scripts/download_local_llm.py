"""Download a pinned public model snapshot before entering an air-gapped network."""
import argparse
import hashlib
import json
import pathlib
import urllib.request


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--destination", required=True)
    args = parser.parse_args()
    repo = "cyankiwi/Qwen3.5-9B-AWQ-4bit"
    revision = "156edc4bbeb8d1910ee7be9196bafaf1bc052156"
    destination = pathlib.Path(args.destination)
    destination.mkdir(parents=True, exist_ok=True)
    url = f"https://huggingface.co/api/models/{repo}/revision/{revision}?blobs=true"
    with urllib.request.urlopen(url, timeout=60) as response:
        metadata = json.load(response)
    manifest = {"repo": repo, "revision": revision, "files": {}}
    for item in metadata["siblings"]:
        name = item["rfilename"]
        relative = pathlib.PurePosixPath(name)
        if relative.is_absolute() or ".." in relative.parts:
            raise ValueError("Unsafe snapshot path")
        target = destination / name
        target.parent.mkdir(parents=True, exist_ok=True)
        expected_hash = item.get("lfs", {}).get("sha256")
        if not target.exists():
            print(f"Downloading {name}", flush=True)
            partial = target.with_name(target.name + ".partial")
            with urllib.request.urlopen(
                f"https://huggingface.co/{repo}/resolve/{revision}/{name}", timeout=120
            ) as response, partial.open("wb") as output:
                while chunk := response.read(8 * 1024 * 1024):
                    output.write(chunk)
            partial.replace(target)
        digest = hashlib.sha256()
        with target.open("rb") as source:
            while chunk := source.read(8 * 1024 * 1024):
                digest.update(chunk)
        actual = digest.hexdigest()
        if expected_hash and actual != expected_hash:
            raise ValueError(f"Checksum mismatch: {name}; remove this file and retry")
        manifest["files"][name] = {"sha256": actual, "bytes": target.stat().st_size}
        print(f"Verified {name}", flush=True)
    (destination / "snapshot-manifest.json").write_text(
        json.dumps(manifest, indent=2) + "\n", encoding="utf-8"
    )
    print("Snapshot complete", flush=True)


if __name__ == "__main__":
    main()
