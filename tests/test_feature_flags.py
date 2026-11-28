"""
Unit tests for Feature Flag System
"""

import sys
import os
import asyncio
import tempfile

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from unittest.mock import Mock
import threading


class FlagStatus:
    DISABLED = "disabled"
    ENABLED = "enabled"
    PERCENTAGE = "percentage"


class FeatureFlag:
    def __init__(self, name, enabled=False, percentage=0, description="", created_at=0.0, updated_at=0.0):
        self.name = name
        self.enabled = enabled
        self.percentage = percentage
        self.description = description
        self.created_at = created_at
        self.updated_at = updated_at
    
    @property
    def status(self):
        if not self.enabled:
            return FlagStatus.DISABLED
        elif self.percentage == 100:
            return FlagStatus.ENABLED
        else:
            return FlagStatus.PERCENTAGE
    
    def to_dict(self):
        return {
            'name': self.name,
            'enabled': self.enabled,
            'percentage': self.percentage,
            'status': self.status,
            'description': self.description,
            'created_at': self.created_at,
            'updated_at': self.updated_at
        }


class FeatureFlagManager:
    def __init__(self, config_file=None):
        import hashlib
        
        self.config_file = config_file
        self.flags = {}
        self.lock = threading.RLock()
        
        self._init_default_flags()
        
        if config_file and os.path.exists(config_file):
            self._load_from_file(config_file)
        
        self._load_from_env()
        
        print(f"FeatureFlagManager initialized with {len(self.flags)} flags")
    
    def _init_default_flags(self):
        import time
        
        default_flags = [
            FeatureFlag("use_new_realtime", False, 0, "Use new real-time transcription engine", time.time()),
            FeatureFlag("enable_backpressure", True, 100, "Enable WebSocket backpressure control", time.time()),
            FeatureFlag("enable_diarization", True, 100, "Enable speaker diarization", time.time()),
            FeatureFlag("enable_metrics", True, 100, "Enable metrics collection", time.time()),
            FeatureFlag("enable_streaming_dedup", False, 0, "Enable streaming deduplication", time.time())
        ]
        
        for flag in default_flags:
            self.flags[flag.name] = flag
    
    def _load_from_env(self):
        import os
        
        for flag_name in self.flags.keys():
            env_var = f"FEATURE_{flag_name.upper()}"
            env_value = os.environ.get(env_var)
            
            if env_value is not None:
                if env_value.lower() in ('true', '1', 'yes', 'on'):
                    self.enable(flag_name)
                elif env_value.lower() in ('false', '0', 'no', 'off'):
                    self.disable(flag_name)
            
            env_var_pct = f"FEATURE_{flag_name.upper()}_PERCENTAGE"
            env_value_pct = os.environ.get(env_var_pct)
            
            if env_value_pct is not None:
                try:
                    percentage = int(env_value_pct)
                    self.set_percentage(flag_name, percentage)
                except ValueError:
                    pass
    
    def is_enabled(self, flag_name, context=None):
        import hashlib
        
        with self.lock:
            if flag_name not in self.flags:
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
    
    def _check_percentage(self, context, percentage):
        import hashlib
        hash_value = int(hashlib.md5(context.encode()).hexdigest(), 16)
        bucket = hash_value % 100
        return bucket < percentage
    
    def enable(self, flag_name):
        import time
        with self.lock:
            if flag_name in self.flags:
                self.flags[flag_name].enabled = True
                self.flags[flag_name].percentage = 100
                self.flags[flag_name].updated_at = time.time()
    
    def disable(self, flag_name):
        import time
        with self.lock:
            if flag_name in self.flags:
                self.flags[flag_name].enabled = False
                self.flags[flag_name].percentage = 0
                self.flags[flag_name].updated_at = time.time()
    
    def set_percentage(self, flag_name, percentage):
        if not 0 <= percentage <= 100:
            raise ValueError(f"Percentage must be 0-100, got {percentage}")
        
        import time
        with self.lock:
            if flag_name in self.flags:
                self.flags[flag_name].enabled = True
                self.flags[flag_name].percentage = percentage
                self.flags[flag_name].updated_at = time.time()
    
    def get_flag(self, flag_name):
        with self.lock:
            return self.flags.get(flag_name)
    
    def get_all_flags(self):
        with self.lock:
            return {name: flag.to_dict() for name, flag in self.flags.items()}
    
    def save_to_file(self, filepath=None):
        filepath = filepath or self.config_file
        if not filepath:
            return
        
        with self.lock:
            data = {'flags': {name: {
                'name': flag.name,
                'enabled': flag.enabled,
                'percentage': flag.percentage,
                'description': flag.description,
                'created_at': flag.created_at,
                'updated_at': flag.updated_at
            } for name, flag in self.flags.items()}}
            
            import json
            with open(filepath, 'w') as f:
                json.dump(data, f, indent=2)
    
    def _load_from_file(self, filepath):
        import json
        try:
            with open(filepath, 'r') as f:
                data = json.load(f)
            
            with self.lock:
                for name, flag_data in data.get('flags', {}).items():
                    self.flags[name] = FeatureFlag(**flag_data)
        except Exception as e:
            print(f"Failed to load flags: {e}")
    
    def get_stats(self):
        with self.lock:
            enabled_count = sum(1 for f in self.flags.values() if f.enabled)
            percentage_count = sum(1 for f in self.flags.values() if f.status == FlagStatus.PERCENTAGE)
            
            return {
                'total_flags': len(self.flags),
                'enabled_count': enabled_count,
                'disabled_count': len(self.flags) - enabled_count,
                'percentage_rollout_count': percentage_count
            }


