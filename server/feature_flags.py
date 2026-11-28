"""
Feature Flag System - Safe rollout with instant rollback

Enables gradual rollout of new features with:
- Boolean flags (on/off)
- Percentage rollout (0-100%)
- Runtime configuration
- Environment variable support
- Admin API
"""

import hashlib
import json
import logging
import os
import threading
from dataclasses import asdict, dataclass, field
from enum import Enum
from typing import Any, Dict, Optional

logger = logging.getLogger(__name__)


class FlagStatus(Enum):
    """Feature flag status"""

    DISABLED = "disabled"
    ENABLED = "enabled"
    PERCENTAGE = "percentage"


@dataclass
class FeatureFlag:
    """Feature flag configuration"""

    name: str
    enabled: bool = False
    percentage: int = 0
    description: str = ""
    created_at: float = 0.0
    updated_at: float = 0.0

    @property
    def status(self) -> FlagStatus:
        """Get flag status"""
        if not self.enabled:
            return FlagStatus.DISABLED
        elif self.percentage == 100:
            return FlagStatus.ENABLED
        else:
            return FlagStatus.PERCENTAGE

    def to_dict(self) -> Dict[str, Any]:
        """Convert to dictionary"""
        return {
            "name": self.name,
            "enabled": self.enabled,
            "percentage": self.percentage,
            "status": self.status.value,
            "description": self.description,
            "created_at": self.created_at,
            "updated_at": self.updated_at,
        }


