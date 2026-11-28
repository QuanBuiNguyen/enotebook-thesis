"""
Simple test runner for StreamingConfig

Usage: python tests/test_streaming_config.py
"""

import sys
import os
import json
import tempfile

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from cohere_asr.streaming_config import (
    StreamingConfig,
    get_low_latency_config,
    get_high_quality_config,
    get_balanced_config,
    get_config_preset,
    compare_configs
)


def test_streaming_config_defaults():
    """Test StreamingConfig default values"""
    config = StreamingConfig()
    
    assert config.sample_rate == 16000
    assert config.amplify_factor == 0.9
    assert config.min_chunk_size == 2.0
    assert config.max_chunk_size == 30.0
    assert config.vad_threshold == 0.25
    assert config.confidence_threshold == 0.95
    assert config.enable_diarization == False
    assert config.language == "vi"
    print("  [OK] test_streaming_config_defaults")


def test_streaming_config_validation_valid():
    """Test configuration validation with valid values"""
    config = StreamingConfig(
        sample_rate=16000,
        min_chunk_size=2.0,
        max_chunk_size=10.0,
        vad_threshold=0.5
    )
    config.validate()
    print("  [OK] test_streaming_config_validation_valid")


def test_streaming_config_validation_invalid_sample_rate():
    """Test validation fails with invalid sample rate"""
    try:
        StreamingConfig(sample_rate=12345)
        assert False, "Should have raised ValueError"
    except ValueError as e:
        assert "Invalid sample_rate" in str(e)
    print("  [OK] test_streaming_config_validation_invalid_sample_rate")


def test_streaming_config_validation_invalid_vad_threshold():
    """Test validation fails with invalid VAD threshold"""
    try:
        StreamingConfig(vad_threshold=1.5)
        assert False, "Should have raised ValueError"
    except ValueError as e:
        assert "vad_threshold" in str(e)
    print("  [OK] test_streaming_config_validation_invalid_vad_threshold")


def test_streaming_config_validation_invalid_chunk_sizes():
    """Test validation fails with invalid chunk sizes"""
    try:
        StreamingConfig(min_chunk_size=10.0, max_chunk_size=5.0)
        assert False, "Should have raised ValueError"
    except ValueError as e:
        assert "max_chunk_size" in str(e)
    print("  [OK] test_streaming_config_validation_invalid_chunk_sizes")


def test_streaming_config_to_dict():
    """Test converting config to dictionary"""
    config = StreamingConfig(language="en", vad_threshold=0.3)
    
    data = config.to_dict()
    
    assert isinstance(data, dict)
    assert data['language'] == 'en'
    assert data['vad_threshold'] == 0.3
    print("  [OK] test_streaming_config_to_dict")


def test_streaming_config_to_json():
    """Test converting config to JSON"""
    config = StreamingConfig(language="en")
    
    json_str = config.to_json()
    
    assert isinstance(json_str, str)
    data = json.loads(json_str)
    assert data['language'] == 'en'
    print("  [OK] test_streaming_config_to_json")


def test_streaming_config_from_json():
    """Test creating config from JSON"""
    json_str = '{"language": "en", "vad_threshold": 0.3}'
    
    config = StreamingConfig.from_json(json_str)
    
    assert config.language == 'en'
    assert config.vad_threshold == 0.3
    print("  [OK] test_streaming_config_from_json")


def test_streaming_config_clone():
    """Test cloning config with overrides"""
    config = StreamingConfig(language="vi", vad_threshold=0.25)
    
    cloned = config.clone(language="en", vad_threshold=0.3)
    
    assert config.language == "vi"
    assert config.vad_threshold == 0.25
    
    assert cloned.language == "en"
    assert cloned.vad_threshold == 0.3
    print("  [OK] test_streaming_config_clone")


