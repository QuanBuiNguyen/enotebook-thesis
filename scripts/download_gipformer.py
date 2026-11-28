import os
import requests
import zipfile
import argparse
from pathlib import Path

def download_file(url: str, dest_path: str):
    print(f"Downloading {url}...")
    response = requests.get(url, stream=True)
    response.raise_for_status()
    
    total_size = int(response.headers.get('content-length', 0))
    block_size = 1024 * 1024 # 1MB
    
    downloaded = 0
    with open(dest_path, 'wb') as f:
        for data in response.iter_content(block_size):
            downloaded += len(data)
            f.write(data)
            if total_size > 0:
                percent = int(50 * downloaded / total_size)
                print(f"\r[{'=' * percent}{' ' * (50 - percent)}] {downloaded}/{total_size} bytes", end="")
    print("\nDownload complete.")

def main():
    parser = argparse.ArgumentParser(description="Download Gipformer-65M ONNX model")
    parser.add_argument("--dir", type=str, default="models/gipformer-65m", help="Directory to save the model")
    args = parser.parse_args()

    model_dir = Path(args.dir)
    model_dir.mkdir(parents=True, exist_ok=True)

    # Base URL for the model files from HF hub
    base_url = "https://huggingface.co/g-group-ai-lab/gipformer-65M-rnnt/resolve/main/onnx"
    
    # Files to download (int8 quantized versions for edge inference)
    files = [
        "encoder.int8.onnx",
        "decoder.int8.onnx", 
        "joiner.int8.onnx",
        "tokens.txt"
    ]

    for file_name in files:
        file_url = f"{base_url}/{file_name}"
        dest_path = model_dir / file_name
        if not dest_path.exists():
            download_file(file_url, str(dest_path))
        else:
            print(f"File {file_name} already exists. Skipping.")

    print(f"\nModel successfully downloaded to {model_dir}")
    print("You can now use GipformerBackend with this directory.")

if __name__ == "__main__":
    main()
