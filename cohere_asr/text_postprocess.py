"""
Text Post-Processing for Cohere ASR
Standardization, hotfix patterns, and Vietnamese number normalization
"""

import os
import warnings
import re
import json
import logging
import requests
from typing import List, Optional, Dict, Tuple
from pathlib import Path

try:
    import torch
except ImportError:
    torch = None


def log_info(msg: str):
    """Print info message that will show in server logs"""
    print(f"[INFO] {msg}", flush=True)


def log_error(msg: str):
    """Print error message that will show in server logs"""
    print(f"[ERROR] {msg}", flush=True)


logger = logging.getLogger(__name__)

# Vietnamese spoken number words
VIET_NUM_WORDS = {
    'không': 0, 'mot': 1, 'hai': 2, 'ba': 3, 'bốn': 4, 'bon': 4,
    'năm': 5, 'nam': 5, 'sau': 6, 'sáu': 6, 'bảy': 7, 'bay': 7,
    'tam': 8, 'tám': 8, 'chín': 9, 'chin': 9, 'muoi': 10, 'mươi': 10,
    'mười': 10,
}

# Common Vietnamese number compounds
VIET_NUMBER_COMPOUNDS = {
    'hai mươi': 20, 'hai muoi': 20, 'ba mươi': 30, 'ba muoi': 30,
    'bốn mươi': 40, 'bon muoi': 40, 'năm mươi': 50, 'nam muoi': 50,
    'sáu mươi': 60, 'sau muoi': 60, 'bảy mươi': 70, 'bay muoi': 70,
    'tám mươi': 80, 'tam muoi': 80, 'chín mươi': 90, 'chin muoi': 90,
    'hai mươi mốt': 21, 'hai muoi mot': 21, 'hai mươi tư': 24,
    'hai muoi tu': 24, 'hai lăm': 25, 'hai lam': 25,
}


def standardize_text(text: str) -> str:
    """
    Standardize text by capitalizing after sentence-ending punctuation
    and normalizing spacing
    """
    if not text or len(text.strip()) < 2:
        return text

    # Capitalize first character, but skip if the first word is a
    # lowercase fragment (likely a continuation from a chunk boundary cut)
    first_word = text.split()[0] if text.split() else ""
    if not (first_word and first_word[0].islower() and len(first_word) <= 2):
        text = text[0].upper() + text[1:] if len(text) > 1 else text.upper()

    # Normalize spacing after punctuation: collapse multiple spaces into one
    for punct in [".", "?", "!"]:
        text = re.sub(rf'{re.escape(punct)}\s*', punct + ' ', text)

    # Capitalize first letter after each sentence-ending punctuation,
    # but only if the next word starts with an uppercase letter or is
    # long enough to be a real sentence start (not a lowercase
    # continuation from a chunk boundary cut).
    for punct in [". ", "? ", "! "]:
        parts = text.split(punct)
        capitalized_parts = []
        for p in parts[1:]:
            if p and len(p) > 0:
                if p[0].islower():
                    capitalized_parts.append(p)
                else:
                    capitalized_parts.append(p[0].upper() + p[1:])
            else:
                capitalized_parts.append(p)
        text = punct.join([parts[0]] + capitalized_parts)

    return text.strip()


def apply_punctuation_hotfix(text: str) -> str:
    """
    Fix common punctuation issues in ASR output
    - Replace trailing commas with periods
    - Fix repeated punctuation
    - Add missing space after punctuation
    """
    if not text:
        return text

    # Replace trailing comma with period
    text = re.sub(r',\s*$', '.', text)

    # Fix repeated punctuation (e.g., "!!" -> "!")
    text = re.sub(r'([.!?])\1+', r'\1', text)

    # Fix missing space after punctuation
    text = re.sub(r'([.!?])([A-Za-zÀ-ÿ])', r'\1 \2', text)

    # Collapse multiple spaces
    text = re.sub(r'\s+', ' ', text)

    return text.strip()


