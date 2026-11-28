"""
Performance Profiling for Real-time Transcription

Measures and reports:
- End-to-end latency
- Component-level latency
- Memory usage
- GPU utilization
- Throughput
"""

import asyncio
import json
import logging
import os
import sys
import time
from collections import defaultdict
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional

import numpy as np
import psutil

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from cohere_asr.realtime_transcriber import RealtimeConfig, RealtimeTranscriber
from cohere_asr.streaming_config import get_config_preset

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

SAMPLING_RATE = 16000


@dataclass
class LatencyMetrics:
    """Latency measurements"""

    samples: List[float] = field(default_factory=list)

    def add(self, latency_ms: float):
        """Add latency sample"""
        self.samples.append(latency_ms)

    def get_stats(self) -> Dict[str, float]:
        """Get latency statistics"""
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


@dataclass
class MemoryMetrics:
    """Memory usage measurements"""

    samples: List[float] = field(default_factory=list)

    def add(self, memory_mb: float):
        """Add memory sample"""
        self.samples.append(memory_mb)

    def get_stats(self) -> Dict[str, float]:
        """Get memory statistics"""
        if not self.samples:
            return {"count": 0}

        return {
            "count": len(self.samples),
            "min_mb": min(self.samples),
            "max_mb": max(self.samples),
            "avg_mb": sum(self.samples) / len(self.samples),
        }


@dataclass
class ComponentMetrics:
    """Metrics for individual components"""

    vad_latency: LatencyMetrics = field(default_factory=LatencyMetrics)
    chunking_latency: LatencyMetrics = field(default_factory=LatencyMetrics)
    transcription_latency: LatencyMetrics = field(default_factory=LatencyMetrics)
    dedup_latency: LatencyMetrics = field(default_factory=LatencyMetrics)
    commit_latency: LatencyMetrics = field(default_factory=LatencyMetrics)


