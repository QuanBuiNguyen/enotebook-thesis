"""Analyze high-WER files in detail"""
import sys
sys.path.insert(0, 'tests')
from compare_to_ground_truth import extract_text_from_file
from test_metrics import calculate_wer

files_to_analyze = [2, 24, 8, 13, 10]

for file_num in files_to_analyze:
    print("=" * 60)
    print(f"FILE {file_num} ANALYSIS")
    print("=" * 60)
    
    gt = extract_text_from_file(f'my_dataset/{file_num}/transcript.txt')
    hyp = extract_text_from_file(f'benchmark_results/transcripts_4_full_features/{file_num}.txt')
    
    m = calculate_wer(gt, hyp)
    
    print(f"\nWER: {m['wer']}%")
    print(f"Total words: {m['total_words']}")
    print(f"Substitutions: {m['substitutions']}")
    print(f"Deletions: {m['deletions']}")
    print(f"Insertions: {m['insertions']}")
    
    print(f"\n--- GROUND TRUTH (first 500 chars) ---")
    print(gt[:500])
    
    print(f"\n--- HYPOTHESIS (first 500 chars) ---")
    print(hyp[:500])
    print("\n")