def restore_basic_sentence_punctuation(text: str) -> str:
    """
    Lightweight punctuation fallback for ASR text when no punctuation model is
    available. It intentionally only adds terminal punctuation and capitalization;
    heavy comma restoration should stay behind an optional model/LLM step.
    """
    if not text:
        return text

    text = re.sub(r'\s+', ' ', text).strip()
    if not text:
        return text

    text = text[0].upper() + text[1:] if len(text) > 1 else text.upper()
    if re.search(r'[.!?:;]$', text):
        return text

    lower = text.lower()
    end_markers = [
        "không", "khong", "chưa", "chua", "à", "ạ", "nhỉ", "nhi", "sao",
        "gì", "gi", "vậy", "vay", "thế", "the", "hả", "ha", "hử", "hu",
        "nhé", "nhe", "chứ", "chu",
        "phải không", "phai khong", "đúng không", "dung khong",
    ]
    start_markers = [
        "tại sao", "vì sao", "bao giờ", "khi nào", "ở đâu", "ai ", "ai là",
        "cái gì", "thế nào", "như thế nào", "làm sao",
        "tai sao", "vi sao", "bao gio", "khi nao", "o dau", "ai la",
        "cai gi", "the nao", "nhu the nao", "lam sao",
    ]
    if any(lower == marker or lower.endswith(" " + marker) for marker in end_markers):
        return text + "?"
    if any(lower.startswith(marker) for marker in start_markers):
        return text + "?"
    return text + "."


class PatternHotfix:
    """Apply regex-based pattern substitutions from JSON config"""

    def __init__(self, config_path: Optional[str] = None):
        self.patterns: List[Tuple[str, str]] = []
        self.strip_phrases: List[str] = []

        if config_path:
            self.load_config(config_path)
        else:
            self._load_default_patterns()

    def load_config(self, config_path: str):
        """Load hotfix patterns from JSON file"""
        path = Path(config_path)
        if not path.exists():
            logger.warning(f"Hotfix config not found: {config_path}")
            self._load_default_patterns()
            return

        try:
            with open(path, 'r', encoding='utf-8') as f:
                config = json.load(f)

            self.patterns = [
                (p['pattern'], p['replacement'])
                for p in config.get('patterns', [])
            ]
            self.strip_phrases = config.get('strip_phrases', [])

            logger.info(f"Loaded {len(self.patterns)} hotfix patterns")

        except Exception as e:
            logger.error(f"Failed to load hotfix config: {e}")
            self._load_default_patterns()

    def _load_default_patterns(self):
        """Load basic Vietnamese hotfix patterns"""
        # Strip common YouTube boilerplate
        self.strip_phrases = [
            "Hãy subscribe cho kênh",
            "Cảm ơn các bạn đã theo dõi",
            "Hẹn gặp lại",
        ]

        # Basic regex patterns
        self.patterns = [
            (r'\bthưa các bạn\b', ''),  # Remove filler
            (r'\bừ thì\b', ''),
            (r'\bà thì\b', ''),
        ]

    def apply(self, text: str) -> str:
        """Apply hotfix patterns to text"""
        if not text:
            return text

        # Strip boilerplate phrases
        for phrase in self.strip_phrases:
            text = text.replace(phrase, '')

        # Apply regex patterns
        for pattern, replacement in self.patterns:
            text = re.sub(pattern, replacement, text, flags=re.IGNORECASE)

        return text.strip()


def standardize_vietnamese_numbers(text: str) -> str:
    """
    Standardize Vietnamese spoken numbers to digits
    Handles: time expressions, letter+number patterns, percentages
    """
    if not text:
        return text

    # Time expressions: "X giờ Y" -> "X.Y"
    # "chín giờ ba mươi" -> "09.30"
    text = _standardize_time(text)

    # Letter + number patterns
    # "T hai", "K ba" -> "T2", "K3"
    text = _standardize_letter_number(text)

    # Percentages: "X phần trăm" -> "X%"
    text = re.sub(
        r'(\d+)\s*(?:phần\s*trăm|phan\s*tram)\b',
        r'\1%',
        text,
        flags=re.IGNORECASE
    )

    return text


def fuzzy_match_phonetic(text: str) -> str:
    """
    Fix common Vietnamese phonetic errors (homophones)
    Replaces common ASR misrecognitions with correct form
    """
    if not text:
        return text
    
    text_lower = text.lower()
    
    phonetic_fixes = [
        ('cư', 'kư'),
        (' ku ', ' không '),
        (' ko ', ' không '),
        (' k ', ' không '),
        (' dc ', ' được '),
        (' đc ', ' được '),
        (' bt ', ' biết '),
        (' bít ', ' biết '),
        (' trog ', ' trong '),
    ]
    
    for wrong, correct in phonetic_fixes:
        text_lower = re.sub(rf'\b{re.escape(wrong)}\b', correct, text_lower)
    
    # Fix spacing around punctuation
    text_lower = re.sub(r'\s+', ' ', text_lower)
    
    return text_lower


