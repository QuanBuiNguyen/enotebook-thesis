"""Run WER and CER comparison"""
import sys
sys.path.insert(0, 'tests')

from compare_to_ground_truth import extract_text_from_file
from vn_normalizer import normalize_for_comparison
from pathlib import Path
from test_metrics import calculate_wer, calculate_cer

def batch_compare_metrics(config_folder: str, groundtruth_folder: str = "my_dataset"):
    """Compare with WER and CER"""
    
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
        
        # Normalize
        gt_norm = normalize_for_comparison(gt)
        hyp_norm = normalize_for_comparison(hyp)
        
        # WER
        wer = calculate_wer(gt_norm, hyp_norm)
        # CER
        cer = calculate_cer(gt_norm, hyp_norm)
        
        results.append({
            "file": txt_file.name,
            "wer": wer["wer"],
            "cer": cer["cer"],
            "wer_subs": wer["substitutions"],
            "wer_dels": wer["deletions"],
            "wer_ins": wer["insertions"],
            "cer_subs": cer["substitutions"],
            "cer_dels": cer["deletions"],
            "cer_ins": cer["insertions"],
            "total_words": wer["total_words"],
            "total_chars": cer["total_chars"],
        })
    
    return results


if __name__ == "__main__":
    results = batch_compare_metrics("transcripts_4_full_features")
    
    avg_wer = sum(r["wer"] for r in results) / len(results)
    avg_cer = sum(r["cer"] for r in results) / len(results)
    avg_acc = 100 - avg_wer
    avg_acc_cer = 100 - avg_cer
    
    print("=" * 60)
    print("📊 WER vs CER COMPARISON")
    print("=" * 60)
    print(f"\n📈 AGGREGATE METRICS:")
    print(f"   Files:        {len(results)}")
    print(f"\n   WER:")
    print(f"     Average:     {avg_wer:.2f}%")
    print(f"     Accuracy:   {avg_acc:.2f}%")
    print(f"\n   CER:")
    print(f"     Average:    {avg_cer:.2f}%")
    print(f"     Accuracy:   {avg_acc_cer:.2f}%")
    
    print(f"\n⚠️  FILES WITH HIGHEST ERRORS:")
    print(f"\n   By WER:")
    sorted_wer = sorted(results, key=lambda x: x["wer"], reverse=True)
    for r in sorted_wer[:5]:
        print(f"     {r['file']}: WER {r['wer']:.2f}%, CER {r['cer']:.2f}%")
    
    print(f"\n   By CER:")
    sorted_cer = sorted(results, key=lambda x: x["cer"], reverse=True)
    for r in sorted_cer[:5]:
        print(f"     {r['file']}: WER {r['wer']:.2f}%, CER {r['cer']:.2f}%")