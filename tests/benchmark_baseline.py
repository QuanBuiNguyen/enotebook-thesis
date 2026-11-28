"""
Benchmark Baseline - Performance metrics for Sprint 1

Measures:
- Transcription time per audio duration
- Memory usage per file size  
- Chunk building performance
- Deduplication performance
"""

import sys
import os
import time
import json
import psutil
import numpy as np
from dataclasses import dataclass, asdict
from datetime import datetime

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))


@dataclass
class BenchmarkResult:
    """Single benchmark result"""
    test_name: str
    duration_s: float
    memory_mb: float
    audio_duration_s: float
    throughput: float  # audio_seconds / wall_clock_seconds


class BenchmarkRunner:
    """Run benchmarks and save results"""
    
    def __init__(self):
        self.results = []
        self.process = psutil.Process()
    
    def measure_memory(self) -> float:
        """Get current memory usage in MB"""
        return self.process.memory_info().rss / 1024 / 1024
    
    def create_test_audio(self, duration_s: float, sample_rate: int = 16000) -> np.ndarray:
        """Create test audio"""
        samples = int(duration_s * sample_rate)
        return np.random.randn(samples).astype(np.float32) * 0.1
    
    def benchmark_transcription_engine(self) -> BenchmarkResult:
        """Benchmark token estimation"""
        from cohere_asr.transcription_engine import CohereTranscriptionEngine
        from cohere_asr.cohere_backend import CohereASR
        
        asr = CohereASR()
        engine = CohereTranscriptionEngine(asr)
        
        # Measure token estimation
        test_durations = [5, 10, 25, 30]
        
        start_mem = self.measure_memory()
        start_time = time.time()
        
        for _ in range(100):
            for dur in test_durations:
                tokens = engine.estimate_tokens(dur)
        
        elapsed = time.time() - start_time
        memory = self.measure_memory() - start_mem
        
        total_audio = sum(test_durations) * 100
        
        return BenchmarkResult(
            test_name="token_estimation",
            duration_s=elapsed or 0.001,
            memory_mb=abs(memory),
            audio_duration_s=total_audio,
            throughput=total_audio / (elapsed or 0.001)
        )
    
    def benchmark_chunk_builder_fixed(self) -> BenchmarkResult:
        """Benchmark FixedChunkBuilder"""
        from cohere_asr.chunk_builder import FixedChunkBuilder, ChunkConfig, SAMPLING_RATE
        
        config = ChunkConfig(chunk_size=25.0, overlap=1.0)
        builder = FixedChunkBuilder(config)
        
        audio = self.create_test_audio(60.0)
        
        start_mem = self.measure_memory()
        start_time = time.time()
        
        for _ in range(50):
            chunks = builder.build(audio)
        
        elapsed = time.time() - start_time
        memory = self.measure_memory() - start_mem
        
        return BenchmarkResult(
            test_name="fixed_chunk_builder",
            duration_s=elapsed or 0.001,
            memory_mb=abs(memory),
            audio_duration_s=60.0 * 50,
            throughput=(60.0 * 50) / (elapsed or 0.001)
        )
    
    def benchmark_deduplication(self) -> BenchmarkResult:
        """Benchmark DeduplicationEngine"""
        from cohere_asr.deduplication import DeduplicationEngine
        
        @dataclass
        class MockSegment:
            text: str
            start: float
            end: float
        
        engine = DeduplicationEngine(min_ngram=5, max_ngram=15)
        
        # Create test segments with overlap
        segments = [
            MockSegment(f"Hello world this is test message number {i}", i * 5, (i + 1) * 5)
            for i in range(20)
        ]
        
        start_mem = self.measure_memory()
        start_time = time.time()
        
        for _ in range(100):
            deduped, _ = engine.deduplicate_batch(segments)
        
        elapsed = time.time() - start_time
        memory = self.measure_memory() - start_mem
        
        return BenchmarkResult(
            test_name="deduplication_batch",
            duration_s=elapsed,
            memory_mb=abs(memory),
            audio_duration_s=5.0 * 20 * 100,
            throughput=(5.0 * 20 * 100) / elapsed
        )
    
    def benchmark_streaming_deduplicator(self) -> BenchmarkResult:
        """Benchmark StreamingDeduplicator"""
        from cohere_asr.deduplication import StreamingDeduplicator
        
        @dataclass
        class MockSegment:
            text: str
            start: float
            end: float
        
        dedup = StreamingDeduplicator(min_ngram=5, max_ngram=15)
        
        start_mem = self.measure_memory()
        start_time = time.time()
        
        for i in range(1000):
            seg = MockSegment(f"Word phrase test number {i}", i * 0.5, (i + 1) * 0.5)
            dedup.process_segment(seg)
        
        elapsed = time.time() - start_time
        memory = self.measure_memory() - start_mem
        
        return BenchmarkResult(
            test_name="streaming_deduplicator",
            duration_s=elapsed,
            memory_mb=abs(memory),
            audio_duration_s=0.5 * 1000,
            throughput=(0.5 * 1000) / elapsed
        )
    
    def run_all(self) -> list:
        """Run all benchmarks"""
        print("Running benchmarks...")
        
        results = []
        
        # Token estimation
        try:
            result = self.benchmark_transcription_engine()
            results.append(result)
            print(f"  token_estimation: {result.throughput:.0f} audio_s/sec")
        except Exception as e:
            print(f"  token_estimation: SKIP ({e})")
        
        # Fixed chunk builder
        try:
            result = self.benchmark_chunk_builder_fixed()
            results.append(result)
            print(f"  fixed_chunk_builder: {result.throughput:.0f} audio_s/sec")
        except Exception as e:
            print(f"  fixed_chunk_builder: SKIP ({e})")
        
        # Deduplication
        try:
            result = self.benchmark_deduplication()
            results.append(result)
            print(f"  deduplication_batch: {result.throughput:.0f} audio_s/sec")
        except Exception as e:
            print(f"  deduplication_batch: SKIP ({e})")
        
        # Streaming deduplicator
        try:
            result = self.benchmark_streaming_deduplicator()
            results.append(result)
            print(f"  streaming_deduplicator: {result.throughput:.0f} audio_s/sec")
        except Exception as e:
            print(f"  streaming_deduplicator: SKIP ({e})")
        
        self.results = results
        return results
    
    def save_results(self, filepath: str = "benchmark_results.json"):
        """Save results to JSON"""
        data = {
            "timestamp": datetime.now().isoformat(),
            "python_version": sys.version,
            "results": [asdict(r) for r in self.results]
        }
        
        with open(filepath, 'w') as f:
            json.dump(data, f, indent=2)
        
        print(f"\nResults saved to {filepath}")
        return data


def main():
    runner = BenchmarkRunner()
    results = runner.run_all()
    runner.save_results()


if __name__ == "__main__":
    main()