def _standardize_time(text: str) -> str:
    """Standardize time expressions like 'X giờ Y' -> 'X.Y'"""
    def replace_time(match):
        hour = match.group(1)
        minute = match.group(2)

        # Convert hour to digits if it's a word
        try:
            hour_num = int(hour)
            hour = str(hour_num)
        except ValueError:
            if hour in VIET_NUM_WORDS:
                hour = str(VIET_NUM_WORDS[hour])
            elif hour in VIET_NUMBER_COMPOUNDS:
                hour = str(VIET_NUMBER_COMPOUNDS[hour])

        # Convert minute to digits if it's a word
        try:
            min_num = int(minute)
            minute = str(min_num)
        except ValueError:
            if minute in VIET_NUM_WORDS:
                minute = str(VIET_NUM_WORDS[minute])
            elif minute in VIET_NUMBER_COMPOUNDS:
                minute = str(VIET_NUMBER_COMPOUNDS[minute])

        return f"{hour.zfill(2)}.{minute.zfill(2)}"

    # Match: (digit or word) giờ (digit or word)
    text = re.sub(
        r'(\d+|' + '|'.join(list(VIET_NUM_WORDS.keys()) + list(VIET_NUMBER_COMPOUNDS.keys())) + r')\s+giờ\s+'
        r'(\d+|' + '|'.join(list(VIET_NUM_WORDS.keys()) + list(VIET_NUMBER_COMPOUNDS.keys())) + r')',
        replace_time,
        text,
        flags=re.IGNORECASE
    )

    # Match: "X giờ" (no minutes) -> "X.00"
    def replace_hour_only(match):
        hour = match.group(1)
        try:
            hour_num = int(hour)
            hour = str(hour_num)
        except ValueError:
            if hour in VIET_NUM_WORDS:
                hour = str(VIET_NUM_WORDS[hour])
            elif hour in VIET_NUMBER_COMPOUNDS:
                hour = str(VIET_NUMBER_COMPOUNDS[hour])

        return f"{hour.zfill(2)}.00"

    text = re.sub(
        r'(\d+|' + '|'.join(list(VIET_NUM_WORDS.keys()) + list(VIET_NUMBER_COMPOUNDS.keys())) + r')\s+giờ\b',
        replace_hour_only,
        text,
        flags=re.IGNORECASE
    )

    return text


def _standardize_letter_number(text: str) -> str:
    """Standardize letter+number patterns like 'T hai' -> 'T2'"""
    letter_patterns = [
        (r'\bT\s+', 'T'),   # T + number
        (r'\bK\s+', 'K'),   # K + number
        (r'\bQ\s+', 'Q'),   # Q + number
        (r'\bC\s+', 'C'),   # C + number
        (r'\bD\s+', 'D'),   # D + number
        (r'\bB\s+', 'B'),   # B + number
        (r'\bH\s+', 'H'),   # H + number
    ]

    for pattern, letter in letter_patterns:
        def replace_with_number(match, letter=letter):
            number_word = match.group(1)
            try:
                number = int(number_word)
            except ValueError:
                if number_word in VIET_NUM_WORDS:
                    number = VIET_NUM_WORDS[number_word]
                elif number_word in VIET_NUMBER_COMPOUNDS:
                    number = VIET_NUMBER_COMPOUNDS[number_word]
                else:
                    return match.group(0)  # No match, return original

            return f"{letter}{number}"

        text = re.sub(
            pattern + r'(\d+|' + '|'.join(list(VIET_NUM_WORDS.keys()) + list(VIET_NUMBER_COMPOUNDS.keys())) + r')\b',
            replace_with_number,
            text,
            flags=re.IGNORECASE
        )

    return text


def detect_ugly_output(text: str) -> bool:
    """
    Detect malformed ASR output that should be retried
    Returns True if output looks bad
    """
    if not text or len(text.strip()) < 2:
        return True

    # Check for repeated characters (>3 same chars in a row)
    if re.search(r'(.)\1{3,}', text):
        return True

    # Check for excessive special characters
    special_ratio = len(re.findall(r'[^\w\s]', text)) / max(len(text), 1)
    if special_ratio > 0.3:
        return True

    # Check for common error patterns
    error_patterns = [
        r'^\s*[.,;:!?]+\s*$',  # Only punctuation
        r'\b(\w+)\s+\1\s+\1\b',  # Triple word repetition
    ]

    for pattern in error_patterns:
        if re.search(pattern, text):
            return True

    return False


