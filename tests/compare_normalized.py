"""Run WER comparison with normalization"""
import sys
sys.path.insert(0, 'tests')

from compare_to_ground_truth import extract_text_from_file
from vn_normalizer import compare_normalized
from pathlib import Path

def batch_compare_normalized(config_folder: str, groundtruth_folder: str = "my_dataset"):
    """Compare with normalization"""
    
    config_path = Path("benchmark_results") / config_folder
    gt_path = Path(groundtruth_folder)
    
    results = []
    txt_files = sorted(config_path.glob("*.txt"))
    
    for txt_file in txt_files:
        file_stem = txt_file.stem
        file_num = file_stem
        
        gt_file = gt_path / file_num / "transcript.txt"
        if not gt_file.exists():
            continue
        
        gt = extract_text_from_file(str(gt_file))
        hyp = extract_text_from_file(str(txt_file))
        
        # Compare with normalization
        result = compare_normalized(gt, hyp, verbose=False)
        result["file"] = txt_file.name
        results.append(result)
    
    return results


if __name__ == "__main__":
    results = batch_compare_normalized("transcripts_4_full_features")
    
    avg_wer = sum(r["wer"] for r in results) / len(results)
    avg_acc = sum(r["accuracy"] for r in results) / len(results)
    total_subs = sum(r["substitutions"] for r in results)
    total_dels = sum(r["deletions"] for r in results)
    total_ins = sum(r["insertions"] for r in results)
    
    print("=" * 60)
    print("📊 WER COMPARISON WITH NORMALIZATION")
    print("=" * 60)
    print(f"\n📈 NORMALIZED METRICS:")
    print(f"   Files:        {len(results)}")
    print(f"   Avg WER:     {avg_wer:.2f}%")
    print(f"   Avg Acc:      {avg_acc:.2f}%")
    print(f"   Total Subs:   {total_subs}")
    print(f"   Total Dels:   {total_dels}")
    print(f"   Total Ins:    {total_ins}")
    
    print(f"\n⚠️  FILES WITH HIGHEST WER (normalized):")
    sorted_results = sorted(results, key=lambda x: x["wer"], reverse=True)
    for r in sorted_results[:5]:
        print(f"   {r['file']}: {r['wer']:.2f}%")