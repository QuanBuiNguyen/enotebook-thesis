"""
Benchmark History Tracker
Track and compare benchmark results over time.

Usage:
    python tests/benchmark_history.py              # Show all historical runs
    python tests/benchmark_history.py --config 4  # Show config 4 history
    python tests/benchmark_history.py --compare  # Compare all configs
"""

import json
import os
from pathlib import Path
from datetime import datetime
from typing import Dict, List, Optional
import argparse

HISTORY_DIR = Path("benchmark_results")
ARCHIVE_DIR = HISTORY_DIR / "history"


def get_history_files(config: Optional[int] = None) -> List[Path]:
    """Get all history files"""
    ARCHIVE_DIR.mkdir(exist_ok=True)
    
    all_files = []
    
    # Get archive files
    if ARCHIVE_DIR.exists():
        all_files.extend(sorted(ARCHIVE_DIR.glob("*.json")))
    
    return all_files


def load_result(path: Path) -> Dict:
    """Load a benchmark result file"""
    with open(path, "r", encoding="utf-8") as f:
        return json.load(f)


def save_snapshot(config_name: str) -> str:
    """Save current benchmark result to history
    
    Returns the saved file path
    """
    ARCHIVE_DIR.mkdir(exist_ok=True)
    
    # Find result file
    result_file = HISTORY_DIR / f"benchmark_results_{config_name.lower()}.json"
    
    if not result_file.exists():
        print(f"No result file found: {result_file}")
        return ""
    
    # Load and add timestamp
    data = load_result(result_file)
    timestamp = datetime.now().strftime("%Y%m%d_%H%M%S")
    
    # Create archive filename
    archive_name = f"{config_name.lower()}_{timestamp}.json"
    archive_path = ARCHIVE_DIR / archive_name
    
    # Add metadata
    data["saved_at"] = datetime.now().isoformat()
    data["original_file"] = str(result_file)
    
    with open(archive_path, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=2)
    
    print(f"✅ Saved to: {archive_path}")
    return str(archive_path)


def list_history(config: Optional[str] = None) -> List[Dict]:
    """List all benchmark history"""
    files = get_history_files(config)
    
    results = []
    for f in files:
        data = load_result(f)
        results.append({
            "file": f.name,
            "config": data.get("config", "unknown"),
            "timestamp": data.get("saved_at", ""),
            "avg_wer": data.get("summary", {}).get("avg_wer", 0),
            "avg_rtf": data.get("summary", {}).get("avg_rtf", 0),
            "files": data.get("total_files", 0),
        })
    
    return sorted(results, key=lambda x: x["timestamp"], reverse=True)


def compare_configs() -> None:
    """Compare all config results"""
    # Check all possible config files
    configs = [
        ("1_baseline", "1_Baseline"),
        ("2_vad_only", "2_VAD_Only"),
        ("3_vad_dedup", "3_VAD_Dedup"),
        ("4_full_features", "4_Full_Features"),
        ("5_diarization", "5_Diarization"),
        ("6_ten_vad", "6_TEN_VAD"),
    ]
    
    results = {}
    for filename, display_name in configs:
        result_file = HISTORY_DIR / f"benchmark_results_{filename}.json"
        if result_file.exists():
            data = load_result(result_file)
            results[display_name] = data.get("summary", {})
    
    # Print comparison table
    print("\n" + "=" * 70)
    print("📊 BENCHMARK COMPARISON")
    print("=" * 70)
    
    print(f"\n{'Config':<25} {'WER %':>10} {'RTF':>10} {'Files':>10}")
    print("-" * 70)
    
    for cfg, data in results.items():
        wer = data.get("avg_wer", 0)
        rtf = data.get("avg_rtf", 0)
        files = data.get("total_files", 0)
        print(f"{cfg:<25} {wer:>10.2f} {rtf:>10.3f} {files:>10}")
    
    print("-" * 70)
    print(f"{'Improvement from baseline:':<25}")
    baseline_wer = results.get("1_baseline", {}).get("avg_wer", 0)
    if baseline_wer > 0 and "4_full_features" in results:
        new_wer = results["4_full_features"].get("avg_wer", 0)
        improvement = ((baseline_wer - new_wer) / baseline_wer) * 100
        print(f"{'WER improvement:':<25} {improvement:>10.1f}%")


def main():
    parser = argparse.ArgumentParser(description="Benchmark History Tracker")
    parser.add_argument("--save", help="Save current config to history (e.g., 4_full_features)")
    parser.add_argument("--config", help="Filter by config name")
    parser.add_argument("--compare", action="store_true", help="Compare all configs")
    parser.add_argument("--list", action="store_true", help="List all history")
    args = parser.parse_args()
    
    if args.save:
        save_snapshot(args.save)
    
    elif args.compare:
        compare_configs()
    
    elif args.list:
        history = list_history(args.config)
        print("\n📋 Benchmark History:")
        print(f"{'File':<40} {'WER':>8} {'RTF':>8}")
        print("-" * 60)
        for h in history:
            print(f"{h['file']:<40} {h['avg_wer']:>8.2f} {h['avg_rtf']:>8.3f}")
    
    else:
        # Default: show latest comparison
        compare_configs()


if __name__ == "__main__":
    main()