class ViBertCAPUProcessor:
    """Lightweight ONNX-based Vietnamese punctuation + capitalization."""
    MODEL_ID = "welcomyou/vibert-capu-onnx"

    def __init__(self, hf_token=None):
        self.hf_token = hf_token
        self.model_path = None
        self.session = None
        self.tokenizer = None
        self.id2label = {}

    def load(self):
        if self.session is None:
            import onnxruntime as ort
            from huggingface_hub import snapshot_download
            from transformers import AutoTokenizer
            import glob, json, os

            print(f"[INFO] Loading ViBertCAPU model from HF: {self.MODEL_ID}", flush=True)
            local_dir = snapshot_download(repo_id=self.MODEL_ID, token=self.hf_token)
            print(f"[INFO] Model downloaded to: {local_dir}", flush=True)

            # Find the ONNX file
            onnx_files = glob.glob(f"{local_dir}/*.onnx")
            if not onnx_files:
                raise FileNotFoundError(f"No .onnx file found in {local_dir}")
            int8_files = [f for f in onnx_files if "int8" in f]
            self.model_path = int8_files[0] if int8_files else onnx_files[0]

            self.session = ort.InferenceSession(self.model_path, providers=["CPUExecutionProvider"])
            self.tokenizer = AutoTokenizer.from_pretrained(local_dir, token=self.hf_token)
            
            # Load label mapping from model repository (vocabulary/labels.txt or config.json)
            self.id2label = self._load_id2label(local_dir)
            
            print(f"[INFO] ViBertCAPU model loaded successfully: {self.model_path} with {len(self.id2label)} labels", flush=True)

    def _load_id2label(self, local_dir: str) -> dict:
        """Load id2label mapping from model repository (vocabulary/labels.txt or config.json)"""
        import os
        
        # Try vocabulary/labels.txt first (GECToR format)
        labels_path = os.path.join(local_dir, "vocabulary", "labels.txt")
        if os.path.exists(labels_path):
            with open(labels_path, encoding="utf-8") as f:
                labels = [line.strip() for line in f if line.strip()]
            return {i: label for i, label in enumerate(labels)}
        
        # Fallback: try config.json id2label
        config_path = os.path.join(local_dir, "config.json")
        if os.path.exists(config_path):
            with open(config_path, encoding="utf-8") as f:
                config = json.load(f)
            raw = config.get("id2label", {})
            if raw:
                return {int(k): v for k, v in raw.items()}
        
        # Fallback: hardcoded from model card (15 GECToR actions for ViBert-capu)
        logger.warning("Using hardcoded id2label mapping from model card")
        return {
            0: "@KEEP",
            1: "@TRANSFORM_CASE_CAPITAL",
            2: "@APPEND_,",
            3: "@APPEND_.",
            4: "@TRANSFORM_VERB_VB_VBN",
            5: "@TRANSFORM_CASE_UPPER",
            6: "@APPEND_:",
            7: "@APPEND_?",
            8: "@TRANSFORM_VERB_VB_VBC",
            9: "@TRANSFORM_CASE_LOWER",
            10: "@TRANSFORM_CASE_CAPITAL_1",
            11: "@TRANSFORM_CASE_UPPER_-1",
            12: "@MERGE_SPACE",
            13: "@@UNKNOWN@@",
            14: "@@PADDING@@",
        }

    def _apply_label(self, word: str, label: str) -> str:
        """Apply GECToR-style edit action to a word based on the ONNX output."""
        # Khớp label chính xác với GECToR actions
        if label == "$KEEP":
            return word
        elif label == "$TRANSFORM_CASE_CAPITAL":
            return word[0].upper() + word[1:] if word else word
        elif label == "$APPEND_.":
            return word + "."
        elif label == "$APPEND_,":
            return word + ","
        elif label == "$TRANSFORM_CASE_UPPER":
            return word.upper() if word else word
        elif label == "$APPEND_:":
            return word + ":"
        elif label == "$APPEND_?":
            return word + "?"
        elif label == "$TRANSFORM_CASE_LOWER":
            return word.lower() if word else word
        elif label == "$TRANSFORM_CASE_CAPITAL_1":
            return word[0].upper() + (word[1:].lower() if len(word) > 1 else "") if word else word
        elif label == "$TRANSFORM_CASE_UPPER_-1":
            return word[:-1].upper() + word[-1] if len(word) > 1 else word.upper() if word else word
        elif label == "$MERGE_SPACE":
            return word
        elif label == "@@UNKNOWN@@":
            return word
        elif label == "@@PADDING@@":
            return ""
        # Default fallback
        return word

    def process(self, text: str) -> str:
        if not text or len(text.strip()) == 0:
            return text
        try:
            self.load()
            import numpy as np

            words = text.strip().split()
            if not words:
                return text

            # Tokenize with word alignment (required for input_offsets)
            encoding = self.tokenizer(
                words,
                is_split_into_words=True,
                return_tensors="np",
                padding=False,
                truncation=True,
                max_length=512,
            )

            # input_offsets: word index per token, -1 for special tokens
            word_ids = encoding.word_ids()
            input_offsets = np.array(
                [[wi if wi is not None else -1 for wi in word_ids]], dtype=np.int64
            )

            # Build ONNX inputs dynamically from session's expected input names
            required = {inp.name for inp in self.session.get_inputs()}
            onnx_inputs = {}
            if "input_ids" in required:
                onnx_inputs["input_ids"] = encoding["input_ids"]
            if "attention_mask" in required:
                onnx_inputs["attention_mask"] = encoding["attention_mask"]
            if "token_type_ids" in required and "token_type_ids" in encoding:
                onnx_inputs["token_type_ids"] = encoding["token_type_ids"]
            if "input_offsets" in required:
                onnx_inputs["input_offsets"] = input_offsets

            outputs = self.session.run(None, onnx_inputs)
            # outputs[0] shape: (1, num_words, num_labels)
            logits = outputs[0]
            preds = np.argmax(logits, axis=-1)[0]  # (num_words,)

            if not self.id2label:
                print("[WARNING] ViBertCAPUProcessor: no id2label map loaded, returning text unchanged", flush=True)
                return text  # No label map — can't decode

            result = []
            for i, word in enumerate(words):
                label = self.id2label.get(int(preds[i]), "O") if i < len(preds) else "O"
                result.append(self._apply_label(word, label))

            processed = " ".join(result)
            print(f"[WARNING] ViBertCAPUProcessor: output may have incorrect punctuation, consider using Tourmii instead", flush=True)
            return processed

        except Exception as e:
            print(f"[ERROR] ViBertCAPUProcessor error: {e}", flush=True)
            logger.error(f"ViBertCAPUProcessor error: {e}")

        return text


