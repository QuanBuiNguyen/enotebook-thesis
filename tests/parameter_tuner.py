"""
Parameter Tuner - Automated configuration optimization

Tests different parameter combinations to find optimal settings for:
- Lowest WER (Word Error Rate)
- Best RTF (Real-time Factor)
- Acceptable latency

Uses grid search to explore parameter space efficiently.
"""

import itertools
import json
import time
from pathlib import Path
from typing import Dict, List, Optional, Tuple

import numpy as np
from test_dataset_runner import DatasetRunner, calculate_rtf, calculate_wer


class ParameterTuner:
    """
    Automated parameter tuning for transcription configuration.
    """

    def __init__(
        self,
        dataset_path: str = "my_dataset",
        server_url: str = "http://localhost:2001",
        num_files: int = 5,  # Test on subset for speed
        max_tests: int = 20,  # Limit total tests
    ):
        self.dataset_path = Path(dataset_path)
        self.server_url = server_url
        self.num_files = num_files
        self.max_tests = max_tests
        self.runner = DatasetRunner(dataset_path, server_url, num_files)

        # Parameter space to explore
        self.parameter_grid = {
            "use_vad": [True, False],  # VAD chunking
            "use_dedup": [True, False],  # Deduplication
            "use_diarization": [False],  # Diarization (keep False for speed)
            "use_enhancement": [True, False],  # Audio enhancement
            "chunk_size": [15.0, 25.0, 30.0],  # Chunk size
            "chunk_overlap": [0.5, 1.0, 2.0],  # Chunk overlap
            "silence_threshold": [0.3, 0.5, 0.8],  # Silence threshold
        }

        # Priority combinations - ALL USE VAD (no baseline)
        self.priority_combinations = [
            # VAD only
            {"use_vad": True, "use_dedup": False, "use_enhancement": False},
            # VAD + Dedup
            {"use_vad": True, "use_dedup": True, "use_enhancement": False},
            # VAD + Enhancement
            {"use_vad": True, "use_dedup": False, "use_enhancement": True},
            # All features (VAD + Dedup + Enhancement)
            {"use_vad": True, "use_dedup": True, "use_enhancement": True},
        ]

        self.results = []
        self.best_config = None

    def generate_test_configs(self) -> List[Dict]:
        """Generate test configurations efficiently"""
        configs = []

        # 1. Priority combinations (most important)
        for base_config in self.priority_combinations:
            # Add chunk size variations
            for chunk_size in self.parameter_grid["chunk_size"]:
                config = base_config.copy()
                config.update(
                    {
                        "chunk_size": chunk_size,
                        "chunk_overlap": 1.0,
                        "silence_threshold": 0.5,
                        "language": "vi",
                        "use_diarization": False,
                    }
                )
                configs.append(config)

                if len(configs) >= self.max_tests // 2:
                    return configs

        # 2. Add parameter variations for best performing configs
        if len(configs) < self.max_tests:
            # Test chunk overlap variations
            for chunk_overlap in self.parameter_grid["chunk_overlap"]:
                config = {
                    "use_vad": True,
                    "use_dedup": True,
                    "use_enhancement": False,
                    "chunk_size": 25.0,
                    "chunk_overlap": chunk_overlap,
                    "silence_threshold": 0.5,
                    "language": "vi",
                    "use_diarization": False,
                }
                configs.append(config)

                if len(configs) >= self.max_tests:
                    return configs

        # 3. Test silence threshold variations
        if len(configs) < self.max_tests:
            for silence_threshold in self.parameter_grid["silence_threshold"]:
                config = {
                    "use_vad": True,
                    "use_dedup": True,
                    "use_enhancement": False,
                    "chunk_size": 25.0,
                    "chunk_overlap": 1.0,
                    "silence_threshold": silence_threshold,
                    "language": "vi",
                    "use_diarization": False,
                }
                configs.append(config)

                if len(configs) >= self.max_tests:
                    return configs

        return configs[: self.max_tests]

    def config_to_name(self, config: Dict) -> str:
        """Convert config dict to readable name"""
        parts = []

        if config.get("use_vad"):
            parts.append("vad")
            parts.append(f"cs{config.get('chunk_size', 25)}")
            parts.append(f"co{config.get('chunk_overlap', 1)}")
            parts.append(f"st{config.get('silence_threshold', 0.5)}")

        if config.get("use_dedup"):
            parts.append("dedup")

        if config.get("use_enhancement"):
            parts.append("enh")

        if config.get("use_diarization"):
            parts.append("diar")

        return "_".join(parts) if parts else "baseline"

    def run_tuning(self) -> Dict:
        """Run parameter tuning and return best configuration"""
        print(f"\n{'=' * 80}")
        print(f"🔧 PARAMETER TUNING - Testing {self.num_files} files")
        print(f"{'=' * 80}")

        test_configs = self.generate_test_configs()
        print(f"Generated {len(test_configs)} test configurations")

        for i, config in enumerate(test_configs):
            config_name = self.config_to_name(config)
            print(f"\n{'=' * 60}")
            print(f"Test {i + 1}/{len(test_configs)}: {config_name}")
            print(f"Config: {config}")
            print(f"{'=' * 60}")

            try:
                # Run test
                results = self.runner.run_all_tests(config)

                if not results:
                    print(f"⚠️  No results for {config_name}")
                    continue

                # Calculate metrics
                avg_wer = np.mean([r["wer"] for r in results])
                avg_accuracy = np.mean([r["accuracy"] for r in results])
                avg_rtf = np.mean([r["rtf"] for r in results])
                avg_processing_time = np.mean([r["processing_time"] for r in results])

                # Store result
                result = {
                    "config_name": config_name,
                    "config": config,
                    "avg_wer": round(avg_wer, 2),
                    "avg_accuracy": round(avg_accuracy, 2),
                    "avg_rtf": round(avg_rtf, 3),
                    "avg_processing_time": round(avg_processing_time, 2),
                    "num_files": len(results),
                    "timestamp": time.strftime("%Y-%m-%d %H:%M:%S"),
                    "detailed_results": results,
                }

                self.results.append(result)

                print(f"📊 Results:")
                print(f"  WER: {result['avg_wer']}%")
                print(f"  Accuracy: {result['avg_accuracy']}%")
                print(f"  RTF: {result['avg_rtf']}")
                print(f"  Time/file: {result['avg_processing_time']:.1f}s")

                # Wait between tests
                if i < len(test_configs) - 1:
                    print(f"\n⏸️  Waiting 3 seconds before next test...")
                    time.sleep(3)

            except Exception as e:
                print(f"❌ Error testing {config_name}: {e}")
                continue

        # Find best configuration
        if self.results:
            self.find_best_config()
            self.save_results()

        return self.best_config

    def find_best_config(self):
        """Find best configuration based on weighted score"""
        if not self.results:
            return

        print(f"\n{'=' * 80}")
        print(f"🏆 FINDING BEST CONFIGURATION")
        print(f"{'=' * 80}")

        # Calculate weighted score for each config
        for result in self.results:
            # Weighted score: 70% WER, 20% RTF, 10% processing time
            # Lower is better for all metrics
            wer_score = result["avg_wer"] / 100  # Normalize to 0-1
            rtf_score = result["avg_rtf"]
            time_score = result["avg_processing_time"] / 100  # Normalize

            weighted_score = (
                0.7 * wer_score  # WER is most important
                + 0.2 * rtf_score  # RTF is important for real-time
                + 0.1 * time_score  # Processing time is less important
            )

            result["weighted_score"] = round(weighted_score, 4)

        # Sort by weighted score (lower is better)
        self.results.sort(key=lambda x: x["weighted_score"])
        self.best_config = self.results[0]

        print(f"\n🎯 BEST CONFIGURATION:")
        print(f"  Name: {self.best_config['config_name']}")
        print(f"  WER: {self.best_config['avg_wer']}%")
        print(f"  Accuracy: {self.best_config['avg_accuracy']}%")
        print(f"  RTF: {self.best_config['avg_rtf']}")
        print(f"  Time/file: {self.best_config['avg_processing_time']:.1f}s")
        print(f"  Config: {self.best_config['config']}")

        # Show top 3 configurations
        print(f"\n🏅 TOP 3 CONFIGURATIONS:")
        for i, result in enumerate(self.results[:3]):
            print(
                f"  {i + 1}. {result['config_name']}: "
                f"WER={result['avg_wer']}%, "
                f"Acc={result['avg_accuracy']}%, "
                f"RTF={result['avg_rtf']}, "
                f"Score={result['weighted_score']}"
            )

    def save_results(self):
        """Save tuning results to JSON file"""
        if not self.results:
            return

        output = {
            "tuning_date": time.strftime("%Y-%m-%d %H:%M:%S"),
            "num_files_tested": self.num_files,
            "num_configs_tested": len(self.results),
            "best_config": self.best_config,
            "all_results": self.results,
            "summary": {
                "best_wer": min(r["avg_wer"] for r in self.results),
                "best_accuracy": max(r["avg_accuracy"] for r in self.results),
                "best_rtf": min(r["avg_rtf"] for r in self.results),
                "configs_tested": [r["config_name"] for r in self.results],
            },
        }

        filename = f"tuning_results_{time.strftime('%Y%m%d_%H%M%S')}.json"
        with open(filename, "w", encoding="utf-8") as f:
            json.dump(output, f, ensure_ascii=False, indent=2)

        print(f"\n💾 Results saved to {filename}")

        # Also save as CSV for easy analysis
        self.save_csv_results()

    def save_csv_results(self):
        """Save results as CSV for spreadsheet analysis"""
        import csv

        filename = f"tuning_results_{time.strftime('%Y%m%d_%H%M%S')}.csv"

        fieldnames = [
            "config_name",
            "avg_wer",
            "avg_accuracy",
            "avg_rtf",
            "avg_processing_time",
            "weighted_score",
            "use_vad",
            "use_dedup",
            "use_enhancement",
            "use_diarization",
            "chunk_size",
            "chunk_overlap",
            "silence_threshold",
        ]

        with open(filename, "w", newline="", encoding="utf-8") as f:
            writer = csv.DictWriter(f, fieldnames=fieldnames)
            writer.writeheader()

            for result in self.results:
                row = {
                    "config_name": result["config_name"],
                    "avg_wer": result["avg_wer"],
                    "avg_accuracy": result["avg_accuracy"],
                    "avg_rtf": result["avg_rtf"],
                    "avg_processing_time": result["avg_processing_time"],
                    "weighted_score": result.get("weighted_score", 0),
                    "use_vad": result["config"].get("use_vad", False),
                    "use_dedup": result["config"].get("use_dedup", False),
                    "use_enhancement": result["config"].get("use_enhancement", False),
                    "use_diarization": result["config"].get("use_diarization", False),
                    "chunk_size": result["config"].get("chunk_size", 25.0),
                    "chunk_overlap": result["config"].get("chunk_overlap", 1.0),
                    "silence_threshold": result["config"].get("silence_threshold", 0.5),
                }
                writer.writerow(row)

        print(f"📊 CSV results saved to {filename}")

    def print_recommendations(self):
        """Print tuning recommendations"""
        if not self.best_config:
            return

        print(f"\n{'=' * 80}")
        print(f"💡 RECOMMENDATIONS")
        print(f"{'=' * 80}")

        best = self.best_config["config"]

        print(f"\n1. 🏆 USE THIS CONFIGURATION:")
        print(f"   use_vad_chunking: {best.get('use_vad', False)}")
        print(f"   use_dedup: {best.get('use_dedup', False)}")
        print(f"   use_enhancement: {best.get('use_enhancement', False)}")
        print(f"   chunk_size: {best.get('chunk_size', 25.0)}")
        print(f"   chunk_overlap: {best.get('chunk_overlap', 1.0)}")
        print(f"   silence_threshold: {best.get('silence_threshold', 0.5)}")

        print(f"\n2. 📈 PERFORMANCE IMPROVEMENTS:")

        # Compare with baseline
        baseline = next(
            (r for r in self.results if r["config_name"] == "baseline"), None
        )
        if baseline:
            wer_improvement = baseline["avg_wer"] - self.best_config["avg_wer"]
            acc_improvement = (
                self.best_config["avg_accuracy"] - baseline["avg_accuracy"]
            )

            print(f"   WER improvement: {wer_improvement:.1f}% better")
            print(f"   Accuracy improvement: {acc_improvement:.1f}% better")

        print(f"\n3. ⚡ EXPECTED PERFORMANCE:")
        print(f"   WER: {self.best_config['avg_wer']:.1f}%")
        print(f"   Accuracy: {self.best_config['avg_accuracy']:.1f}%")
        print(f"   Real-time Factor: {self.best_config['avg_rtf']:.3f}")
        print(
            f"   Processing time/file: {self.best_config['avg_processing_time']:.1f}s"
        )

        print(f"\n4. 🔧 TRADE-OFFS:")

        # Check if VAD improves WER but increases time
        vad_configs = [r for r in self.results if r["config"].get("use_vad")]
        non_vad_configs = [r for r in self.results if not r["config"].get("use_vad")]

        if vad_configs and non_vad_configs:
            avg_vad_wer = np.mean([r["avg_wer"] for r in vad_configs])
            avg_non_vad_wer = np.mean([r["avg_wer"] for r in non_vad_configs])
            avg_vad_time = np.mean([r["avg_processing_time"] for r in vad_configs])
            avg_non_vad_time = np.mean(
                [r["avg_processing_time"] for r in non_vad_configs]
            )

            print(f"   VAD chunking: {avg_vad_wer - avg_non_vad_wer:.1f}% better WER")
            print(f"   VAD time cost: {avg_vad_time - avg_non_vad_time:.1f}s per file")

        print(f"\n5. 📊 NEXT STEPS:")
        print(f"   - Test on full dataset (30 files)")
        print(f"   - Run A/B testing in production")
        print(f"   - Monitor real-world performance")
        print(f"   - Fine-tune based on specific use cases")


def main():
    """Main tuning entry point"""
    import argparse

    parser = argparse.ArgumentParser(description="Parameter tuning for transcription")
    parser.add_argument(
        "--num-files", type=int, default=5, help="Number of files to test (default: 5)"
    )
    parser.add_argument(
        "--max-tests",
        type=int,
        default=15,
        help="Maximum number of configurations to test (default: 15)",
    )
    parser.add_argument(
        "--server-url",
        default="http://localhost:2001",
        help="Server URL (default: http://localhost:2001)",
    )

    args = parser.parse_args()

    print(f"\n🚀 Starting Parameter Tuning")
    print(f"   Files: {args.num_files}")
    print(f"   Max tests: {args.max_tests}")
    print(f"   Server: {args.server_url}")

    tuner = ParameterTuner(
        server_url=args.server_url, num_files=args.num_files, max_tests=args.max_tests
    )

    best_config = tuner.run_tuning()
    tuner.print_recommendations()

    if best_config:
        print(f"\n✅ Tuning complete!")
        print(f"   Best config: {best_config['config_name']}")
        print(f"   Best WER: {best_config['avg_wer']}%")
    else:
        print(f"\n❌ Tuning failed - no valid results")


if __name__ == "__main__":
    main()
