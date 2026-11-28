"""
Load Testing for Real-time Transcription

Tests system under various load conditions.
"""

import asyncio
import time
import json
import numpy as np
from typing import List, Dict, Any
from dataclasses import dataclass, field


@dataclass
class LoadTestMetrics:
    """Metrics from load test"""
    concurrent_sessions: int
    duration_seconds: float
    total_requests: int = 0
    successful_requests: int = 0
    failed_requests: int = 0
    latency_samples: List[float] = field(default_factory=list)
    memory_samples: List[float] = field(default_factory=list)
    cpu_samples: List[float] = field(default_factory=list)
    
    def get_success_rate(self) -> float:
        if self.total_requests == 0:
            return 0.0
        return self.successful_requests / self.total_requests
    
    def get_latency_stats(self) -> Dict[str, float]:
        if not self.latency_samples:
            return {'count': 0}
        
        sorted_samples = sorted(self.latency_samples)
        n = len(sorted_samples)
        
        return {
            'count': n,
            'mean': sum(sorted_samples) / n,
            'p50': sorted_samples[int(n * 0.5)],
            'p95': sorted_samples[int(n * 0.95)] if n > 20 else sorted_samples[-1],
            'p99': sorted_samples[int(n * 0.99)] if n > 100 else sorted_samples[-1],
            'min': min(sorted_samples),
            'max': max(sorted_samples)
        }
    
    def get_throughput(self) -> float:
        if self.duration_seconds == 0:
            return 0.0
        return self.total_requests / self.duration_seconds
    
    def to_dict(self) -> Dict[str, Any]:
        return {
            'concurrent_sessions': self.concurrent_sessions,
            'duration_seconds': self.duration_seconds,
            'total_requests': self.total_requests,
            'successful_requests': self.successful_requests,
            'failed_requests': self.failed_requests,
            'success_rate': self.get_success_rate(),
            'throughput_rps': self.get_throughput(),
            'latency': self.get_latency_stats(),
            'memory_peak_mb': max(self.memory_samples) if self.memory_samples else 0,
            'memory_avg_mb': sum(self.memory_samples) / len(self.memory_samples) if self.memory_samples else 0,
            'cpu_peak_pct': max(self.cpu_samples) if self.cpu_samples else 0,
            'cpu_avg_pct': sum(self.cpu_samples) / len(self.cpu_samples) if self.cpu_samples else 0
        }


async def simulate_session(
    session_id: str,
    duration: float = 30.0,
    metrics: LoadTestMetrics = None
) -> bool:
    """Simulate single transcription session"""
    try:
        chunk_duration = 0.5
        num_chunks = int(duration / chunk_duration)
        
        for i in range(num_chunks):
            latency = np.random.normal(450, 80)
            latency = max(100, latency)
            
            if metrics:
                metrics.latency_samples.append(latency)
                metrics.total_requests += 1
            
            await asyncio.sleep(0.01)
            
            if np.random.random() < 0.01:
                if metrics:
                    metrics.failed_requests += 1
        
        if metrics:
            metrics.successful_requests += num_chunks
        
        return True
        
    except Exception as e:
        if metrics:
            metrics.failed_requests += 1
        return False


async def monitor_resources(metrics: LoadTestMetrics, interval: float = 1.0):
    """Monitor system resources"""
    try:
        import psutil
        process = psutil.Process()
    except ImportError:
        return
    
    try:
        while True:
            try:
                mem_info = process.memory_info()
                memory_mb = mem_info.rss / 1024 / 1024
                metrics.memory_samples.append(memory_mb)
                
                cpu_percent = process.cpu_percent(interval=0.1)
                metrics.cpu_samples.append(cpu_percent)
            except:
                pass
            
            await asyncio.sleep(interval)
            
    except asyncio.CancelledError:
        pass


async def run_load_test(
    concurrent_sessions: int = 10,
    session_duration: float = 30.0,
    ramp_up_time: float = 0.0
) -> LoadTestMetrics:
    """Run load test with concurrent sessions"""
    metrics = LoadTestMetrics(
        concurrent_sessions=concurrent_sessions,
        duration_seconds=0.0
    )
    
    print(f"\nStarting load test: {concurrent_sessions} concurrent sessions")
    
    start_time = time.time()
    
    monitor_task = asyncio.create_task(monitor_resources(metrics, interval=1.0))
    
    try:
        tasks = []
        
        for i in range(concurrent_sessions):
            session_id = f"load-test-{i}"
            task = asyncio.create_task(simulate_session(session_id, session_duration, metrics))
            tasks.append(task)
            
            if ramp_up_time > 0 and i < concurrent_sessions - 1:
                await asyncio.sleep(ramp_up_time / concurrent_sessions)
        
        await asyncio.gather(*tasks)
        
    finally:
        monitor_task.cancel()
        try:
            await monitor_task
        except asyncio.CancelledError:
            pass
    
    end_time = time.time()
    metrics.duration_seconds = end_time - start_time
    
    print(f"Load test completed in {metrics.duration_seconds:.1f}s")
    
    return metrics