# Độ dài cửa sổ cho model phục hồi dấu câu. Model bị cắt ở 512 token; chừa chỗ cho token đặc biệt nên
# dùng 480. Vượt qua giới hạn này thì model KHÔNG báo lỗi, nó chỉ trả về phần đầu — đã gây mất nội dung
# thật trên biên bản dài.
POSTPROCESS_TOKEN_BUDGET = 480
# Nếu bản phục hồi ngắn hơn tỉ lệ này so với bản gốc thì coi là hỏng và giữ nguyên bản gốc.
POSTPROCESS_MIN_KEEP_RATIO = 0.6

_SENTENCE_BOUNDARY_RE = re.compile(r"(?<=[.!?…;:])\s+|\n+")


def keeps_enough_content(original: str, restored: str,
                         min_ratio: float = POSTPROCESS_MIN_KEEP_RATIO) -> bool:
    """Bản phục hồi có giữ đủ nội dung để được dùng thay bản gốc không?

    Một bước "phục hồi dấu câu" không bao giờ được phép làm mất nội dung. Nếu bản phục hồi ngắn hơn
    đáng kể so với bản gốc thì trả về False để nơi gọi giữ nguyên bản gốc.
    """
    original_words = len((original or "").split())
    if original_words == 0:
        return True
    return len((restored or "").split()) >= min_ratio * original_words


def split_text_for_model(text: str, count_tokens, budget: int = POSTPROCESS_TOKEN_BUDGET,
                         probe_step: int = 20) -> List[str]:
    """Chia văn bản thành các cửa sổ ≤ budget token, cắt ở ranh giới câu khi có thể.

    count_tokens: hàm đếm token thật của tokenizer (không tính token đặc biệt).
    Câu quá dài (thường gặp: văn bản ASR chưa có dấu câu) được cắt tiếp theo từ, cứ probe_step từ lại
    kiểm tra một lần để không phải đếm token cho từng từ một.
    """
    text = (text or "").strip()
    if not text:
        return []

    windows: List[str] = []
    current = ""
    for unit in _SENTENCE_BOUNDARY_RE.split(text):
        unit = unit.strip()
        if not unit:
            continue
        candidate = (current + " " + unit).strip() if current else unit
        if count_tokens(candidate) <= budget:
            current = candidate
            continue
        if current:
            windows.append(current)
            current = ""
        if count_tokens(unit) <= budget:
            current = unit
            continue

        words = unit.split()
        piece: List[str] = []
        for word in words:
            piece.append(word)
            if len(piece) >= probe_step and count_tokens(" ".join(piece)) > budget:
                piece.pop()
                if piece:
                    windows.append(" ".join(piece))
                piece = [word]
        if piece:
            current = " ".join(piece)

    if current:
        windows.append(current)
    return windows