def test_low_latency_preset():
    """Test low latency configuration preset"""
    config = get_low_latency_config()
    
    assert config.config_name == "low_latency"
    assert config.max_chunk_size < 10.0
    assert config.confidence_threshold < 0.9
    assert config.enable_diarization == False
    print("  [OK] test_low_latency_preset")


def test_high_quality_preset():
    """Test high quality configuration preset"""
    config = get_high_quality_config()
    
    assert config.config_name == "high_quality"
    assert config.max_chunk_size >= 20.0
    assert config.confidence_threshold > 0.95
    assert config.enable_diarization == True
    print("  [OK] test_high_quality_preset")


def test_balanced_preset():
    """Test balanced configuration preset"""
    config = get_balanced_config()
    
    assert config.config_name == "balanced"
    assert config.max_chunk_size == 30.0
    assert config.confidence_threshold == 0.95
    print("  [OK] test_balanced_preset")


def test_get_config_preset():
    """Test getting preset by name"""
    low_latency = get_config_preset('low_latency')
    assert low_latency.config_name == 'low_latency'
    
    high_quality = get_config_preset('high_quality')
    assert high_quality.config_name == 'high_quality'
    
    balanced = get_config_preset('balanced')
    assert balanced.config_name == 'balanced'
    
    default = get_config_preset('default')
    assert default.config_name == 'balanced'
    print("  [OK] test_get_config_preset")


def test_get_config_preset_invalid():
    """Test getting invalid preset raises error"""
    try:
        get_config_preset('invalid_preset')
        assert False, "Should have raised ValueError"
    except ValueError as e:
        assert "Unknown preset" in str(e)
    print("  [OK] test_get_config_preset_invalid")


def test_compare_configs():
    """Test comparing two configurations"""
    config1 = StreamingConfig(language="vi", vad_threshold=0.25)
    config2 = StreamingConfig(language="en", vad_threshold=0.3)
    
    differences = compare_configs(config1, config2)
    
    assert 'language' in differences
    assert differences['language']['config1'] == 'vi'
    assert differences['language']['config2'] == 'en'
    print("  [OK] test_compare_configs")


def test_compare_configs_identical():
    """Test comparing identical configurations"""
    config1 = StreamingConfig()
    config2 = StreamingConfig()
    
    differences = compare_configs(config1, config2)
    
    assert len(differences) == 0
    print("  [OK] test_compare_configs_identical")


def test_config_preset_differences():
    """Test that presets have meaningful differences"""
    low_latency = get_low_latency_config()
    high_quality = get_high_quality_config()
    
    differences = compare_configs(low_latency, high_quality)
    
    assert len(differences) > 5
    assert 'max_chunk_size' in differences
    assert 'confidence_threshold' in differences
    assert 'enable_diarization' in differences
    print("  [OK] test_config_preset_differences")


def main():
    print("=" * 60)
    print("StreamingConfig Tests")
    print("=" * 60)
    
    tests = [
        test_streaming_config_defaults,
        test_streaming_config_validation_valid,
        test_streaming_config_validation_invalid_sample_rate,
        test_streaming_config_validation_invalid_vad_threshold,
        test_streaming_config_validation_invalid_chunk_sizes,
        test_streaming_config_to_dict,
        test_streaming_config_to_json,
        test_streaming_config_from_json,
        test_streaming_config_clone,
        test_low_latency_preset,
        test_high_quality_preset,
        test_balanced_preset,
        test_get_config_preset,
        test_get_config_preset_invalid,
        test_compare_configs,
        test_compare_configs_identical,
        test_config_preset_differences,
    ]
    
    passed = 0
    failed = 0
    
    for test in tests:
        try:
            test()
            passed += 1
        except Exception as e:
            print(f"  [FAIL] {test.__name__}: {e}")
            import traceback
            traceback.print_exc()
            failed += 1
    
    print("=" * 60)
    print(f"Results: {passed} passed, {failed} failed")
    print("=" * 60)
    
    return failed == 0


if __name__ == "__main__":
    success = main()
    sys.exit(0 if success else 1)