"""
Benchmark Configs - Comprehensive comparison of different transcription settings

Runs evaluation on a subset of the dataset using multiple standard configurations
and generates a comparison report.
"""

import json
import os
import sys
import time
from pathlib import Path
from typing import Dict, List

from test_dataset_runner import DatasetRunner


class ConfigBenchmarker:
    def __init__(self, num_files: int = 5):
        self.runner = DatasetRunner(num_files=num_files)
        self.num_files = num_files
        self.output_dir = Path("benchmark_results")
        self.output_dir.mkdir(exist_ok=True)
        self.standard_configs = [
            {
                "name": "1_Baseline",
                "use_vad": False,
                "use_dedup": False,
                "use_enhancement": False,
                "description": "No processing (Standard model)",
            },
            {
                "name": "2_VAD_Only",
                "use_vad": True,
                "use_dedup": False,
                "use_enhancement": False,
                "chunk_size": 25.0,
                "description": "Speech-aware chunking only",
            },
            {
                "name": "3_VAD_Dedup",
                "use_vad": True,
                "use_dedup": True,
                "use_enhancement": False,
                "chunk_size": 25.0,
                "description": "VAD with overlap removal",
            },
            {
                "name": "4_Full_Features",
                "use_vad": True,
                "use_dedup": True,
                "use_enhancement": True,
                "chunk_size": 25.0,
                "description": "VAD + Dedup + Spectral Gating",
            },
            {
                "name": "5_Diarization",
                "use_vad": True,
                "use_dedup": True,
                "use_enhancement": True,
                "use_diarization": True,
                "chunk_size": 25.0,
                "description": "VAD + Dedup + Enhancement + Diarization",
            },
            {
                "name": "6_TEN_VAD",
                "use_vad": True,
                "vad_type": "ten",  # 'silero' or 'ten'
                "use_dedup": True,
                "use_enhancement": True,
                "chunk_size": 25.0,
                "description": "TEN VAD + Dedup + Spectral Gating",
            },
        ]

    def run_benchmark(self):
        print(f"\n{'=' * 80}")
        print(f"🚀 CONFIGURATION BENCHMARK - Testing {self.num_files} files")
        print(f"{'=' * 80}")

        all_summary_data = []

        for cfg in self.standard_configs:
            print(f"\n▶️ Running Config: {cfg['name']}")
            print(f"   Description: {cfg['description']}")

            results = self.runner.run_all_tests(cfg)

            if results:
                # Calculate aggregate metrics
                avg_wer = sum(r["wer"] for r in results) / len(results)
                avg_acc = sum(r["accuracy"] for r in results) / len(results)
                avg_rtf = sum(r["rtf"] for r in results) / len(results)

                summary = {
                    "Config Name": cfg["name"],
                    "Avg WER (%)": round(avg_wer, 2),
                    "Avg Accuracy (%)": round(avg_acc, 2),
                    "Avg RTF": round(avg_rtf, 3),
                    "VAD": cfg["use_vad"],
                    "VAD_Type": cfg.get("vad_type", "silero"),
                    "Dedup": cfg["use_dedup"],
                    "Enhance": cfg["use_enhancement"],
                    "Diar": cfg.get("use_diarization", False),
                }
                all_summary_data.append(summary)

                # Save individual config results
                save_path = (
                    self.output_dir / f"benchmark_results_{cfg['name'].lower()}.json"
                )
                self.runner.save_results(results, str(save_path))

                # Save transcripts for manual verification
                self.save_transcripts(cfg["name"], results)

            print(f"\n⏸️ Cooling down for 3 seconds...")
            time.sleep(3)

        self.generate_report(all_summary_data)

    def save_transcripts(self, config_name: str, results: List[Dict]):
        """Save transcripts to text files for manual review"""
        output_subdir = self.output_dir / f"transcripts_{config_name.lower()}"
        output_subdir.mkdir(exist_ok=True)

        for result in results:
            file_name = result["file"].replace(".wav", ".txt")
            transcript_path = output_subdir / file_name

            # Save in readable format
            with open(transcript_path, "w", encoding="utf-8") as f:
                f.write(f"File: {result['file']}\n")
                f.write(f"Config: {config_name}\n")
                f.write(f"WER: {result['wer']}%\n")
                f.write(f"Accuracy: {result['accuracy']}%\n")
                f.write(f"RTF: {result['rtf']}\n")
                f.write(f"\n{'=' * 60}\n")
                f.write(f"GROUND TRUTH:\n")
                f.write(f"{'=' * 60}\n")
                f.write(result["ground_truth"])
                f.write(f"\n\n{'=' * 60}\n")
                f.write(f"HYPOTHESIS (Model Output):\n")
                f.write(f"{'=' * 60}\n")
                f.write(result["hypothesis"])
                f.write(f"\n\n{'=' * 60}\n")
                f.write(f"ERRORS:\n")
                f.write(f"{'=' * 60}\n")
                f.write(f"Substitutions: {result['substitutions']}\n")
                f.write(f"Deletions: {result['deletions']}\n")
                f.write(f"Insertions: {result['insertions']}\n")
                f.write(f"Total words: {result['total_words']}\n")

        print(f"   💾 Transcripts saved to {output_subdir}/")

    def generate_report(self, data: List[Dict]):
        if not data:
            print("❌ No data to report")
            return

        # Manual markdown table generation (no pandas dependency)
        headers = [
            "Config Name",
            "Avg WER (%)",
            "Avg Accuracy (%)",
            "Avg RTF",
            "VAD",
            "Dedup",
            "Enhance",
            "Diar",
        ]

        # Calculate column widths
        widths = [len(h) for h in headers]
        for row in data:
            widths[0] = max(widths[0], len(row["Config Name"]))
            widths[1] = max(widths[1], len(str(row["Avg WER (%)"])))
            widths[2] = max(widths[2], len(str(row["Avg Accuracy (%)"])))
            widths[3] = max(widths[3], len(str(row["Avg RTF"])))
            widths[4] = max(widths[4], len(str(row["VAD"])))
            widths[5] = max(widths[5], len(str(row["Dedup"])))
            widths[6] = max(widths[6], len(str(row["Enhance"])))
            widths[7] = max(widths[7], len(str(row["Diar"])))

        # Generate table
        report_lines = [
            "# 📊 Transcription Configuration Benchmark Report",
            f"**Date**: {time.strftime('%Y-%m-%d %H:%M:%S')}",
            f"**Files tested**: {self.num_files} files from my_dataset",
            "",
            "## 📈 Comparison Summary",
            "",
        ]

        # Header row
        header_row = " | ".join(h.ljust(widths[i]) for i, h in enumerate(headers))
        separator = " | ".join("-" * widths[i] for i in range(len(headers)))

        report_lines.append(header_row)
        report_lines.append(separator)

        # Data rows
        for row in data:
            row_str = " | ".join(
                str(row[headers[i]]).ljust(widths[i]) for i in range(len(headers))
            )
            report_lines.append(row_str)

        report_lines.extend(
            [
                "",
                "## 💡 Observations",
                "- **WER**: Lower is better. VAD usually improves this for long files.",
                "- **RTF**: Real-time Factor. < 1.0 is real-time. Lower is faster.",
                "- **Accuracy**: 100 - WER. Higher is better.",
            ]
        )

        report_content = "\n".join(report_lines)

        # Print to console
        print("\n" + "=" * 80)
        print("🏁 BENCHMARK COMPLETE")
        print("=" * 80)
        print("\n" + report_content)

        # Save to file
        report_path = self.output_dir / "BENCHMARK_REPORT.md"
        with open(report_path, "w", encoding="utf-8") as f:
            f.write(report_content)

        print(f"\n💾 Report saved to {report_path}")