class TourmiiProcessor:
    """Full Vietnamese normalization: punct + cap + number denorm."""
    MODEL_ID = "tourmii/vietnamese-punc-cap-denorm-v1"

    def __init__(self, hf_token=None, device=None):
        self.hf_token = hf_token
        if device is None:
            device = "cuda" if torch is not None and torch.cuda.is_available() else "cpu"
        self.device = device
        self.model = None
        self.tokenizer = None

    def _to_device(self, tensors):
        if self.device == "cuda" and torch is not None and torch.cuda.is_available():
            return {k: v.to("cuda") for k, v in tensors.items()}
        return tensors

    def load(self):
        if self.model is None:
            from transformers import AutoModelForSeq2SeqLM, AutoTokenizer
            logger.info(f"Loading TourmiiProcessor model from {self.MODEL_ID}")
            device_id = 0 if self.device == "cuda" and torch is not None and torch.cuda.is_available() else -1
            self.tokenizer = AutoTokenizer.from_pretrained(self.MODEL_ID, token=self.hf_token)
            self.model = AutoModelForSeq2SeqLM.from_pretrained(self.MODEL_ID, token=self.hf_token)
            if device_id >= 0:
                self.model = self.model.cuda()
            else:
                self.model = self.model.cpu()
            logger.info(f"TourmiiProcessor model loaded successfully")

    def _count_tokens(self, text: str) -> int:
        return len(self.tokenizer(text, add_special_tokens=False)["input_ids"])

    def _restore_window(self, window: str) -> str:
        inputs = self.tokenizer(window, return_tensors="pt", max_length=512, truncation=True)
        inputs = self._to_device(inputs)
        outputs = self.model.generate(**inputs, max_length=512)
        return self.tokenizer.decode(outputs[0], skip_special_tokens=True).strip()

    def process(self, text: str) -> str:
        """Phục hồi dấu câu/viết hoa theo TỪNG CỬA SẼ, không cắt cụt văn bản.

        Trước đây hàm này tokenize cả văn bản với `truncation=True, max_length=512` rồi trả về đúng
        phần đã cắt ⇒ mọi biên bản dài hơn ~512 token bị XOÁ phần đuôi mà không có cảnh báo nào.
        """
        if not text or len(text.strip()) == 0:
            return text
        try:
            self.load()
            windows = split_text_for_model(text, self._count_tokens)
            if not windows:
                return text

            restored: List[str] = []
            for window in windows:
                try:
                    piece = self._restore_window(window)
                except Exception as e:  # noqa: BLE001 - một cửa sổ hỏng không được làm mất cả cửa sổ
                    logger.error(f"TourmiiProcessor window error: {e}")
                    piece = ""
                # Cửa sổ nào phục hồi ra rỗng thì GIỮ NGUYÊN cửa sổ đó, tuyệt đối không bỏ đi.
                restored.append(piece if piece else window)

            candidate = " ".join(restored).strip()
            if not keeps_enough_content(text, candidate):
                logger.warning(
                    "TourmiiProcessor: bản phục hồi chỉ còn %d/%d từ, giữ nguyên bản gốc",
                    len(candidate.split()), len(text.split()),
                )
                return text
            return candidate
        except Exception as e:
            logger.error(f"TourmiiProcessor error: {e}")
        return text

    def process_batch(self, texts: List[str]) -> List[str]:
        """Process multiple texts in a single model.generate() call.

        Text is tokenized with padding=True so the whole batch goes through
        one forward pass instead of N sequential generate() calls.
        """
        if not texts:
            return texts
        try:
            self.load()
            valid_idx = [i for i, t in enumerate(texts) if t and t.strip()]
            if not valid_idx:
                return list(texts)
            # Batch một lượt cũng bị cắt ở 512 token như trước, nên đi qua đường có chia cửa sổ.
            # Đánh đổi tốc độ lấy tính đúng: xử lý lô mà mất nội dung thì không dùng được.
            results = list(texts)
            for i in valid_idx:
                results[i] = self.process(texts[i])
            return results
        except Exception as e:
            logger.error(f"TourmiiProcessor batch error: {e}")
            return [self.process(t) for t in texts]