class FeatureFlagManager:
    """
    Feature flag manager with percentage rollout.

    Features:
    - Boolean flags (on/off)
    - Percentage-based rollout (gradual)
    - Consistent hashing (same user always gets same result)
    - Runtime updates (no restart needed)
    - Persistence (save/load from file)
    """

    def __init__(self, config_file: Optional[str] = None):
        """
        Initialize feature flag manager.

        Args:
            config_file: Optional path to config file
        """
        self.config_file = config_file
        self.flags: Dict[str, FeatureFlag] = {}
        self.lock = threading.RLock()

        self._init_default_flags()

        if config_file and os.path.exists(config_file):
            self.load_from_file(config_file)

        self._load_from_env()

        logger.info(f"FeatureFlagManager initialized with {len(self.flags)} flags")

    def _init_default_flags(self):
        """Initialize default feature flags"""
        import time

        default_flags = [
            FeatureFlag(
                name="use_new_realtime",
                enabled=True,
                percentage=100,
                description="Use new real-time transcription engine (Sprint 2)",
                created_at=time.time(),
            ),
            FeatureFlag(
                name="enable_backpressure",
                enabled=True,
                percentage=100,
                description="Enable WebSocket backpressure control",
                created_at=time.time(),
            ),
            FeatureFlag(
                name="enable_diarization",
                enabled=True,
                percentage=100,
                description="Enable speaker diarization",
                created_at=time.time(),
            ),
            FeatureFlag(
                name="enable_metrics",
                enabled=True,
                percentage=100,
                description="Enable metrics collection",
                created_at=time.time(),
            ),
            FeatureFlag(
                name="enable_streaming_dedup",
                enabled=True,
                percentage=100,
                description="Enable streaming deduplication",
                created_at=time.time(),
            ),
        ]

        for flag in default_flags:
            self.flags[flag.name] = flag

    def _load_from_env(self):
        """Load flag overrides from environment variables"""
        for flag_name in self.flags.keys():
            env_var = f"FEATURE_{flag_name.upper()}"
            env_value = os.environ.get(env_var)

            if env_value is not None:
                if env_value.lower() in ("true", "1", "yes", "on"):
                    self.enable(flag_name)
                    logger.info(f"Flag '{flag_name}' enabled from env: {env_var}")
                elif env_value.lower() in ("false", "0", "no", "off"):
                    self.disable(flag_name)
                    logger.info(f"Flag '{flag_name}' disabled from env: {env_var}")

            env_var_pct = f"FEATURE_{flag_name.upper()}_PERCENTAGE"
            env_value_pct = os.environ.get(env_var_pct)

            if env_value_pct is not None:
                try:
                    percentage = int(env_value_pct)
                    self.set_percentage(flag_name, percentage)
                    logger.info(
                        f"Flag '{flag_name}' percentage set from env: {percentage}%"
                    )
                except ValueError:
                    logger.warning(
                        f"Invalid percentage value in {env_var_pct}: {env_value_pct}"
                    )

    def is_enabled(self, flag_name: str, context: Optional[str] = None) -> bool:
        """
        Check if feature flag is enabled.

        Args:
            flag_name: Name of the flag
            context: Optional context (e.g., user_id, session_id) for percentage rollout

        Returns:
            True if enabled, False otherwise
        """
        with self.lock:
            if flag_name not in self.flags:
                logger.warning(f"Unknown flag: {flag_name}, defaulting to False")
                return False

            flag = self.flags[flag_name]

            if not flag.enabled:
                return False

            if flag.percentage == 100:
                return True

            if flag.percentage == 0:
                return False

            if context:
                return self._check_percentage(context, flag.percentage)
            else:
                return self._check_percentage(flag_name, flag.percentage)

    def _check_percentage(self, context: str, percentage: int) -> bool:
        """Check if context falls within percentage"""
        hash_value = int(hashlib.md5(context.encode()).hexdigest(), 16)
        bucket = hash_value % 100

        return bucket < percentage

    def enable(self, flag_name: str):
        """Enable feature flag (100%)"""
        with self.lock:
            if flag_name in self.flags:
                import time

                self.flags[flag_name].enabled = True
                self.flags[flag_name].percentage = 100
                self.flags[flag_name].updated_at = time.time()
                logger.info(f"Flag enabled: {flag_name}")
            else:
                logger.warning(f"Cannot enable unknown flag: {flag_name}")

    def disable(self, flag_name: str):
        """Disable feature flag"""
        with self.lock:
            if flag_name in self.flags:
                import time

                self.flags[flag_name].enabled = False
                self.flags[flag_name].percentage = 0
                self.flags[flag_name].updated_at = time.time()
                logger.info(f"Flag disabled: {flag_name}")
            else:
                logger.warning(f"Cannot disable unknown flag: {flag_name}")

    def set_percentage(self, flag_name: str, percentage: int):
        """Set percentage rollout for flag"""
        if not 0 <= percentage <= 100:
            raise ValueError(f"Percentage must be 0-100, got {percentage}")

        with self.lock:
            if flag_name in self.flags:
                import time

                self.flags[flag_name].enabled = True
                self.flags[flag_name].percentage = percentage
                self.flags[flag_name].updated_at = time.time()
                logger.info(f"Flag percentage set: {flag_name} = {percentage}%")
            else:
                logger.warning(f"Cannot set percentage for unknown flag: {flag_name}")

    def get_flag(self, flag_name: str) -> Optional[FeatureFlag]:
        """Get feature flag"""
        with self.lock:
            return self.flags.get(flag_name)

    def get_all_flags(self) -> Dict[str, Dict[str, Any]]:
        """Get all feature flags"""
        with self.lock:
            return {name: flag.to_dict() for name, flag in self.flags.items()}

    def save_to_file(self, filepath: Optional[str] = None):
        """Save flags to JSON file"""
        filepath = filepath or self.config_file

        if not filepath:
            logger.warning("No filepath provided for saving flags")
            return

        with self.lock:
            data = {"flags": {name: asdict(flag) for name, flag in self.flags.items()}}

            with open(filepath, "w") as f:
                json.dump(data, f, indent=2)

            logger.info(f"Flags saved to {filepath}")

    def load_from_file(self, filepath: str):
        """Load flags from JSON file"""
        try:
            with open(filepath, "r") as f:
                data = json.load(f)

            with self.lock:
                for name, flag_data in data.get("flags", {}).items():
                    self.flags[name] = FeatureFlag(**flag_data)

            logger.info(f"Flags loaded from {filepath}")

        except Exception as e:
            logger.error(f"Failed to load flags from {filepath}: {e}")

    def get_stats(self) -> Dict[str, Any]:
        """Get feature flag statistics"""
        with self.lock:
            enabled_count = sum(1 for f in self.flags.values() if f.enabled)
            percentage_count = sum(
                1 for f in self.flags.values() if f.status == FlagStatus.PERCENTAGE
            )

            return {
                "total_flags": len(self.flags),
                "enabled_count": enabled_count,
                "disabled_count": len(self.flags) - enabled_count,
                "percentage_rollout_count": percentage_count,
            }


_feature_flag_manager: Optional[FeatureFlagManager] = None


def get_feature_flag_manager() -> FeatureFlagManager:
    """Get global FeatureFlagManager instance"""
    global _feature_flag_manager
    if _feature_flag_manager is None:
        config_file = os.environ.get(
            "FEATURE_FLAGS_CONFIG", "config/feature_flags.json"
        )
        _feature_flag_manager = FeatureFlagManager(config_file)
    return _feature_flag_manager


def set_feature_flag_manager(manager: FeatureFlagManager):
    """Set global FeatureFlagManager instance"""
    global _feature_flag_manager
    _feature_flag_manager = manager


def is_feature_enabled(flag_name: str, context: Optional[str] = None) -> bool:
    """Convenience function to check if feature is enabled"""
    return get_feature_flag_manager().is_enabled(flag_name, context)
