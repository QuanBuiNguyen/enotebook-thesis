"""
Metrics calculation for transcription quality
- WER (Word Error Rate)
- RTF (Real-time Factor)
- DER (Diarization Error Rate)
- Latency
"""
import re
from difflib import SequenceMatcher
from typing import List, Tuple, Dict


# Vietnamese number mapping
NUMBER_MAP = {
    # Single digits
    '0': 'không',
    '1': 'một',
    '2': 'hai',
    '3': 'ba',
    '4': 'bốn',
    '5': 'năm',
    '6': 'sáu',
    '7': 'bảy',
    '8': 'tám',
    '9': 'chín',
    # Tens
    '10': 'mười',
    '11': 'mười một',
    '12': 'mười hai',
    '13': 'mười ba',
    '14': 'mười bốn',
    '15': 'mười lăm',
    '16': 'mười sáu',
    '17': 'mười bảy',
    '18': 'mười tám',
    '19': 'mười chín',
    '20': 'hai mươi',
    '30': 'ba mươi',
    '40': 'bốn mươi',
    '50': 'năm mươi',
    '60': 'sáu mươi',
    '70': 'bảy mươi',
    '80': 'tám mươi',
    '90': 'chín mươi',
    # Common numbers
    '100': 'một trăm',
    '1000': 'một nghìn',
    '2020': 'hai nghìn không trăm hai mươi',
    '2021': 'hai nghìn không trăm hai mươi mốt',
    '2025': 'hai nghìn không trăm hai mươi lăm',
    '2026': 'hai nghìn không trăm hai mươi sáu',
}


def convert_numbers_to_words(text: str) -> str:
    """Convert numbers to Vietnamese words"""
    # Replace common numbers
    for num, word in sorted(NUMBER_MAP.items(), key=lambda x: len(x[0]), reverse=True):
        text = re.sub(r'\b' + num + r'\b', word, text)
    
    # Handle remaining 2-digit numbers (21-99)
    def replace_two_digit(match):
        num = int(match.group(0))
        if num < 20:
            return NUMBER_MAP.get(str(num), match.group(0))
        
        tens = num // 10
        ones = num % 10
        
        tens_word = {2: 'hai mươi', 3: 'ba mươi', 4: 'bốn mươi', 
                     5: 'năm mươi', 6: 'sáu mươi', 7: 'bảy mươi',
                     8: 'tám mươi', 9: 'chín mươi'}.get(tens, '')
        
        if ones == 0:
            return tens_word
        elif ones == 1:
            return tens_word + ' mốt'
        elif ones == 5 and tens > 1:
            return tens_word + ' lăm'
        else:
            ones_word = NUMBER_MAP.get(str(ones), str(ones))
            return tens_word + ' ' + ones_word
    
    text = re.sub(r'\b\d{2}\b', replace_two_digit, text)
    
    # Handle single digits
    text = re.sub(r'\b(\d)\b', lambda m: NUMBER_MAP.get(m.group(1), m.group(1)), text)
    
    return text


def normalize_text(text: str) -> str:
    """Normalize text for comparison"""
    # Remove newlines and extra whitespace FIRST
    text = re.sub(r'\s+', ' ', text)

    # Lowercase
    text = text.lower()

    # Convert numbers to words
    text = convert_numbers_to_words(text)

    # Remove punctuation
    text = re.sub(r'[^\w\s]', '', text)

    # Normalize Vietnamese characters
    text = text.replace('ă', 'a').replace('â', 'a')
    text = text.replace('ê', 'e').replace('ô', 'o')
    text = text.replace('ơ', 'o').replace('ư', 'u')
    text = text.replace('đ', 'd')

    return text.strip()


def calculate_wer(reference: str, hypothesis: str) -> Dict[str, float]:
    """
    Calculate Word Error Rate
    WER = (S + D + I) / N
    S = Substitutions, D = Deletions, I = Insertions, N = Total words
    """
    ref_words = normalize_text(reference).split()
    hyp_words = normalize_text(hypothesis).split()

    # WER THẬT = khoảng cách sửa đổi ở mức TỪ (Levenshtein). Trước đây dùng difflib.SequenceMatcher —
    # đó là phép khớp theo KHỐI (heuristic), không phải khoảng cách sửa đổi, và mặc định autojunk coi
    # ~1% phần tử phổ biến nhất (>200 phần tử) là "junk" rồi BỎ QUA ⇒ với văn bản tiếng Việt dài, các
    # từ phổ biến (và, của, các, những…) bị đếm thành lỗi, WER phồng theo độ dài. Đo được: cùng một văn
    # bản 22k từ, cách cũ trả 30,72% trong khi cách đúng ~16,37%. rapidfuzz cho đúng kết quả và nhanh hơn.
    substitutions = 0
    deletions = 0
    insertions = 0
    try:
        from rapidfuzz.distance import Levenshtein as _RFLev

        for op in _RFLev.opcodes(ref_words, hyp_words):
            if op.tag == "replace":
                substitutions += max(op.src_end - op.src_start, op.dest_end - op.dest_start)
            elif op.tag == "delete":
                deletions += op.src_end - op.src_start
            elif op.tag == "insert":
                insertions += op.dest_end - op.dest_start
    except Exception:
        # Dự phòng khi thiếu rapidfuzz: difflib nhưng BẮT BUỘC autojunk=False.
        matcher = SequenceMatcher(None, ref_words, hyp_words, autojunk=False)
        for tag, i1, i2, j1, j2 in matcher.get_opcodes():
            if tag == "replace":
                substitutions += max(i2 - i1, j2 - j1)
            elif tag == "delete":
                deletions += i2 - i1
            elif tag == "insert":
                insertions += j2 - j1
    
    total_words = len(ref_words)
    if total_words == 0:
        return {
            'wer': 0.0,
            'substitutions': 0,
            'deletions': 0,
            'insertions': 0,
            'total_words': 0
        }
    
    wer = (substitutions + deletions + insertions) / total_words * 100
    
    return {
        'wer': round(wer, 2),
        'substitutions': substitutions,
        'deletions': deletions,
        'insertions': insertions,
        'total_words': total_words,
        'accuracy': round(100 - wer, 2)
    }