class PostProcessor:
    """Post-processing pipeline supporting multiple models."""

    def __init__(self, model: str = "vibert", hf_token=None, device=None):
        self.model = model
        self.hf_token = hf_token
        self.device = device
        self._processor = None
        self._vfp = None

    def process(self, text: str) -> str:
        logger.info(f"PostProcessor dispatching to model: {self.model}")
        if self.model == "vibert":
            if self._processor is None:
                logger.info("Initializing ViBertCAPUProcessor...")
                self._processor = ViBertCAPUProcessor(hf_token=self.hf_token)
            return self._processor.process(text)
            
        elif self.model == "tourmii":
            if self._processor is None:
                logger.info("Initializing TourmiiProcessor...")
                self._processor = TourmiiProcessor(hf_token=self.hf_token, device=self.device)
            return self._processor.process(text)
                
        logger.warning(f"Unknown postprocess model: {self.model}, returning text unchanged")
        return text

    def process_batch(self, texts: List[str]) -> List[str]:
        """Process many texts at once (single forward pass when supported)."""
        if self.model == "tourmii":
            if self._processor is None:
                logger.info("Initializing TourmiiProcessor...")
                self._processor = TourmiiProcessor(hf_token=self.hf_token, device=self.device)
            return self._processor.process_batch(texts)
        return [self.process(t) for t in texts]


PHONETIC_ALIASES = {
    # Ví dụ mẫu — thay bằng cụm thật của đơn vị khi cấu hình Phrase list trong giao diện.
    "ABC-01": ["a b c 01", "a bê xê không một"],
}

MAX_WINDOW = 5


def _normalize_for_matching(s: str) -> str:
    """Normalize text for fuzzy matching.

    Lowercases, strips Vietnamese tone marks (NFKD + combining-mark removal),
    replaces '-', '_', '/' with a space (so "TA-21" -> "ta 21"), and collapses
    whitespace.
    """
    import unicodedata

    s = re.sub(r'[-_/]', ' ', s)
    s = s.lower()
    s = ''.join(c for c in unicodedata.normalize('NFKD', s)
                if not unicodedata.combining(c))
    s = re.sub(r'\s+', ' ', s).strip()
    return s


def _get_threshold(phrase_token_count: int) -> float:
    """Per-length fuzzy threshold: stricter for short phrases.

    1 token -> 0.98, 2 tokens -> 0.95, >=3 tokens -> 0.92.

    Vì sao siết (đo trên 30 mẫu, 01/10/2026): ngưỡng cũ (0.90/0.87/0.80) làm cụm từ ưu tiên
    LỖ RÒNG — WER 7,84% -> 8,44%, tên riêng khớp 89,2% -> 87,9% (sửa nhầm nhiều hơn sửa đúng).
    Siết lại: WER 7,86%, tên riêng 89,9% (VƯỢT đối chứng), số từ không đổi (không chèn/xoá bừa).
    """
    if phrase_token_count <= 1:
        return 0.98
    if phrase_token_count == 2:
        return 0.95
    return 0.92


def _build_phrase_index(phrases: List[str]) -> Dict[str, List[Tuple[str, str, int]]]:
    """Pre-build first-letter index of normalized phrases.

    Returns dict: first_char -> list of (normalized_phrase, original_phrase,
    token_count). Includes phonetic aliases as extra entries pointing to the
    same canonical phrase.
    """
    index: Dict[str, List[Tuple[str, str, int]]] = {}
    for phrase in phrases:
        if not phrase:
            continue
        norm = _normalize_for_matching(phrase)
        token_count = len(norm.split())
        candidates = [norm] + [
            _normalize_for_matching(a) for a in PHONETIC_ALIASES.get(phrase, [])
        ]
        for cand in candidates:
            if not cand:
                continue
            first = cand[0]
            index.setdefault(first, []).append((cand, phrase, token_count))
    return index


