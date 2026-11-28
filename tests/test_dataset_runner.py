"""
Automated test runner for my_dataset
Tests all 30 audio files and compares with ground truth
"""

import json
import os
import time
import logging
from pathlib import Path
from typing import Dict, List, Optional

import librosa
import requests
from test_metrics import calculate_der, calculate_rtf, calculate_wer

logger = logging.getLogger("dataset_runner")
error_log_path = Path("benchmark_results/errors.log")
error_log_path.parent.mkdir(exist_ok=True)


def log_error(file_name: str, config: str, error_type: str, message: str):
    """Log error to file with timestamp"""
    timestamp = time.strftime("%Y-%m-%d %H:%M:%S")
    log_entry = f"[{timestamp}] {file_name} | {config} | {error_type} | {message}\n"
    with open(error_log_path, "a", encoding="utf-8") as f:
        f.write(log_entry)
    logger.error(f"{file_name}: {error_type} - {message}")


class DatasetRunner:
    def __init__(
        self,
        dataset_path: str = "my_dataset",
        server_url: str = "http://localhost:2001",
        num_files: int = 30,
    ):
        self.dataset_path = Path(dataset_path)
        self.server_url = server_url
        self.results = []
        self.num_files = num_files

    def check_server_health(self) -> bool:
        """Check if server is healthy"""
        try:
            response = requests.get(f"{self.server_url}/health", timeout=5)
            return response.status_code == 200
        except:
            return False

    def test_single_file(
        self, audio_path: Path, transcript_path: Path, config: Dict
    ) -> Optional[Dict]:
        """Test a single audio file"""
        print(f"\n{'=' * 60}")
        print(f"Testing: {audio_path.name}")
        print(f"Config: {config.get('name', 'default')}")

        # Health check
        if not self.check_server_health():
            print(f"⚠️  Server health check failed!")
            log_error(audio_path.name, config.get("name", "default"), "HEALTH_CHECK", "Server not responding")
            return None

        # Read ground truth
        try:
            with open(transcript_path, "r", encoding="utf-8") as f:
                ground_truth = f.read().strip()
        except Exception as e:
            print(f"❌ Error reading transcript: {e}")
            log_error(audio_path.name, config.get("name", "default"), "READ_ERROR", str(e))
            return None

        # Get audio duration
        try:
            audio_duration = librosa.get_duration(path=str(audio_path))
        except Exception as e:
            print(f"⚠️  Could not get audio duration: {e}")
            audio_duration = 0

        # Upload and transcribe
        try:
            with open(audio_path, "rb") as f:
                files = {"file": f}
                data = {
                    "language": config.get("language", "vi"),
                    "use_vad_chunking": str(config.get("use_vad", False)).lower(),
                    "vad_type": config.get("vad_type", "silero"),  # 'silero' or 'ten'
                    "use_diarization": str(
                        config.get("use_diarization", False)
                    ).lower(),
                    "use_dedup": str(config.get("use_dedup", False)).lower(),
                    "use_enhancement": str(
                        config.get("use_enhancement", False)
                    ).lower(),
                    "chunk_size": str(config.get("chunk_size", 25.0)),
                    "chunk_overlap": str(config.get("chunk_overlap", 1.0)),
                    "silence_threshold": str(config.get("silence_threshold", 0.5)),
                    "dedup_overlap": str(config.get("dedup_overlap", 0.5)),
                }

                print(f"📤 Uploading {audio_path.name} ({audio_duration:.1f}s)...")
                print(
                    f"   Config: VAD={config.get('use_vad', False)}, vad_type={config.get('vad_type', 'silero')}, Dedup={config.get('use_dedup', False)}, Enhance={config.get('use_enhancement', False)}"
                )

                start_time = time.time()
                response = requests.post(
                    f"{self.server_url}/transcribe_file",
                    files=files,
                    data=data,
                    timeout=600,  # 10 minutes
                )
                processing_time = time.time() - start_time

                print(f"✅ Received response in {processing_time:.1f}s")

        except requests.exceptions.Timeout:
            print(f"❌ Timeout after 600s - file too long or server stuck")
            print(f"   Audio duration: {audio_duration:.1f}s")
            log_error(audio_path.name, config.get("name", "default"), "TIMEOUT", f"Audio {audio_duration:.1f}s, waited 600s")
            return None
        except Exception as e:
            print(f"❌ Error during transcription: {e}")
            log_error(audio_path.name, config.get("name", "default"), "TRANSCRIPTION_ERROR", str(e))
            return None

        if response.status_code != 200:
            print(f"❌ Server error: {response.status_code}")
            return None

        result = response.json()

        # Extract transcript - FIX: Handle new format
        hypothesis = ""

        # New format: results[0].transcript
        if "results" in result and len(result["results"]) > 0:
            hypothesis = result["results"][0].get("transcript", "")
        # Fallback: old format
        elif "lines" in result and result["lines"]:
            hypothesis = " ".join([line.get("text", "") for line in result["lines"]])
        elif "transcript" in result:
            hypothesis = result["transcript"]

        if not hypothesis or not hypothesis.strip():
            print(f"⚠️  Empty transcription!")
            log_error(audio_path.name, config.get("name", "default"), "EMPTY_TRANSCRIPT", "Server returned empty text")
            hypothesis = ""

        # Calculate metrics
        wer_metrics = calculate_wer(ground_truth, hypothesis)
        rtf = calculate_rtf(processing_time, audio_duration)

        # DER calculation (if speakers available)
        der_metrics = {"der": 0.0}
        if "results" in result and len(result["results"]) > 0:
            segments = result["results"][0].get("segments", [])
            if segments:
                der_metrics = {"der": 0.0, "segments_count": len(segments)}

        # Print results
        print(f"⏱️  Processing time: {processing_time:.2f}s")
        print(f"🎵 Audio duration: {audio_duration:.2f}s")
        print(f"📊 RTF: {rtf}")
        print(f"📝 WER: {wer_metrics['wer']}%")
        print(f"✅ Accuracy: {wer_metrics['accuracy']}%")
        print(
            f"📊 Errors: S={wer_metrics['substitutions']}, D={wer_metrics['deletions']}, I={wer_metrics['insertions']}"
        )

        # Show sample
        print(f"\n📄 Ground Truth (first 150 chars):")
        print(f"   {ground_truth[:150]}...")
        print(f"\n🎤 Transcription (first 150 chars):")
        print(f"   {hypothesis[:150]}...")

        return {
            "file": audio_path.name,
            "config": config.get("name", "default"),
            "audio_duration": round(audio_duration, 2),
            "processing_time": round(processing_time, 2),
            "rtf": rtf,
            "wer": wer_metrics["wer"],
            "accuracy": wer_metrics["accuracy"],
            "substitutions": wer_metrics["substitutions"],
            "deletions": wer_metrics["deletions"],
            "insertions": wer_metrics["insertions"],
            "total_words": wer_metrics["total_words"],
            "der": der_metrics.get("der", 0.0),
            "segments_count": der_metrics.get("segments_count", 0),
            "ground_truth": ground_truth,
            "hypothesis": hypothesis,
            "timestamp": time.strftime("%Y-%m-%d %H:%M:%S"),
        }

    def run_all_tests(self, config: Dict) -> List[Dict]:
        """Run tests on all files in dataset"""
        print(f"\n{'=' * 60}")
        print(f"🚀 Starting test run with config: {config.get('name', 'default')}")
        print(f"{'=' * 60}")

        results = []

        # Test each folder (1 to num_files)
        for i in range(1, self.num_files + 1):
            folder = self.dataset_path / str(i)
            audio_file = folder / f"{i}.wav"
            transcript_file = folder / "transcript.txt"

            if not audio_file.exists():
                print(f"⚠️  Skipping {i}: audio file not found")
                continue

            if not transcript_file.exists():
                print(f"⚠️  Skipping {i}: transcript file not found")
                continue

            result = self.test_single_file(audio_file, transcript_file, config)
            if result:
                results.append(result)

        return results

    def print_summary(self, results: List[Dict]):
        """Print summary statistics"""
        if not results:
            print("\n❌ No results to summarize")
            return

        print(f"\n{'=' * 60}")
        print(f"📊 SUMMARY - {results[0]['config']}")
        print(f"{'=' * 60}")

        total_files = len(results)
        avg_wer = sum(r["wer"] for r in results) / total_files
        avg_accuracy = sum(r["accuracy"] for r in results) / total_files
        avg_rtf = sum(r["rtf"] for r in results) / total_files
        avg_processing_time = sum(r["processing_time"] for r in results) / total_files

        print(f"📁 Total files tested: {total_files}")
        print(f"📊 Average WER: {avg_wer:.2f}%")
        print(f"✅ Average Accuracy: {avg_accuracy:.2f}%")
        print(f"⚡ Average RTF: {avg_rtf:.3f}")
        print(f"⏱️  Average processing time: {avg_processing_time:.2f}s")
        print(f"🎯 Best WER: {min(r['wer'] for r in results):.2f}%")
        print(f"⚠️  Worst WER: {max(r['wer'] for r in results):.2f}%")

        # Files with high WER
        high_wer_files = [r for r in results if r["wer"] > 15]
        if high_wer_files:
            print(f"\n⚠️  Files with WER > 15%:")
            for r in sorted(high_wer_files, key=lambda x: x["wer"], reverse=True):
                print(f"   - {r['file']}: {r['wer']}%")

    def save_results(self, results: List[Dict], filename: str):
        """Save results to JSON file"""
        output = {
            "config": results[0]["config"] if results else "unknown",
            "total_files": len(results),
            "timestamp": time.strftime("%Y-%m-%d %H:%M:%S"),
            "summary": {
                "avg_wer": round(sum(r["wer"] for r in results) / len(results), 2)
                if results
                else 0,
                "avg_accuracy": round(
                    sum(r["accuracy"] for r in results) / len(results), 2
                )
                if results
                else 0,
                "avg_rtf": round(sum(r["rtf"] for r in results) / len(results), 3)
                if results
                else 0,
                "best_wer": round(min(r["wer"] for r in results), 2) if results else 0,
                "worst_wer": round(max(r["wer"] for r in results), 2) if results else 0,
            },
            "results": results,
        }

        with open(filename, "w", encoding="utf-8") as f:
            json.dump(output, f, ensure_ascii=False, indent=2)

        print(f"\n✅ Results saved to {filename}")


def main():
    """Main test runner"""
    # Test configurations
    configs = [
        {
            "name": "vad_only_v2",  # Test VAD-enabled engine
            "language": "vi",
            "use_vad": True,
            "use_diarization": False,
            "use_dedup": False,
            "use_enhancement": False,
        }
    ]

    runner = DatasetRunner(num_files=5)  # Test only 5 files

    # Test each config
    for config in configs:
        results = runner.run_all_tests(config)
        runner.print_summary(results)
        runner.save_results(results, f"test_results_{config['name']}.json")

        print(f"\n⏸️  Waiting 5 seconds before next config...")
        time.sleep(5)


if __name__ == "__main__":
    main()