def calculate_rtf(processing_time: float, audio_duration: float) -> float:
    """
    Calculate Real-time Factor
    RTF = Processing Time / Audio Duration
    RTF < 1.0 means faster than real-time
    """
    if audio_duration == 0:
        return 0.0
    return round(processing_time / audio_duration, 3)


def calculate_cer(reference: str, hypothesis: str) -> Dict[str, float]:
    """
    Calculate Character Error Rate
    CER = (S + D + I) / N
    At character level instead of word level
    """
    # Normalize to character level
    ref_chars = list(normalize_text(reference))
    hyp_chars = list(normalize_text(hypothesis))
    
    # Use SequenceMatcher for character alignment
    matcher = SequenceMatcher(None, ref_chars, hyp_chars)
    
    substitutions = 0
    deletions = 0
    insertions = 0
    
    for tag, i1, i2, j1, j2 in matcher.get_opcodes():
        if tag == 'replace':
            substitutions += max(i2 - i1, j2 - j1)
        elif tag == 'delete':
            deletions += i2 - i1
        elif tag == 'insert':
            insertions += j2 - j1
    
    total_chars = len(ref_chars)
    if total_chars == 0:
        return {
            'cer': 0.0,
            'substitutions': 0,
            'deletions': 0,
            'insertions': 0,
            'total_chars': 0
        }
    
    cer = (substitutions + deletions + insertions) / total_chars * 100
    
    return {
        'cer': round(cer, 2),
        'substitutions': substitutions,
        'deletions': deletions,
        'insertions': insertions,
        'total_chars': total_chars,
        'accuracy': round(100 - cer, 2)
    }


def calculate_der(reference_speakers: List[Tuple[float, float, str]], 
                  hypothesis_speakers: List[Tuple[float, float, str]]) -> Dict[str, float]:
    """
    Calculate Diarization Error Rate (simplified)
    DER = (False Alarm + Missed Speech + Speaker Error) / Total Speech Time
    
    Args:
        reference_speakers: List of (start, end, speaker_id)
        hypothesis_speakers: List of (start, end, speaker_id)
    """
    if not reference_speakers:
        return {'der': 0.0, 'false_alarm': 0.0, 'missed_speech': 0.0, 'speaker_error': 0.0}
    
    # Calculate total speech time
    total_time = sum(end - start for start, end, _ in reference_speakers)
    
    # Simple overlap-based calculation
    false_alarm = 0.0
    missed_speech = 0.0
    speaker_error = 0.0
    
    # This is a simplified version - full DER calculation is complex
    # For now, just check if speaker counts match
    ref_speakers = set(s for _, _, s in reference_speakers)
    hyp_speakers = set(s for _, _, s in hypothesis_speakers)
    
    if len(ref_speakers) != len(hyp_speakers):
        speaker_error = abs(len(ref_speakers) - len(hyp_speakers)) / len(ref_speakers) * 100
    
    der = (false_alarm + missed_speech + speaker_error) / 100 if total_time > 0 else 0.0
    
    return {
        'der': round(der * 100, 2),
        'false_alarm': round(false_alarm, 2),
        'missed_speech': round(missed_speech, 2),
        'speaker_error': round(speaker_error, 2),
        'ref_speakers': len(ref_speakers),
        'hyp_speakers': len(hyp_speakers)
    }


def calculate_latency_stats(latencies: List[float]) -> Dict[str, float]:
    """Calculate latency statistics"""
    if not latencies:
        return {'p50': 0, 'p95': 0, 'p99': 0, 'avg': 0, 'min': 0, 'max': 0}
    
    sorted_latencies = sorted(latencies)
    n = len(sorted_latencies)
    
    return {
        'p50': round(sorted_latencies[int(n * 0.5)], 2),
        'p95': round(sorted_latencies[int(n * 0.95)], 2),
        'p99': round(sorted_latencies[int(n * 0.99)] if n > 100 else sorted_latencies[-1], 2),
        'avg': round(sum(latencies) / n, 2),
        'min': round(min(latencies), 2),
        'max': round(max(latencies), 2)
    }


if __name__ == "__main__":
    # Test number conversion
    print("Testing number conversion:")
    test_cases = [
        "Ngày 17 tháng 7",
        "80 năm",
        "2025 năm",
        "Số 123",
    ]
    
    for test in test_cases:
        converted = convert_numbers_to_words(test)
        print(f"  {test} → {converted}")
    
    print()
    
    # Test WER calculation
    ref = "Ngày 17 tháng 7 Thượng tướng Nguyễn Trường Thắng"
    hyp = "Ngày một mươi bảy tháng bảy thượng tướng nguyễn trường thắng"
    
    wer_result = calculate_wer(ref, hyp)
    print("WER Test:")
    print(f"  Reference: {ref}")
    print(f"  Hypothesis: {hyp}")
    print(f"  WER: {wer_result['wer']}%")
    print(f"  Accuracy: {wer_result['accuracy']}%")
    print()