def apply_phrase_list(text: str, phrases: List[str], threshold: float = 0.90) -> str:
    """
    Apply phrase list (lexicon) corrections to transcribed text.

    Replaces misrecognized proper nouns with correct forms using fuzzy matching,
    similar to Azure Speech phrase list but applied post-ASR.

    Lexicon-correction improvements over the original implementation:
      1. Flexible sliding window of 1..5 tokens (not fixed to phrase length), so
         a 1-token phrase like "ABC-01" can match a 3-token ASR span "a b c 01".
      2. Threshold is a per-length function (see _get_threshold), not a single
         fixed documented value; the caller-supplied `threshold` is the floor.
      3. Uses RapidFuzz (fuzz.ratio) when available, falling back to
         difflib.SequenceMatcher otherwise.
      4. Normalization additionally replaces '-', '_', '/' with spaces before
         NFKD tone stripping (so "ABC-01" -> "abc 01").
      5. Phrases are pre-indexed by first character, reducing O(n*m) to O(n*k).
      6. For each window position, all candidate phrases are scored and only the
         best match (>= threshold) is applied, then the window is skipped ahead;
         no immediate replace on first match (removes order dependency).
      7. Threshold scales with phrase length (1 token -> 0.98, 2 -> 0.95, >=3 -> 0.92); ngưỡng
         được SIẾT theo phép đo 30 mẫu ngày 01/10/2026 (xem `_get_threshold`).
      8. PHONETIC_ALIASES map spoken/ASR variants of abbreviations to their
         canonical form (e.g. "a b c không một" -> "ABC-01").

    Args:
        text: Transcribed text
        phrases: List of proper nouns/terms (e.g., ["ABC-01", "Tên đơn vị"])
        threshold: Minimum fuzzy ratio floor (default 0.8); per-length thresholds
            may be stricter.

    Returns:
        Text with corrected proper nouns

    Examples:
        >>> apply_phrase_list("a bê xê không một", ["ABC-01"])
        "ABC-01"
        >>> apply_phrase_list("Nguyễn Văn A", ["Nguyễn Văn An"])
        "Nguyễn Văn An"
    """
    if not text or not phrases:
        return text

    try:
        from rapidfuzz import fuzz as _rf_fuzz
        _ratio = _rf_fuzz.ratio
    except ImportError:
        from difflib import SequenceMatcher
        def _ratio(a: str, b: str) -> float:
            return SequenceMatcher(None, a, b).ratio()

    index = _build_phrase_index(phrases)
    if not index:
        return text

    words = text.split()
    result = []
    i = 0

    while i < len(words):
        best_score_overall = -1.0
        best_phrase_overall = None
        best_length_overall = 0

        for length in range(1, min(MAX_WINDOW, len(words) - i) + 1):
            window = ' '.join(words[i:i + length])
            norm_window = _normalize_for_matching(window)
            if not norm_window:
                continue

            first = norm_window[0]
            candidates = index.get(first, [])

            for norm_phrase, original_phrase, token_count in candidates:
                score = _ratio(norm_window, norm_phrase)
                # RapidFuzz trả thang 0..100, difflib lại trả 0..1 — ngưỡng ở đây
                # (_get_threshold) là thang 0..1. Thiếu bước quy đổi này thì MỌI cửa sổ
                # đều "đạt ngưỡng" khi có rapidfuzz và cụm từ ưu tiên sẽ thay bừa cả câu
                # (đo được: WER 7,84% -> 134,58% ngày 01/10/2026).
                if score > 1.0:
                    score /= 100.0
                if score > best_score_overall:
                    best_score_overall = score
                    best_phrase_overall = original_phrase
                    best_length_overall = length

        if best_phrase_overall is not None:
            ptok = len(_normalize_for_matching(best_phrase_overall).split())
            if best_score_overall >= max(threshold, _get_threshold(ptok)):
                result.append(best_phrase_overall)
                i += best_length_overall
                continue

        result.append(words[i])
        i += 1

    return ' '.join(result)


def postprocess_text(
    text: str,
    apply_standardization: bool = True,
    apply_hotfix: bool = True,
    apply_numbers: bool = False,
    apply_fuzzy: bool = True,
    hotfix_config: Optional[Dict] = None,
    phrase_list: Optional[List[str]] = None,
) -> str:
    """
    Complete text post-processing pipeline

    Args:
        text: Raw ASR output
        apply_standardization: Capitalize after punctuation
        apply_hotfix: Apply regex pattern substitutions
        apply_numbers: Standardize Vietnamese numbers
        apply_fuzzy: Apply Vietnamese phonetic fuzzy matching
        hotfix_config: Optional dict with hotfix patterns or path to JSON
        phrase_list: Optional list of proper nouns/terms for correction

    Returns:
        Processed text
    """
    if not text:
        return text

    # Step 0: Fuzzy phonetic matching (Vietnamese)
    if apply_fuzzy:
        text = fuzzy_match_phonetic(text)

    # Step 1: Fix punctuation issues
    text = apply_punctuation_hotfix(text)

    # Step 2: Apply hotfix patterns
    if apply_hotfix:
        if isinstance(hotfix_config, dict):
            hotfixer = PatternHotfix()
            hotfixer.patterns = hotfix_config.get('patterns', hotfixer.patterns)
            hotfixer.strip_phrases = hotfix_config.get('strip_phrases', hotfixer.strip_phrases)
        elif isinstance(hotfix_config, str):
            hotfixer = PatternHotfix(hotfix_config)
        else:
            hotfixer = PatternHotfix()
        text = hotfixer.apply(text)

    # Step 3: Apply phrase list corrections
    if phrase_list:
        text = apply_phrase_list(text, phrase_list)

    # Step 4: Standardize numbers (Vietnamese)
    if apply_numbers:
        text = standardize_vietnamese_numbers(text)

    # Step 5: Final standardization (capitalization)
    if apply_standardization:
        text = standardize_text(text)
        text = restore_basic_sentence_punctuation(text)

    return text
