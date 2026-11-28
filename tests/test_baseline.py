"""
Quick baseline test - test only first 5 files
For rapid iteration during development
"""
from test_dataset_runner import DatasetRunner


def main():
    """Run baseline test on first 5 files"""
    runner = DatasetRunner(num_files=5)
    
    config = {
        'name': 'baseline_quick',
        'language': 'vi',
        'use_vad': False,
        'use_diarization': False,
        'use_dedup': False,
        'use_enhancement': False
    }
    
    print("🚀 Running quick baseline test (first 5 files)")
    
    results = []
    for i in range(1, 6):
        from pathlib import Path
        folder = Path("my_dataset") / str(i)
        audio_file = folder / f"{i}.wav"
        transcript_file = folder / "transcript.txt"
        
        if audio_file.exists() and transcript_file.exists():
            result = runner.test_single_file(audio_file, transcript_file, config)
            if result:
                results.append(result)
    
    runner.print_summary(results)
    runner.save_results(results, "baseline_quick.json")


if __name__ == "__main__":
    main()