if __name__ == "__main__":
    import argparse

    parser = argparse.ArgumentParser()
    parser.add_argument("--files", type=int, default=5, help="Number of files to test")
    parser.add_argument("--config", type=int, default=None, help="Run specific config (1-5)")
    parser.add_argument("--list", action="store_true", help="List available configs")
    args = parser.parse_args()

    benchmarker = ConfigBenchmarker(num_files=args.files)
    
    # List configs
    if args.list:
        print("\n📋 Available configs:")
        for i, cfg in enumerate(benchmarker.standard_configs, 1):
            print(f"  {i}. {cfg['name']}: {cfg['description']}")
        sys.exit(0)
    
    # Run specific config
    if args.config:
        if args.config < 1 or args.config > len(benchmarker.standard_configs):
            print(f"⚠️  Config must be 1-{len(benchmarker.standard_configs)}")
            sys.exit(1)
        
        cfg = benchmarker.standard_configs[args.config - 1]
        print(f"\n▶️ Running Config: {cfg['name']}")
        print(f"   Description: {cfg['description']}")
        
        results = benchmarker.runner.run_all_tests(cfg)
        
        if results:
            benchmarker.save_transcripts(cfg["name"], results)
            benchmarker.runner.print_summary(results)
        sys.exit(0)
    
    # Run all configs
    benchmarker.run_benchmark()