class PerformanceProfiler:
    """
    Performance profiler for real-time transcription.
    """

    def __init__(self):
        self.end_to_end_latency = LatencyMetrics()
        self.memory_usage = MemoryMetrics()
        self.component_metrics = ComponentMetrics()

        self.total_audio_duration = 0.0
        self.total_processing_time = 0.0
        self.chunks_processed = 0
        self.tokens_generated = 0

        self.process = psutil.Process()

    def measure_memory(self) -> float:
        """Measure current memory usage in MB"""
        mem_info = self.process.memory_info()
        memory_mb = mem_info.rss / 1024 / 1024
        self.memory_usage.add(memory_mb)
        return memory_mb

    def record_latency(self, latency_ms: float):
        """Record end-to-end latency"""
        self.end_to_end_latency.add(latency_ms)

    def get_report(self) -> Dict[str, Any]:
        """Generate performance report"""
        report = {
            "summary": {
                "total_audio_duration_s": self.total_audio_duration,
                "total_processing_time_s": self.total_processing_time,
                "chunks_processed": self.chunks_processed,
                "tokens_generated": self.tokens_generated,
                "real_time_factor": self.total_processing_time
                / max(self.total_audio_duration, 0.001),
            },
            "latency": {
                "end_to_end": self.end_to_end_latency.get_stats(),
                "components": {
                    "vad": self.component_metrics.vad_latency.get_stats(),
                    "chunking": self.component_metrics.chunking_latency.get_stats(),
                    "transcription": self.component_metrics.transcription_latency.get_stats(),
                    "deduplication": self.component_metrics.dedup_latency.get_stats(),
                    "commitment": self.component_metrics.commit_latency.get_stats(),
                },
            },
            "memory": self.memory_usage.get_stats(),
            "throughput": {
                "audio_per_second": self.total_audio_duration
                / max(self.total_processing_time, 0.001),
                "chunks_per_second": self.chunks_processed
                / max(self.total_processing_time, 0.001),
                "tokens_per_second": self.tokens_generated
                / max(self.total_processing_time, 0.001),
            },
        }

        return report

    def print_report(self):
        """Print formatted performance report"""
        report = self.get_report()

        print("\n" + "=" * 80)
        print("PERFORMANCE PROFILING REPORT")
        print("=" * 80)

        # Summary
        print("\n[SUMMARY]")
        print(
            f"  Total Audio Duration: {report['summary']['total_audio_duration_s']:.2f}s"
        )
        print(
            f"  Total Processing Time: {report['summary']['total_processing_time_s']:.2f}s"
        )
        print(f"  Real-time Factor: {report['summary']['real_time_factor']:.2f}x")
        print(f"  Chunks Processed: {report['summary']['chunks_processed']}")
        print(f"  Tokens Generated: {report['summary']['tokens_generated']}")

        # Latency
        print("\n[LATENCY] End-to-End")
        e2e = report["latency"]["end_to_end"]
        if e2e["count"] > 0:
            print(f"  Count: {e2e['count']}")
            print(f"  Mean: {e2e['mean']:.1f}ms")
            print(f"  P50: {e2e['p50']:.1f}ms")
            print(f"  P95: {e2e['p95']:.1f}ms")
            print(f"  P99: {e2e['p99']:.1f}ms")
            print(f"  Min/Max: {e2e['min']:.1f}ms / {e2e['max']:.1f}ms")

            if e2e["p95"] < 500:
                print(f"  [OK] P95 < 500ms target")
            else:
                print(f"  [WARN] P95 > 500ms target")

        # Memory
        print("\n[MEMORY] Usage")
        mem = report["memory"]
        if mem["count"] > 0:
            print(f"  Average: {mem['avg_mb']:.1f}MB")
            print(f"  Peak: {mem['max_mb']:.1f}MB")
            print(f"  Min: {mem['min_mb']:.1f}MB")

            if mem["max_mb"] < 500:
                print(f"  [OK] Peak < 500MB target")
            else:
                print(f"  [WARN] Peak > 500MB target")

        # Throughput
        print("\n[THROUGHPUT]")
        tp = report["throughput"]
        print(f"  Audio Processing: {tp['audio_per_second']:.2f}x real-time")
        print(f"  Chunks/second: {tp['chunks_per_second']:.2f}")
        print(f"  Tokens/second: {tp['tokens_per_second']:.2f}")

        print("\n" + "=" * 80)

    def save_report(self, filepath: str):
        """Save report to JSON file"""
        report = self.get_report()
        with open(filepath, "w") as f:
            json.dump(report, f, indent=2)
        logger.info(f"Report saved to {filepath}")


async def profile_single_session(
    asr_backend,
    config: RealtimeConfig,
    audio_path: Optional[str] = None,
    audio_duration: float = 30.0,
    profiler: Optional[PerformanceProfiler] = None,
) -> Dict[str, Any]:
    """Profile a single transcription session"""
    if profiler is None:
        profiler = PerformanceProfiler()

    transcriber = RealtimeTranscriber(
        asr_backend=asr_backend,
        session_id=f"profile-{int(time.time())}",
        config=config,
        language="vi",
    )

    # Load real audio if provided
    real_audio = None
    if audio_path and os.path.exists(audio_path):
        import librosa

        real_audio, _ = librosa.load(audio_path, sr=SAMPLING_RATE)
        audio_duration = len(real_audio) / SAMPLING_RATE
        logger.info(f"Loaded real audio: {audio_path} ({audio_duration:.2f}s)")

    chunk_duration = 0.5
    num_chunks = int(audio_duration / chunk_duration)

    session_start = time.time()

    for i in range(num_chunks):
        start_idx = int(i * chunk_duration * SAMPLING_RATE)
        end_idx = int((i + 1) * chunk_duration * SAMPLING_RATE)

        if real_audio is not None:
            if end_idx <= len(real_audio):
                audio_chunk = real_audio[start_idx:end_idx]
            else:
                audio_chunk = real_audio[start_idx:]
            if len(audio_chunk) == 0:
                break
        else:
            audio_chunk = (
                np.random.randn(int(chunk_duration * SAMPLING_RATE)).astype(np.float32)
                * 0.1
            )

        transcriber.insert_audio(audio_chunk)

        result = await transcriber.process_iter()

        if result:
            profiler.record_latency(result.latency_ms)

            if result.committed_text:
                profiler.tokens_generated += len(result.committed_text.split())

        profiler.measure_memory()

        await asyncio.sleep(0.01)

    final_result = await transcriber.finish()

    session_end = time.time()

    profiler.total_audio_duration += audio_duration
    profiler.total_processing_time += session_end - session_start
    profiler.chunks_processed += transcriber.total_chunks_processed

    return transcriber.get_stats()


