"""Logger utilities"""

import glob
import json
import logging
import os
import sys
from datetime import datetime
from logging.handlers import RotatingFileHandler, TimedRotatingFileHandler
from typing import Any, Dict

# Logs directory
BASE_DIR = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
LOG_DIR = os.path.join(BASE_DIR, "logs")
if not os.path.exists(LOG_DIR):
    os.makedirs(LOG_DIR)

MAX_BYTES = 10_000_000  # 10MB


def log_json(data: Dict[str, Any]):
    """Ghi log dạng JSON vào file theo ngày"""
    filename = datetime.now().strftime("server_%Y-%m-%d.jsonl")
    filepath = os.path.join(LOG_DIR, filename)

    entry = {"timestamp": datetime.now().isoformat(), **data}

    with open(filepath, "a", encoding="utf-8") as f:
        f.write(json.dumps(entry) + "\n")


def cleanup_old_logs(days: int = 7):
    """Xóa các file log cũ hơn số ngày quy định"""
    import glob

    pattern = os.path.join(LOG_DIR, "server_*.jsonl")
    for filepath in glob.glob(pattern):
        file_mtime = datetime.fromtimestamp(os.path.getmtime(filepath))
        if (datetime.now() - file_mtime).days > days:
            os.remove(filepath)
            print(f"Deleted old log file: {os.path.basename(filepath)}")


def _get_logger(name: str, level: int):
    logger = logging.getLogger(name)
    logger.setLevel(level)
    logger.propagate = False
    return logger


console_logger = _get_logger("cohere_console", logging.INFO)
file_logger = _get_logger("cohere_file", logging.DEBUG)


def setup_loggers(level: int = logging.INFO):
    """Setup logging with console and file handlers"""
    console_logger.setLevel(level)
    file_logger.setLevel(level)

    if not console_logger.handlers:
        ch = logging.StreamHandler(sys.stderr)
        ch.setLevel(level)
        console_logger.addHandler(ch)

    if not file_logger.handlers:
        log_path = os.path.join(LOG_DIR, "cohere_transcribe.log")
        fh = RotatingFileHandler(log_path, maxBytes=MAX_BYTES)
        fh.setLevel(logging.DEBUG)
        file_logger.addHandler(fh)


def log_message(message: str, level: int = logging.INFO):
    """Log message with timestamp and level"""
    timestamp = datetime.now().strftime("%Y-%m-%d %H:%M:%S")
    level_name = logging.getLevelName(level)
    formatted = f"[{timestamp}] [{level_name}] {message}"

    console_logger.log(level, formatted)
    file_logger.log(level, formatted)


def get_logger(name: str) -> logging.Logger:
    """Get logger for module"""
    return logging.getLogger(name)
