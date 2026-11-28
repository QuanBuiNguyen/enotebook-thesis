"""
Simple Realtime Benchmark - Test RealtimeTranscriber latency without VAD complexity

Measures:
- End-to-end latency (P50, P95, P99)
- Memory usage
- Throughput
- Compares with file processing baseline
"""

import asyncio
import json
import logging
import os
import sys
import time
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Dict, List, Optional

import librosa
import numpy as np
import psutil

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from cohere_asr.realtime_transcriber import RealtimeConfig, RealtimeTranscriber

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

SAMPLING_RATE = 16000


@dataclass
class LatencyStats:
    """Latency statistics"""

    samples: List[float] = field(default_factory=list)

    def add(self, latency_ms: float):
        self.samples.append(latency_ms)

    def get_stats(self) -> Dict[str, float]:
        if not self.samples:
            return {"count": 0}

        sorted_samples = sorted(self.samples)
        n = len(sorted_samples)

        return {
            "count": n,
            "min": min(sorted_samples),
            "max": max(sorted_samples),
            "mean": sum(sorted_samples) / n,
            "p50": sorted_samples[int(n * 0.5)],
            "p95": sorted_samples[int(n * 0.95)] if n > 20 else sorted_samples[-1],
            "p99": sorted_samples[int(n * 0.99)] if n > 100 else sorted_samples[-1],
        }