_feature_flag_manager = None


def get_feature_flag_manager():
    global _feature_flag_manager
    if _feature_flag_manager is None:
        _feature_flag_manager = FeatureFlagManager()
    return _feature_flag_manager


def set_feature_flag_manager(manager):
    global _feature_flag_manager
    _feature_flag_manager = manager


def is_feature_enabled(flag_name, context=None):
    return get_feature_flag_manager().is_enabled(flag_name, context)


# === Tests ===

def test_feature_flag_creation():
    print("Testing FeatureFlag creation...")
    flag = FeatureFlag(
        name="test_flag",
        enabled=True,
        percentage=50,
        description="Test flag"
    )
    
    assert flag.name == "test_flag"
    assert flag.enabled == True
    assert flag.percentage == 50
    assert flag.status == FlagStatus.PERCENTAGE
    print("  [OK] test_feature_flag_creation")


def test_feature_flag_status():
    print("Testing FeatureFlag status property...")
    
    flag = FeatureFlag(name="test", enabled=False, percentage=0)
    assert flag.status == FlagStatus.DISABLED
    
    flag = FeatureFlag(name="test", enabled=True, percentage=100)
    assert flag.status == FlagStatus.ENABLED
    
    flag = FeatureFlag(name="test", enabled=True, percentage=50)
    assert flag.status == FlagStatus.PERCENTAGE
    
    print("  [OK] test_feature_flag_status")


def test_feature_flag_manager_initialization():
    print("Testing FeatureFlagManager initialization...")
    manager = FeatureFlagManager()
    
    assert len(manager.flags) > 0
    assert "use_new_realtime" in manager.flags
    assert "enable_backpressure" in manager.flags
    
    print("  [OK] test_feature_flag_manager_initialization")


def test_is_enabled_disabled_flag():
    print("Testing disabled flag check...")
    manager = FeatureFlagManager()
    manager.disable("use_new_realtime")
    
    assert manager.is_enabled("use_new_realtime") == False
    
    print("  [OK] test_is_enabled_disabled_flag")


def test_is_enabled_enabled_flag():
    print("Testing enabled flag check...")
    manager = FeatureFlagManager()
    manager.enable("use_new_realtime")
    
    assert manager.is_enabled("use_new_realtime") == True
    
    print("  [OK] test_is_enabled_enabled_flag")


def test_is_enabled_unknown_flag():
    print("Testing unknown flag check...")
    manager = FeatureFlagManager()
    
    assert manager.is_enabled("unknown_flag") == False
    
    print("  [OK] test_is_enabled_unknown_flag")


def test_percentage_rollout_consistency():
    print("Testing percentage rollout consistency...")
    manager = FeatureFlagManager()
    manager.set_percentage("use_new_realtime", 50)
    
    context = "user-123"
    result1 = manager.is_enabled("use_new_realtime", context)
    result2 = manager.is_enabled("use_new_realtime", context)
    result3 = manager.is_enabled("use_new_realtime", context)
    
    assert result1 == result2 == result3
    
    print("  [OK] test_percentage_rollout_consistency")


def test_percentage_rollout_distribution():
    print("Testing percentage rollout distribution...")
    manager = FeatureFlagManager()
    manager.set_percentage("use_new_realtime", 50)
    
    enabled_count = 0
    total_count = 1000
    
    for i in range(total_count):
        context = f"user-{i}"
        if manager.is_enabled("use_new_realtime", context):
            enabled_count += 1
    
    percentage = (enabled_count / total_count) * 100
    assert 40 <= percentage <= 60
    
    print("  [OK] test_percentage_rollout_distribution")


def test_enable_flag():
    print("Testing enable flag...")
    manager = FeatureFlagManager()
    
    manager.disable("use_new_realtime")
    assert manager.is_enabled("use_new_realtime") == False
    
    manager.enable("use_new_realtime")
    assert manager.is_enabled("use_new_realtime") == True
    assert manager.flags["use_new_realtime"].percentage == 100
    
    print("  [OK] test_enable_flag")


