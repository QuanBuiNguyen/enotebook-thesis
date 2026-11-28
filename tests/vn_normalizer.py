"""
Vietnamese number normalizer for WER comparison
Converts Vietnamese number words to digits for fair comparison
"""

import re
from typing import Dict, List, Tuple


# Number word mappings
ONES = {
    "không": 0, "một": 1, "hai": 2, "ba": 3, "bốn": 4, "tư": 4, 
    "năm": 5, "lăm": 5, "lèm": 5, "sáu": 6, "bảy": 7, "bẩy": 7, "bảy": 7,
    "tám": 8, "chín": 9
}

TEENS = {
    "mười": 10, "mươi": 10, "mươi": 10,
    "mười một": 11, "mươi một": 11,
    "mười hai": 12, "mươi hai": 12,
    "mười ba": 13, "mươi ba": 13,
    "mười tư": 14, "mươi tư": 14,
    "mười lăm": 15, "mươi lăm": 15,
    "mười sáu": 16, "mươi sáu": 16,
    "mười bảy": 17, "mươi bảy": 17,
    "mười tám": 18, "mươi tám": 18,
    "mười chín": 19, "mươi chín": 19,
}

TENS = {
    "hai mươi": 20, "hai mươi": 20,
    "ba mươi": 30, "ba mươi": 30,
    "bốn mươi": 40, "bươi mươi": 40,
    "năm mươi": 50,
    "sáu mươi": 60,
    "bảy mươi": 70,
    "tám mươi": 80,
    "chín mươi": 90,
}

MULTIPLIERS = {
    "nghìn": 1000, "ngàn": 1000,
    "trăm": 100, "triệu": 1000000, "tỷ": 1000000000,
}

# Ordinal words
ORDINALS = {
    "thứ nhất": "1", "thứ năm": "5", "thứ sáu": "6", "thứ bảy": "7", "thứ tám": "8", "thứ chín": "9",
    "thứ mười": "10", "thứ mười một": "11", "thứ mười hai": "12",
    "nhất": "1", "nhì": "2", "ba": "3", "tư": "4", "tứ": "4",
    "lăm": "5", "lèm": "5",
}

# Month mappings
MONTHS = {
    "giêng": 1, "một": 1, "tháng một": 1, "tháng mười": 10, "tháng mười một": 11,
    "hai": 2, "ba": 3, "tư": 4, "năm": 5, "sáu": 6, "bảy": 7, "tám": 8, "chín": 9,
    "mười": 10, "mười một": 11, "mười hai": 12,
}


def normalize_numbers(text: str) -> str:
    """Normalize Vietnamese number words to digits"""
    
    text = text.lower()
    
    # Handle dates like "ngày mùng 10" -> "ngày 10"
    text = re.sub(r'ngày\s+mùng\s+(\d+)', r'ngày \1', text)
    text = re.sub(r'ngày\s+mười\s+(\d+)', r'ngày 1\1', text)
    text = re.sub(r'ngày\s+mươi\s+(\d+)', r'ngày 1\1', text)
    
    # Handle "mùng X" -> X
    text = re.sub(r'\bmùng\s+(\d+)\b', r'\1', text)
    
    # Handle "một mươi" -> 10, "hai mươi" -> 20, etc.
    text = re.sub(r'một mươi', '10', text)
    text = re.sub(r'hai mươi', '20', text)
    text = re.sub(r'ba mươi', '30', text)
    text = re.sub(r'bốn mươi', '40', text)
    text = re.sub(r'năm mươi', '50', text)
    text = re.sub(r'sáu mươi', '60', text)
    text = re.sub(r'bảy mươi', '70', text)
    text = re.sub(r'tám mươi', '80', text)
    text = re.sub(r'chín mươi', '90', text)
    text = re.sub(r'bẩy mươi', '70', text)
    
    # Handle "mười" -> 10, "mươi" -> 10
    text = re.sub(r'\bmười\b', '10', text)
    text = re.sub(r'\bmươi\b', '10', text)
    text = re.sub(r'\bmươi\b', '10', text)
    
    # Handle teen numbers - more specific first
    text = re.sub(r'mười một', '11', text)
    text = re.sub(r'mười hai', '12', text)
    text = re.sub(r'mười ba', '13', text)
    text = re.sub(r'mười tư', '14', text)
    text = re.sub(r'mười lăm', '15', text)
    text = re.sub(r'mười sáu', '16', text)
    text = re.sub(r'mười bảy', '17', text)
    text = re.sub(r'mười tám', '18', text)
    text = re.sub(r'mười chín', '19', text)
    
    # Handle "một" that aren't months
    text = re.sub(r'\bmột\b(?!\s+tháng)', '1', text)
    
    # Handle simple numbers 0-9
    for word, digit in ONES.items():
        if word not in ['một', 'mười', 'mươi']:
            text = re.sub(rf'\b{word}\b', str(digit), text)
    
    # Handle "năm" year context  
    text = re.sub(r'năm\s+(\d{4})', r'năm \1', text)
    
    return text


def normalize_for_comparison(text: str) -> str:
    """
    Normalize text for WER comparison:
    - Lowercase
    - Remove punctuation
    - Normalize numbers
    - Normalize whitespace
    """
    text = text.lower()
    
    # Normalize numbers first (before removing punctuation)
    text = normalize_numbers(text)
    
    # Remove punctuation
    text = re.sub(r'[.,;:!?()"\'-]', '', text)
    text = re.sub(r'\s+', ' ', text)
    
    # Normalize Vietnamese special chars
    text = text.replace('đ', 'd').replace('Đ', 'd')
    
    return text.strip()


def compare_normalized(ground_truth: str, hypothesis: str, verbose: bool = False) -> Dict:
    """Compare with normalization"""
    
    gt_norm = normalize_for_comparison(ground_truth)
    hyp_norm = normalize_for_comparison(hypothesis)
    
    from test_metrics import calculate_wer
    metrics = calculate_wer(gt_norm, hyp_norm)
    
    if verbose:
        print("=== NORMALIZED GROUND TRUTH ===")
        print(gt_norm[:300])
        print("\n=== NORMALIZED HYPOTHESIS ===")
        print(hyp_norm[:300])
    
    return {
        "wer": metrics["wer"],
        "accuracy": metrics["accuracy"],
        "substitutions": metrics["substitutions"],
        "deletions": metrics["deletions"],
        "insertions": metrics["insertions"],
        "total_words": metrics["total_words"],
    }


if __name__ == "__main__":
    # Test normalizer
    test_cases = [
        "ngày mùng 10 tháng 7",
        "ngày một mươi bảy tháng bảy",
        "một mươi bảy tháng bảy",
        "hai mươi năm 2024",
    ]
    
    print("=== NORMALIZER TEST ===\n")
    for tc in test_cases:
        print(f"'{tc}' -> '{normalize_for_comparison(tc)}'")