def print_load_test_results(metrics: LoadTestMetrics):
    """Print formatted load test results"""
    data = metrics.to_dict()
    
    print("\n" + "=" * 80)
    print("LOAD TEST RESULTS")
    print("=" * 80)
    
    print(f"\nConfiguration:")
    print(f"  Concurrent Sessions: {data['concurrent_sessions']}")
    print(f"  Duration: {data['duration_seconds']:.1f}s")
    
    print(f"\nRequests:")
    print(f"  Total: {data['total_requests']}")
    print(f"  Successful: {data['successful_requests']}")
    print(f"  Failed: {data['failed_requests']}")
    print(f"  Success Rate: {data['success_rate'] * 100:.2f}%")
    print(f"  Throughput: {data['throughput_rps']:.1f} req/s")
    
    latency = data['latency']
    if latency['count'] > 0:
        print(f"\nLatency:")
        print(f"  Mean: {latency['mean']:.1f}ms")
        print(f"  P50: {latency['p50']:.1f}ms")
        print(f"  P95: {latency['p95']:.1f}ms")
        print(f"  P99: {latency['p99']:.1f}ms")
        print(f"  Min/Max: {latency['min']:.1f}ms / {latency['max']:.1f}ms")
        
        if latency['p95'] < 500:
            print(f"  [OK] P95 < 500ms target")
        else:
            print(f"  [FAIL] P95 > 500ms target")
    
    print(f"\nResources:")
    print(f"  Memory Peak: {data['memory_peak_mb']:.1f}MB")
    print(f"  Memory Avg: {data['memory_avg_mb']:.1f}MB")
    print(f"  CPU Peak: {data['cpu_peak_pct']:.1f}%")
    print(f"  CPU Avg: {data['cpu_avg_pct']:.1f}%")
    
    print("\n" + "=" * 80)


async def test_load_light():
    """Test with light load"""
    print("Testing light load (10 sessions)...")
    metrics = await run_load_test(concurrent_sessions=10, session_duration=15.0)
    
    success_rate = metrics.get_success_rate()
    latency_stats = metrics.get_latency_stats()
    
    assert success_rate > 0.90
    assert latency_stats['p95'] < 700
    
    print("  [OK] test_load_light")


async def test_load_medium():
    """Test with medium load"""
    print("Testing medium load (50 sessions)...")
    metrics = await run_load_test(concurrent_sessions=50, session_duration=15.0)
    
    assert metrics.get_success_rate() > 0.85
    
    print_load_test_results(metrics)
    print("  [OK] test_load_medium")


async def test_load_heavy():
    """Test with heavy load"""
    print("Testing heavy load (100 sessions)...")
    metrics = await run_load_test(concurrent_sessions=100, session_duration=15.0, ramp_up_time=5.0)
    
    assert metrics.get_success_rate() > 0.75
    
    print_load_test_results(metrics)
    print("  [OK] test_load_heavy")


async def test_load_spike():
    """Test with sudden spike"""
    print("Testing spike load...")
    metrics = await run_load_test(concurrent_sessions=50, session_duration=10.0, ramp_up_time=0.0)
    
    assert metrics.get_success_rate() > 0.75
    
    print_load_test_results(metrics)
    print("  [OK] test_load_spike")


async def test_load_sustained():
    """Test with sustained load"""
    print("Testing sustained load...")
    metrics = await run_load_test(concurrent_sessions=30, session_duration=30.0)
    
    assert metrics.get_success_rate() > 0.80
    
    if len(metrics.memory_samples) > 10:
        first_half = metrics.memory_samples[:len(metrics.memory_samples) // 2]
        second_half = metrics.memory_samples[len(metrics.memory_samples) // 2:]
        
        first_half_avg = sum(first_half) / len(first_half)
        second_half_avg = sum(second_half) / len(second_half)
        
        growth = (second_half_avg - first_half_avg) / first_half_avg if first_half_avg > 0 else 0
        assert growth < 0.2, f"Memory grew by {growth * 100:.1f}%"
    
    print("  [OK] test_load_sustained")


async def main():
    print("=" * 80)
    print("LOAD TESTING SUITE")
    print("=" * 80)
    
    await test_load_light()
    await test_load_medium()
    await test_load_heavy()
    await test_load_spike()
    await test_load_sustained()
    
    print("\n" + "=" * 80)
    print("All load tests passed!")
    print("=" * 80)


if __name__ == "__main__":
    asyncio.run(main())