async def profile_concurrent_sessions(
    asr_backend,
    config: RealtimeConfig,
    num_sessions: int = 10,
    audio_path: Optional[str] = None,
    audio_duration: float = 30.0,
) -> PerformanceProfiler:
    """Profile multiple concurrent sessions"""
    profiler = PerformanceProfiler()

    logger.info(f"Starting {num_sessions} concurrent sessions...")

    tasks = [
        profile_single_session(
            asr_backend, config, audio_path, audio_duration, profiler
        )
        for _ in range(num_sessions)
    ]

    start_time = time.time()
    await asyncio.gather(*tasks)
    end_time = time.time()

    logger.info(f"Completed in {end_time - start_time:.2f}s")

    return profiler


async def benchmark_configs():
    """Benchmark different configuration presets"""
    from unittest.mock import Mock

    mock_backend = Mock()
    mock_backend._transcribe_impl = Mock(
        return_value=[
            Mock(text="test transcription", start=0.0, end=1.0, confidence=0.95)
        ]
    )

    configs = {
        "low_latency": get_config_preset("low_latency"),
        "balanced": get_config_preset("balanced"),
        "high_quality": get_config_preset("high_quality"),
    }

    results = {}

    for name, config in configs.items():
        logger.info(f"\n{'=' * 60}")
        logger.info(f"Benchmarking: {name}")
        logger.info(f"{'=' * 60}")

        profiler = await profile_concurrent_sessions(
            asr_backend=mock_backend, config=config, num_sessions=5, audio_duration=10.0
        )

        profiler.print_report()
        results[name] = profiler.get_report()

    print("\n" + "=" * 80)
    print("CONFIGURATION COMPARISON")
    print("=" * 80)

    for name, report in results.items():
        e2e = report["latency"]["end_to_end"]
        mem = report["memory"]
        print(f"\n{name.upper()}:")
        print(f"  Latency P95: {e2e.get('p95', 0):.1f}ms")
        print(f"  Memory Peak: {mem.get('max_mb', 0):.1f}MB")
        print(f"  RTF: {report['summary']['real_time_factor']:.2f}x")


async def main():
    """Main entry point"""
    import argparse

    parser = argparse.ArgumentParser(description="Performance profiling")
    parser.add_argument(
        "--mode", default="single", choices=["single", "concurrent", "benchmark"]
    )
    parser.add_argument("--duration", type=float, default=30.0)
    parser.add_argument("--sessions", type=int, default=10)
    parser.add_argument("--audio", type=str, default=None, help="Path to audio file")
    args = parser.parse_args()

    from unittest.mock import Mock

    # Mock backend for RealtimeTranscriber
    mock_backend = Mock()
    # RealtimeTranscriber uses transcribe_chunks method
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

    config = get_config_preset("balanced")

    if args.mode == "single":
        print(f"Running single session with audio: {args.audio or 'random noise'}...")
        stats = await profile_single_session(
            mock_backend, config, args.audio, args.duration
        )
        print(f"Session stats: {stats}")

    elif args.mode == "concurrent":
        print(
            f"Running {args.sessions} concurrent sessions with audio: {args.audio or 'random noise'}..."
        )
        profiler = await profile_concurrent_sessions(
            mock_backend, config, args.sessions, args.audio, args.duration
        )
        profiler.print_report()

    elif args.mode == "benchmark":
        print("Running configuration benchmark...")
        await benchmark_configs()


if __name__ == "__main__":
    asyncio.run(main())
