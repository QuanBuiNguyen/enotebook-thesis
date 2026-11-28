"""Analyze high-WER files in detail with normalized comparison"""
import sys
sys.path.insert(0, 'tests')

from compare_to_ground_truth import extract_text_from_file
from vn_normalizer import compare_normalized, normalize_for_comparison

files_to_analyze = [2, 13, 24, 10, 8]

for file_num in files_to_analyze:
    print("=" * 70)
    print(f"FILE {file_num} DETAILED ANALYSIS")
    print("=" * 70)
    
    gt = extract_text_from_file(f'my_dataset/{file_num}/transcript.txt')
    hyp = extract_text_from_file(f'benchmark_results/transcripts_4_full_features/{file_num}.txt')
    
    # Normalized comparison
    result = compare_normalized(gt, hyp, verbose=True)
    
    print(f"\n--- METRICS ---")
    print(f"WER: {result['wer']}%")
    print(f"Substitutions: {result['substitutions']}")
    print(f"Deletions: {result['deletions']}")
    print(f"Insertions: {result['insertions']}")
    print(f"Total words: {result['total_words']}")
    
    # Show normalized versions
    gt_norm = normalize_for_comparison(gt)
    hyp_norm = normalize_for_comparison(hyp)
    
    print(f"\n--- NORMALIZED GROUND TRUTH (first 400 chars) ---")
    print(gt_norm[:400])
    
    print(f"\n--- NORMALIZED HYPOTHESIS (first 400 chars) ---")
    print(hyp_norm[:400])
    
    # Find differences word by word
    gt_words = gt_norm.split()
    hyp_words = hyp_norm.split()
    
    print(f"\n--- WORD DIFFERENCES (first 20) ---")
    gt_idx = 0
    hyp_idx = 0
    diffs = []
    max_diffs = 20
    
    while (gt_idx < len(gt_words) or hyp_idx < len(hyp_words)) and len(diffs) < max_diffs:
        if gt_idx >= len(gt_words):
            diffs.append(f"+INS: {hyp_words[hyp_idx]}")
            hyp_idx += 1
        elif hyp_idx >= len(hyp_words):
            diffs.append(f"-DEL: {gt_words[gt_idx]}")
            gt_idx += 1
        elif gt_words[gt_idx] == hyp_words[hyp_idx]:
            gt_idx += 1
            hyp_idx += 1
        else:
            diffs.append(f"SUB: {gt_words[gt_idx]} != {hyp_words[hyp_idx]}")
            gt_idx += 1
            hyp_idx += 1
    
    for d in diffs:
        print(f"  {d}")
    
    print("\n")