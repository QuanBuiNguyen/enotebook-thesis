"""
compare_to_ground_truth.py
Compare hypothesis transcription against ground truth and report detailed errors.

Usage:
    python -m tests.compare_to_ground_truth --hypothesis transcripts/1.txt --groundtruth my_dataset/1/transcript.txt

    python -m tests.compare_to_ground_truth -h hypothesis.txt -g ground_truth.txt --verbose

    # Batch mode - compare all files in a config folder
    python -m tests.compare_to_ground_truth --config transcripts_4_full_features --groundtruth my_dataset
"""

import argparse
import json
import sys
from pathlib import Path
from typing import Dict, List, Tuple, Optional

sys.path.insert(0, str(Path(__file__).parent))
from test_metrics import calculate_wer


def extract_text_from_file(file_path: str) -> str:
    """Extract clean text from file - handles various formats"""
    with open(file_path, "r", encoding="utf-8") as f:
        content = f.read()
    
    lines = content.split("\n")
    
    # Format: File has metadata with HYPOTHESIS section
    in_hypothesis = False
    text_lines = []
    for i, line in enumerate(lines):
        line_stripped = line.strip()
        # Skip separator lines
        if line_stripped.startswith("="):
            continue
        # Check for section header
        if "HYPOTHESIS" in line.upper():
            in_hypothesis = True
            continue
        # Stop at ERROR section
        if in_hypothesis and "ERRORS" in line.upper():
            break
        # Collect text after hypothesis header
        if in_hypothesis:
            text_lines.append(line)
    
    if text_lines:
        # Remove empty lines at end
        while text_lines and not text_lines[-1].strip():
            text_lines.pop()
        return "\n".join(text_lines).strip()
    
    # Fallback: return content stripped
    return content.strip()


def compare_files(hypothesis_path: str, groundtruth_path: str, verbose: bool = False) -> Dict:
    """Compare two files and return detailed error analysis"""
    
    # Read files using extraction
    ground_truth = extract_text_from_file(groundtruth_path)
    hypothesis = extract_text_from_file(hypothesis_path)
    
    # Calculate metrics
    metrics = calculate_wer(ground_truth, hypothesis)
    
    result = {
        "hypothesis_file": hypothesis_path,
        "ground_truth_file": groundtruth_path,
        "wer": metrics["wer"],
        "accuracy": metrics["accuracy"],
        "substitutions": metrics["substitutions"],
        "deletions": metrics["deletions"],
        "insertions": metrics["insertions"],
        "total_words": metrics["total_words"],
    }
    
    if verbose:
        # Split into words for detailed comparison
        gt_words = ground_truth.split()
        hyp_words = hypothesis.split()
        
        # Find errors
        errors = []
        gt_idx = 0
        hyp_idx = 0
        
        while gt_idx < len(gt_words) or hyp_idx < len(hyp_words):
            if gt_idx >= len(gt_words):
                # Insertion
                errors.append(("INS", hyp_words[hyp_idx]))
                hyp_idx += 1
            elif hyp_idx >= len(hyp_words):
                # Deletion
                errors.append(("DEL", gt_words[gt_idx]))
                gt_idx += 1
            elif gt_words[gt_idx] == hyp_words[hyp_idx]:
                # Match
                errors.append(("OK", gt_words[gt_idx]))
                gt_idx += 1
                hyp_idx += 1
            else:
                # Substitution (assume replacement)
                errors.append(("SUB", f"{gt_words[gt_idx]} -> {hyp_words[hyp_idx]}"))
                gt_idx += 1
                hyp_idx += 1
        
        result["detailed_errors"] = errors[:50]  # First 50 for display
        result["ground_truth_sample"] = ground_truth[:200]
        result["hypothesis_sample"] = hypothesis[:200]
    
    return result


