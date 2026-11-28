"""
Streaming Configuration - Comprehensive configuration for real-time transcription

Consolidates all configuration parameters with validation and presets.
"""

from dataclasses import dataclass, field, asdict
from typing import Optional, Dict, Any, List
import os
import json
import logging

logger = logging.getLogger(__name__)


@dataclass
class StreamingConfig:
    """
    Complete configuration for streaming transcription.
    
    Organized by component for clarity.
    """
    
    sample_rate: int = 16000
    amplify_factor: float = 0.9
    
    min_chunk_size: float = 3.5
    max_chunk_size: float = 30.0
    target_chunk_size: float = 8.0
    chunk_overlap: float = 1.0
    
    vad_threshold: float = 0.25
    vad_check_interval: float = 0.5
    silence_threshold: float = 0.8
    
    buffer_max_duration: float = 30.0  # >= max_chunk_size
    buffer_trim_strategy: str = "time"
    
    confidence_threshold: float = 0.95
    commit_latency_target: float = 0.3
    force_commit_timeout: float = 5.0
    context_window: int = 10
    
    dedup_min_ngram: int = 5
    dedup_max_ngram: int = 15
    
    enable_diarization: bool = False
    diarization_interval: float = 8.0
    diarization_min_audio: float = 6.0
    diarization_overlap: float = 4.0
    max_speakers: int = 10
    
    process_interval: float = 0.5
    max_concurrent_sessions: int = 100
    gpu_batch_size: int = 1
    memory_limit_mb: int = 500

    # Azure-like post-stream refinement: periodic batch re-transcribe of recent
    # audio in parallel. Intermediate realtime text stays unchanged; only the
    # final committed text may be patched if the refined transcript diverges.
    enable_post_refinement: bool = True
    refinement_interval_s: float = 15.0
    refinement_min_buffer_s: float = 15.0
    refinement_window_s: float = 25.0

    language: str = "vi"
    punctuation: bool = True

    config_name: str = "default"

    phrase_list: List[str] = field(default_factory=list)
    
    def __post_init__(self):
        """Validate configuration after initialization"""
        self.validate()
    
    def validate(self):
        """Validate configuration parameters."""
        errors = []
        
        if self.sample_rate not in [8000, 16000, 22050, 44100, 48000]:
            errors.append(f"Invalid sample_rate: {self.sample_rate}")
        
        if not 0.0 <= self.amplify_factor <= 2.0:
            errors.append(f"amplify_factor must be 0.0-2.0, got {self.amplify_factor}")
        
        if self.min_chunk_size <= 0:
            errors.append(f"min_chunk_size must be > 0, got {self.min_chunk_size}")
        
        if self.max_chunk_size <= self.min_chunk_size:
            errors.append(f"max_chunk_size must be > min_chunk_size")
        
        if self.chunk_overlap >= self.min_chunk_size:
            errors.append(f"chunk_overlap must be < min_chunk_size")
        
        if not 0.0 <= self.vad_threshold <= 1.0:
            errors.append(f"vad_threshold must be 0.0-1.0, got {self.vad_threshold}")
        
        if self.vad_check_interval <= 0:
            errors.append(f"vad_check_interval must be > 0")
        
        if self.buffer_max_duration < self.max_chunk_size:
            errors.append(f"buffer_max_duration should be >= max_chunk_size")
        
        if self.buffer_trim_strategy not in ["time", "tokens"]:
            errors.append(f"Invalid buffer_trim_strategy: {self.buffer_trim_strategy}")
        
        if not 0.0 <= self.confidence_threshold <= 1.0:
            errors.append(f"confidence_threshold must be 0.0-1.0")
        
        if self.dedup_min_ngram < 1:
            errors.append(f"dedup_min_ngram must be >= 1")
        
        if self.dedup_max_ngram < self.dedup_min_ngram:
            errors.append(f"dedup_max_ngram must be >= dedup_min_ngram")
        
        if self.max_concurrent_sessions < 1:
            errors.append(f"max_concurrent_sessions must be >= 1")
        
        if self.memory_limit_mb < 100:
            errors.append(f"memory_limit_mb should be >= 100")
        
        if errors:
            raise ValueError(f"Configuration validation failed:\n" + "\n".join(errors))
        
        logger.debug(f"Configuration validated: {self.config_name}")
    
    def to_dict(self) -> Dict[str, Any]:
        """Convert configuration to dictionary"""
        return asdict(self)
    
    def to_json(self) -> str:
        """Convert configuration to JSON string"""
        return json.dumps(self.to_dict(), indent=2)
    
    @classmethod
    def from_dict(cls, data: Dict[str, Any]) -> 'StreamingConfig':
        """Create configuration from dictionary"""
        return cls(**data)
    
    @classmethod
    def from_json(cls, json_str: str) -> 'StreamingConfig':
        """Create configuration from JSON string"""
        data = json.loads(json_str)
        return cls.from_dict(data)
    
    @classmethod
    def from_file(cls, filepath: str) -> 'StreamingConfig':
        """Load configuration from JSON file"""
        with open(filepath, 'r') as f:
            return cls.from_json(f.read())
    
    def save_to_file(self, filepath: str):
        """Save configuration to JSON file"""
        with open(filepath, 'w') as f:
            f.write(self.to_json())
        logger.info(f"Configuration saved to {filepath}")
    
    @classmethod
    def from_env(cls) -> 'StreamingConfig':
        """Create configuration from environment variables."""
        config = cls()
        
        env_mapping = {
            'STREAMING_SAMPLE_RATE': ('sample_rate', int),
            'STREAMING_AMPLIFY_FACTOR': ('amplify_factor', float),
            'STREAMING_MIN_CHUNK_SIZE': ('min_chunk_size', float),
            'STREAMING_MAX_CHUNK_SIZE': ('max_chunk_size', float),
            'STREAMING_VAD_THRESHOLD': ('vad_threshold', float),
            'STREAMING_CONFIDENCE_THRESHOLD': ('confidence_threshold', float),
            'STREAMING_ENABLE_DIARIZATION': ('enable_diarization', lambda x: x.lower() == 'true'),
            'STREAMING_MAX_CONCURRENT_SESSIONS': ('max_concurrent_sessions', int),
            'STREAMING_LANGUAGE': ('language', str),
        }
        
        for env_var, (field_name, converter) in env_mapping.items():
            value = os.environ.get(env_var)
            if value is not None:
                try:
                    setattr(config, field_name, converter(value))
                    logger.debug(f"Loaded {field_name} from env: {value}")
                except Exception as e:
                    logger.warning(f"Failed to parse {env_var}: {e}")
        
        return config
    
    def clone(self, **overrides) -> 'StreamingConfig':
        """Create a copy of this configuration with overrides."""
        data = self.to_dict()
        data.update(overrides)
        return StreamingConfig.from_dict(data)