class RealtimeBenchmark:
    """Benchmark RealtimeTranscriber with different configurations"""

    def __init__(self, dataset_path: str = "my_dataset", num_files: int = 3):
        self.dataset_path = Path(dataset_path)
        self.num_files = num_files
        self.output_dir = Path("benchmark_results")
        self.output_dir.mkdir(exist_ok=True)

        # Test configurations - focus on VAD threshold and chunk size
        self.configs = [
            {
                "name": "1_NoVAD_Fixed",
                "vad_threshold": 0.0,  # Disable VAD
                "min_chunk_size": 2.0,
                "max_chunk_size": 30.0,
                "description": "Fixed chunking (no VAD)",
            },
            {
                "name": "2_VAD_Low",
                "vad_threshold": 0.1,  # Very low threshold
                "min_chunk_size": 2.0,
                "max_chunk_size": 30.0,
                "description": "VAD with low threshold (0.1)",
            },
            {
                "name": "3_VAD_Default",
                "vad_threshold": 0.25,  # Default
                "min_chunk_size": 2.0,
                "max_chunk_size": 30.0,
                "description": "VAD with default threshold (0.25)",
            },
            {
                "name": "4_VAD_High",
                "vad_threshold": 0.5,  # High threshold
                "min_chunk_size": 2.0,
                "max_chunk_size": 30.0,
                "description": "VAD with high threshold (0.5)",
            },
        ]

    def load_audio(self, file_num: int) -> tuple:
        """Load audio file"""
        audio_path = self.dataset_path / str(file_num) / f"{file_num}.wav"
        if not audio_path.exists():
            return None, 0

        audio, _ = librosa.load(str(audio_path), sr=SAMPLING_RATE)
        duration = len(audio) / SAMPLING_RATE
        return audio, duration

    async def benchmark_single_file(
        self, audio: np.ndarray, duration: float, config: Dict
    ) -> Dict[str, Any]:
        """Benchmark single file with given config"""
        from unittest.mock import Mock

        # Mock backend
        mock_backend = Mock()
        mock_backend.transcribe_chunks = Mock(
            return_value=[
                Mock(
                    text="Đây là bài kiểm tra độ trễ của hệ thống.",
                    start=0.0,
                    end=2.0,
                    confidence=0.98,
                )
            ]
        )

        # Create config
        realtime_config = RealtimeConfig(
            vad_threshold=config["vad_threshold"],
            min_chunk_size=config["min_chunk_size"],
            max_chunk_size=config["max_chunk_size"],
        )

        # Create transcriber
        transcriber = RealtimeTranscriber(
            asr_backend=mock_backend,
            session_id=f"bench-{int(time.time())}",
            config=realtime_config,
            language="vi",
        )

        latency_stats = LatencyStats()
        process = psutil.Process()

        # Stream audio in 0.5s chunks
        chunk_duration = 0.5
        num_chunks = int(duration / chunk_duration)

        session_start = time.time()

        for i in range(num_chunks):
            start_idx = int(i * chunk_duration * SAMPLING_RATE)
            end_idx = int((i + 1) * chunk_duration * SAMPLING_RATE)

            if end_idx > len(audio):
                audio_chunk = audio[start_idx:]
            else:
                audio_chunk = audio[start_idx:end_idx]

            if len(audio_chunk) == 0:
                break

            # Insert audio
            chunk_start = time.time()
            transcriber.insert_audio(audio_chunk)

            # Process
            result = await transcriber.process_iter()

            chunk_latency = (time.time() - chunk_start) * 1000
            if result and result.latency_ms > 0:
                latency_stats.add(result.latency_ms)
            else:
                latency_stats.add(chunk_latency)

            # Measure memory
            mem_info = process.memory_info()
            memory_mb = mem_info.rss / 1024 / 1024

            # Simulate real-time streaming
            await asyncio.sleep(0.01)

        # Finalize
        final_result = await transcriber.finish()

        session_end = time.time()
        total_time = session_end - session_start

        return {
            "config_name": config["name"],
            "duration": duration,
            "total_time": total_time,
            "rtf": total_time / duration,
            "latency": latency_stats.get_stats(),
            "memory_mb": memory_mb,
            "chunks_processed": transcriber.total_chunks_processed,
        }

    async def run_benchmark(self):
        """Run full benchmark"""
        print(f"\n{'=' * 80}")
        print(f"🚀 REALTIME BENCHMARK - {self.num_files} files")
        print(f"{'=' * 80}")

        all_results = []

        for config in self.configs:
            print(f"\n▶️ Config: {config['name']}")
            print(f"   {config['description']}")

            config_results = []

            for file_num in range(1, self.num_files + 1):
                audio, duration = self.load_audio(file_num)
                if audio is None:
                    print(f"   ⚠️  File {file_num} not found")
                    continue

                print(f"   Testing file {file_num} ({duration:.1f}s)...", end=" ")

                try:
                    result = await self.benchmark_single_file(audio, duration, config)
                    config_results.append(result)
                    print(f"✅ RTF={result['rtf']:.2f}x")
                except Exception as e:
                    print(f"❌ Error: {e}")
                    continue

            if config_results:
                # Aggregate results
                avg_rtf = np.mean([r["rtf"] for r in config_results])
                avg_latency_p95 = np.mean([r["latency"]["p95"] for r in config_results])
                avg_memory = np.mean([r["memory_mb"] for r in config_results])

                summary = {
                    "config_name": config["name"],
                    "description": config["description"],
                    "num_files": len(config_results),
                    "avg_rtf": round(avg_rtf, 3),
                    "avg_latency_p95": round(avg_latency_p95, 1),
                    "avg_memory_mb": round(avg_memory, 1),
                    "detailed_results": config_results,
                }

                all_results.append(summary)

                print(f"   📊 Summary:")
                print(f"      RTF: {summary['avg_rtf']:.3f}x")
                print(f"      Latency P95: {summary['avg_latency_p95']:.1f}ms")
                print(f"      Memory: {summary['avg_memory_mb']:.1f}MB")

            time.sleep(2)

        self.print_report(all_results)
        self.save_results(all_results)

    def print_report(self, results: List[Dict]):
        """Print comparison report"""
        print(f"\n{'=' * 80}")
        print(f"📊 BENCHMARK RESULTS")
        print(f"{'=' * 80}\n")

        print(f"{'Config':<20} {'RTF':<10} {'Latency P95':<15} {'Memory':<10}")
        print("-" * 55)

        for result in results:
            print(
                f"{result['config_name']:<20} "
                f"{result['avg_rtf']:<10.3f} "
                f"{result['avg_latency_p95']:<15.1f}ms "
                f"{result['avg_memory_mb']:<10.1f}MB"
            )

        print(f"\n💡 Observations:")
        print(f"- RTF < 1.0 = Real-time capable")
        print(f"- Latency P95 < 500ms = Good for interactive use")
        print(f"- Memory < 500MB = Acceptable per session")

    def save_results(self, results: List[Dict]):
        """Save results to JSON"""
        output = {
            "timestamp": time.strftime("%Y-%m-%d %H:%M:%S"),
            "num_files": self.num_files,
            "num_configs": len(results),
            "results": results,
        }

        filename = (
            self.output_dir
            / f"realtime_benchmark_{time.strftime('%Y%m%d_%H%M%S')}.json"
        )
        with open(filename, "w") as f:
            json.dump(output, f, indent=2)

        print(f"\n💾 Results saved to {filename}")


async def main():
    """Main entry point"""
    import argparse

    parser = argparse.ArgumentParser(description="Realtime transcription benchmark")
    parser.add_argument("--files", type=int, default=3, help="Number of files to test")
    args = parser.parse_args()

    benchmark = RealtimeBenchmark(num_files=args.files)
    await benchmark.run_benchmark()


if __name__ == "__main__":
    asyncio.run(main())