def batch_compare(config_folder: str, groundtruth_folder: str) -> List[Dict]:
    """Compare all files in a config folder against ground truth"""
    
    config_path = Path(config_folder)
    gt_path = Path(groundtruth_folder)
    
    if not config_path.exists():
        # Try benchmark_results prefix
        config_path = Path("benchmark_results") / config_folder
    
    if not config_path.exists():
        print(f"Error: Config folder not found: {config_folder}")
        return []
    
    if not gt_path.exists():
        print(f"Error: Ground truth folder not found: {groundtruth_folder}")
        return []
    
    results = []
    
    # Get all txt files in config folder - handle nested pattern like transcripts_4_full_features/1.txt
    txt_files = sorted(config_path.glob("*.txt"))
    
    for txt_file in txt_files:
        # Extract file number from filename (e.g., "1.txt" from "transcripts_4_full_features/1.txt")
        file_stem = txt_file.stem
        if file_stem.isdigit():
            file_num = file_stem
        else:
            # Try to extract number from filename
            parts = file_stem.split("_")
            file_num = parts[-1] if parts[-1].isdigit() else file_stem
        
        gt_file = gt_path / file_num / "transcript.txt"
        
        if not gt_file.exists():
            print(f"Skipping {txt_file.name}: ground truth not found")
            continue
        
        result = compare_files(str(txt_file), str(gt_file), verbose=False)
        results.append(result)
    
    return results


def print_result(result: Dict, verbose: bool = False):
    """Print comparison result"""
    print(f"\n{'=' * 60}")
    print(f"📊 COMPARISON RESULT")
    print(f"{'=' * 60}")
    
    if "ground_truth_file" in result:
        print(f"Ground Truth: {result.get('ground_truth_file', 'N/A')}")
        print(f"Hypothesis:   {result.get('hypothesis_file', 'N/A')}")
    
    print(f"\n📈 METRICS:")
    print(f"   WER:          {result['wer']:.2f}%")
    print(f"   Accuracy:    {result['accuracy']:.2f}%")
    print(f"   Substitutions: {result['substitutions']}")
    print(f"   Deletions:    {result['deletions']}")
    print(f"   Insertions:   {result['insertions']}")
    print(f"   Total Words:  {result['total_words']}")


def main():
    parser = argparse.ArgumentParser(
        description="Compare hypothesis transcription against ground truth"
    )
    parser.add_argument("--hyp", "--hypothesis", help="Hypothesis transcript file")
    parser.add_argument("--gt", "--groundtruth", help="Ground truth transcript file")
    parser.add_argument("-c", "--config", help="Config folder (e.g., transcripts_4_full_features)")
    parser.add_argument("-v", "--verbose", action="store_true", help="Show detailed errors")
    parser.add_argument("--groundtruth-folder", default="my_dataset", help="Ground truth folder path")
    
    args = parser.parse_args()
    
    # Single file comparison
    if args.hyp and args.gt:
        result = compare_files(args.hyp, args.gt, verbose=args.verbose)
        print_result(result, verbose=args.verbose)
    
    # Batch comparison
    elif args.config:
        results = batch_compare(args.config, args.groundtruth_folder)
        
        if results:
            avg_wer = sum(r["wer"] for r in results) / len(results)
            avg_accuracy = sum(r["accuracy"] for r in results) / len(results)
            total_subs = sum(r["substitutions"] for r in results)
            total_dels = sum(r["deletions"] for r in results)
            total_ins = sum(r["insertions"] for r in results)
            
            print(f"\n{'=' * 60}")
            print(f"📊 BATCH COMPARISON RESULT - {args.config}")
            print(f"{'=' * 60}")
            print(f"\n📈 AGGREGATE METRICS:")
            print(f"   Files:         {len(results)}")
            print(f"   Avg WER:       {avg_wer:.2f}%")
            print(f"   Avg Accuracy:   {avg_accuracy:.2f}%")
            print(f"   Total Subs:    {total_subs}")
            print(f"   Total Dels:    {total_dels}")
            print(f"   Total Ins:     {total_ins}")
            
            # Show files with highest WER
            print(f"\n⚠️  FILES WITH HIGHEST WER:")
            sorted_results = sorted(results, key=lambda x: x["wer"], reverse=True)
            for r in sorted_results[:5]:
                print(f"   {Path(r['hypothesis_file']).name}: {r['wer']:.2f}%")
    else:
        parser.print_help()


if __name__ == "__main__":
    main()