def test_disable_flag():
    print("Testing disable flag...")
    manager = FeatureFlagManager()
    
    manager.enable("use_new_realtime")
    assert manager.is_enabled("use_new_realtime") == True
    
    manager.disable("use_new_realtime")
    assert manager.is_enabled("use_new_realtime") == False
    assert manager.flags["use_new_realtime"].percentage == 0
    
    print("  [OK] test_disable_flag")


def test_set_percentage():
    print("Testing set_percentage...")
    manager = FeatureFlagManager()
    
    manager.set_percentage("use_new_realtime", 75)
    
    flag = manager.get_flag("use_new_realtime")
    assert flag.enabled == True
    assert flag.percentage == 75
    
    print("  [OK] test_set_percentage")


def test_set_percentage_invalid():
    print("Testing invalid percentage...")
    manager = FeatureFlagManager()
    
    try:
        manager.set_percentage("use_new_realtime", 150)
        assert False, "Should have raised"
    except ValueError as e:
        assert "0-100" in str(e)
    
    try:
        manager.set_percentage("use_new_realtime", -10)
        assert False, "Should have raised"
    except ValueError as e:
        assert "0-100" in str(e)
    
    print("  [OK] test_set_percentage_invalid")


def test_get_flag():
    print("Testing get_flag...")
    manager = FeatureFlagManager()
    
    flag = manager.get_flag("use_new_realtime")
    
    assert flag is not None
    assert flag.name == "use_new_realtime"
    
    print("  [OK] test_get_flag")


def test_get_all_flags():
    print("Testing get_all_flags...")
    manager = FeatureFlagManager()
    
    all_flags = manager.get_all_flags()
    
    assert isinstance(all_flags, dict)
    assert len(all_flags) > 0
    assert "use_new_realtime" in all_flags
    
    print("  [OK] test_get_all_flags")


def test_save_and_load_file():
    print("Testing save and load file...")
    import tempfile
    import os
    
    with tempfile.NamedTemporaryFile(mode='w', suffix='.json', delete=False) as f:
        filepath = f.name
    
    try:
        manager1 = FeatureFlagManager()
        manager1.set_percentage("use_new_realtime", 75)
        manager1.enable("enable_diarization")
        
        manager1.save_to_file(filepath)
        
        manager2 = FeatureFlagManager(config_file=filepath)
        
        flag1 = manager2.get_flag("use_new_realtime")
        assert flag1.percentage == 75
        
        flag2 = manager2.get_flag("enable_diarization")
        assert flag2.enabled == True
        
    finally:
        os.unlink(filepath)
    
    print("  [OK] test_save_and_load_file")


def test_load_from_env():
    print("Testing load from environment...")
    import os
    
    os.environ['FEATURE_USE_NEW_REALTIME'] = 'true'
    os.environ['FEATURE_ENABLE_DIARIZATION_PERCENTAGE'] = '50'
    
    try:
        manager = FeatureFlagManager()
        
        assert manager.is_enabled("use_new_realtime") == True
        
        flag = manager.get_flag("enable_diarization")
        assert flag.percentage == 50
        
    finally:
        del os.environ['FEATURE_USE_NEW_REALTIME']
        del os.environ['FEATURE_ENABLE_DIARIZATION_PERCENTAGE']
    
    print("  [OK] test_load_from_env")


def test_get_stats():
    print("Testing get_stats...")
    manager = FeatureFlagManager()
    
    manager.enable("use_new_realtime")
    manager.disable("enable_diarization")
    manager.set_percentage("enable_metrics", 50)
    
    stats = manager.get_stats()
    
    assert 'total_flags' in stats
    assert 'enabled_count' in stats
    assert 'disabled_count' in stats
    assert 'percentage_rollout_count' in stats
    
    print("  [OK] test_get_stats")


def test_convenience_function():
    print("Testing convenience function...")
    
    manager = FeatureFlagManager()
    manager.enable("use_new_realtime")
    set_feature_flag_manager(manager)
    
    assert is_feature_enabled("use_new_realtime") == True
    assert is_feature_enabled("unknown_flag") == False
    
    print("  [OK] test_convenience_function")


def main():
    print("=" * 60)
    print("Feature Flag System Tests")
    print("=" * 60)
    
    test_feature_flag_creation()
    test_feature_flag_status()
    test_feature_flag_manager_initialization()
    test_is_enabled_disabled_flag()
    test_is_enabled_enabled_flag()
    test_is_enabled_unknown_flag()
    test_percentage_rollout_consistency()
    test_percentage_rollout_distribution()
    test_enable_flag()
    test_disable_flag()
    test_set_percentage()
    test_set_percentage_invalid()
    test_get_flag()
    test_get_all_flags()
    test_save_and_load_file()
    test_load_from_env()
    test_get_stats()
    test_convenience_function()
    
    print("=" * 60)
    print("All tests passed!")
    print("=" * 60)


if __name__ == "__main__":
    main()