def get_low_latency_config() -> StreamingConfig:
    """Low latency configuration."""
    return StreamingConfig(
        config_name="low_latency",
        min_chunk_size=1.5,
        max_chunk_size=5.0,
        target_chunk_size=3.0,
        chunk_overlap=0.5,
        vad_threshold=0.2,
        vad_check_interval=0.3,
        silence_threshold=0.5,
        confidence_threshold=0.85,
        commit_latency_target=0.2,
        force_commit_timeout=2.0,
        process_interval=0.3,
        enable_diarization=False
    )


def get_high_quality_config() -> StreamingConfig:
    """High quality configuration."""
    return StreamingConfig(
        config_name="high_quality",
        min_chunk_size=3.0,
        max_chunk_size=25.0,
        target_chunk_size=10.0,
        chunk_overlap=2.0,
        vad_threshold=0.3,
        vad_check_interval=0.5,
        silence_threshold=1.0,
        confidence_threshold=0.98,
        commit_latency_target=0.5,
        force_commit_timeout=8.0,
        enable_diarization=True,
        diarization_interval=6.0,
        buffer_max_duration=30.0,
        enable_post_refinement=True
    )


def get_balanced_config() -> StreamingConfig:
    """Balanced configuration (default)."""
    return StreamingConfig(config_name="balanced")


def get_config_preset(preset_name: str) -> StreamingConfig:
    """Get configuration preset by name."""
    presets = {
        'low_latency': get_low_latency_config,
        'high_quality': get_high_quality_config,
        'balanced': get_balanced_config,
        'default': get_balanced_config
    }
    
    if preset_name not in presets:
        raise ValueError(f"Unknown preset: {preset_name}. Available: {list(presets.keys())}")
    
    return presets[preset_name]()


def compare_configs(config1: StreamingConfig, config2: StreamingConfig) -> Dict[str, Any]:
    """Compare two configurations and return differences."""
    dict1 = config1.to_dict()
    dict2 = config2.to_dict()
    
    differences = {}
    
    for key in dict1:
        if dict1[key] != dict2[key]:
            differences[key] = {
                'config1': dict1[key],
                'config2': dict2[key]
            }
    
    return differences