import numpy as np
import importlib.util
import pathlib
import sys


def load_speaker_memory_module():
    path = pathlib.Path(__file__).resolve().parents[1] / "cohere_asr" / "speaker_memory.py"
    spec = importlib.util.spec_from_file_location("speaker_memory", path)
    module = importlib.util.module_from_spec(spec)
    sys.modules["speaker_memory"] = module
    spec.loader.exec_module(module)
    return module


speaker_memory = load_speaker_memory_module()
SpeakerMemory = speaker_memory.SpeakerMemory
cosine_similarity = speaker_memory.cosine_similarity
normalize_embedding = speaker_memory.normalize_embedding


def test_normalize_embedding_rejects_invalid_values():
    assert normalize_embedding(None) is None
    assert normalize_embedding([]) is None
    assert normalize_embedding([1.0, float("nan")]) is None
    assert normalize_embedding([[1, 2], [3, 4]]) == [1.0, 2.0, 3.0, 4.0]


def test_cosine_similarity():
    assert cosine_similarity([1, 0], [1, 0]) == 1.0
    assert cosine_similarity([1, 0], [0, 1]) == 0.0
    assert cosine_similarity([1, 0], [1, 0, 0]) == 0.0


def test_speaker_memory_memory_backend_enroll_search_delete():
    memory = SpeakerMemory(threshold=0.7)
    memory._use_memory_backend = True
    memory.load()

    assert memory.backend == "memory"
    assert memory.enroll(
        org_id=1,
        speaker_id=42,
        display_name="Nguyen Van A",
        embedding=np.array([1.0, 0.0, 0.0]),
        source_label="SPEAKER_00",
        meeting_id=7,
    )
    assert memory.enroll(
        org_id=2,
        speaker_id=99,
        display_name="Other Org",
        embedding=np.array([1.0, 0.0, 0.0]),
    )

    matches = memory.search(org_id=1, embedding=[0.9, 0.1, 0.0])
    assert len(matches) == 1
    assert matches[0].speaker_id == 42
    assert matches[0].display_name == "Nguyen Van A"
    assert matches[0].source_label == "SPEAKER_00"

    assert memory.find_best(org_id=1, embedding=[0.0, 1.0, 0.0]) is None
    assert memory.delete_speaker(org_id=1, speaker_id=42) == 1
    assert memory.search(org_id=1, embedding=[1.0, 0.0, 0.0]) == []
