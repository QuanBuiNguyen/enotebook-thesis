#!/usr/bin/env python3
"""Synthetic unit tests with known answers. NOT E-Notebook results."""
from __future__ import annotations

import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import vn_eval2 as m


class TestNormalize(unittest.TestCase):
    def test_nfc_lower_punct_speaker(self):
        self.assertEqual(
            m.normalize(">> Kính thưa đồng chí Tô Lâm, [âm nhạc] Hoà bình."),
            "kính thưa đồng chí tô lâm hòa bình",
        )

    def test_speaker_prefix(self):
        self.assertEqual(
            m.normalize("SPEAKER_01: Ủy viên Bộ Chính trị.\nSPEAKER_00: COVID-19"),
            "ủy viên bộ chính trị covid 19",
        )

    def test_tone_uy(self):
        self.assertEqual(m.normalize("thuỷ lợi"), "thủy lợi")

    def test_special_tokens_kept(self):
        self.assertEqual(m.normalize("xin chào [UNCLEAR] các đồng chí"), "xin chào [UNCLEAR] các đồng chí")

    def test_digits_kept(self):
        self.assertEqual(m.normalize("Khóa 14 năm 2026"), "khóa 14 năm 2026")


class TestWERKnown(unittest.TestCase):
    def test_one_sub_one_ins(self):
        c, _ = m.wer("a b c d", "a x c d e")
        self.assertEqual((c.S, c.D, c.I, c.H, c.n_ref), (1, 0, 1, 3, 4))
        self.assertAlmostEqual(c.rate, 0.5)

    def test_deletion(self):
        c, _ = m.wer("a b c", "a c")
        self.assertEqual((c.S, c.D, c.I), (0, 1, 0))

    def test_empty_ref(self):
        c, _ = m.wer("", "a")
        self.assertIsNone(c.rate)
        self.assertEqual(c.I, 1)

    def test_perfect(self):
        c, _ = m.wer("xin chào các đồng chí", "Xin chào các đồng chí!")
        self.assertEqual(c.errors, 0)
        self.assertEqual(c.rate, 0.0)


class TestCERKnown(unittest.TestCase):
    def test_cer_spaces_ignored(self):
        # ref chars abcd (spaces removed), hyp abd -> one deletion
        c = m.cer("ab cd", "abd")
        self.assertEqual((c.S, c.D, c.I, c.n_ref), (0, 1, 0, 4))


class TestDraftUpgrade(unittest.TestCase):
    def test_fixed_and_new(self):
        ref = "một hai ba bốn"
        draft = "một sai ba bốn"
        upgrade = "một hai ba thêm bốn"
        # draft: S at 'hai'->'sai'
        # upgrade: I 'thêm' — ref errors on 'hai' fixed
        out = m.draft_vs_upgrade(ref, draft, upgrade)
        self.assertGreaterEqual(out["fixed_ref_errors"], 1)
        self.assertEqual(out["upgrade_insertions"], 1)


class TestCrosscheck(unittest.TestCase):
    def test_jiwer_totals(self):
        cc = m.crosscheck_jiwer("xin chào thế giới", "xin chào thế giới ạ")
        self.assertTrue(cc["wer_total_errors_match"])
        self.assertTrue(cc["cer_total_errors_match"])


class TestRTF(unittest.TestCase):
    def test_rtf(self):
        self.assertAlmostEqual(m.rtf(45.0, 900.0), 0.05)
        self.assertIsNone(m.rtf(1.0, 0.0))


class TestNonspeechAndMicro(unittest.TestCase):
    def test_nonspeech_false_text_counts_hyp(self):
        out = m.nonspeech_false_text("", "xin chào thế giới")
        self.assertTrue(out["empty_ref"])
        self.assertIsNone(out["wer_rate"])
        self.assertEqual(out["false_text_token_count"], 4)  # xin chào thế giới

    def test_micro_averaged_wer_cer(self):
        pairs = [
            ("a b c", "a x c"),          # S=1, N=3
            ("một hai", "một hai ba"),   # I=1, N=2
            ("", "ảo"),                  # empty ref — excluded from micro WER
        ]
        out = m.score_segments(pairs, ["s1", "s2", "s3"])
        self.assertEqual(out["micro_wer"]["N_ref"], 5)
        self.assertEqual(out["micro_wer"]["errors"], 2)
        self.assertAlmostEqual(out["micro_wer"]["rate"], 0.4)
        self.assertEqual(out["n_empty_ref_segments"], 1)
        self.assertEqual(out["nonspeech_aggregate"]["false_text_token_count"], 1)
        # CER micro uses char counts without spaces
        self.assertGreater(out["micro_cer"]["N_ref"], 0)
        self.assertIsNotNone(out["micro_cer"]["rate"])

    def test_alignment_sdi_preserved_in_segments(self):
        out = m.score_segments([("a b c d", "a x c d e")])
        w = out["segments"][0]["wer"]
        self.assertEqual((w["S"], w["D"], w["I"], w["H"]), (1, 0, 1, 3))


class TestRunAndTimestampPolicy(unittest.TestCase):
    def test_failed_infra_excluded(self):
        st = m.classify_run_status("FAILED_INFRA", has_transcript=False)
        self.assertFalse(st["include_in_wer"])
        self.assertEqual(st["label"], "FAILED_INFRA")

    def test_ok_included(self):
        st = m.classify_run_status("COMPLETED", has_transcript=True)
        self.assertTrue(st["include_in_wer"])

    def test_realtime_timestamps(self):
        good = m.check_realtime_timestamps([{"t_wall": 1.0, "audio_s": 0.5}])
        self.assertTrue(good["latency_measurable"])
        bad = m.check_realtime_timestamps([{"t_wall": 1.0}])
        self.assertFalse(bad["latency_measurable"])


if __name__ == "__main__":
    unittest.main()
