"""Tests for translation_server helpers: detect_language + service token."""

import os
import sys
import types

sys.path.insert(0, os.path.dirname(__file__))

# Stub heavy deps không có trong môi trường test (chỉ cần detect_language + token logic).
for _name in ("torch", "uvicorn"):
    if _name not in sys.modules:
        sys.modules[_name] = types.ModuleType(_name)
sys.modules["torch"].cuda = types.SimpleNamespace(is_available=lambda: False)

try:
    from fastapi import HTTPException  # noqa: E402
    import fastapi  # noqa: F401,E402
except ImportError:
    fastapi = types.ModuleType("fastapi")

    class HTTPException(Exception):
        def __init__(self, status_code=None, detail=None):
            self.status_code = status_code
            self.detail = detail
            super().__init__(detail)

    fastapi.HTTPException = HTTPException
    fastapi.File = lambda *a, **k: None
    fastapi.Form = lambda *a, **k: None
    fastapi.Request = object
    fastapi.UploadFile = object
    sys.modules["fastapi"] = fastapi

try:
    import pydantic  # noqa: F401,E402
except ImportError:
    pydantic = types.ModuleType("pydantic")

    class _FakeField:
        def __init__(self, *a, **k):
            pass

    class _BaseModel:
        def __init__(self, **kw):
            for k, v in kw.items():
                setattr(self, k, v)

    pydantic.BaseModel = _BaseModel
    pydantic.Field = _FakeField()
    sys.modules["pydantic"] = pydantic

try:
    import PIL  # noqa: F401,E402
except ImportError:
    pil = types.ModuleType("PIL")
    imaging = types.ModuleType("PIL.Image")
    ops = types.ModuleType("PIL.ImageOps")
    imaging.Image = object
    ops.exif_transpose = lambda x: x
    ops.autocontrast = lambda x: x
    pil.Image = imaging
    pil.ImageOps = ops
    sys.modules["PIL"] = pil
    sys.modules["PIL.Image"] = imaging
    sys.modules["PIL.ImageOps"] = ops

import unittest  # noqa: E402

import translation_server as ts  # noqa: E402


class DetectLanguageTest(unittest.TestCase):
    def test_lao(self):
        self.assertEqual(ts.detect_language("ສະບາຍດີຊາວໂລກ"), "lo")

    def test_khmer(self):
        self.assertEqual(ts.detect_language("សូមស្វាគមន៍"), "km")

    def test_chinese(self):
        self.assertEqual(ts.detect_language("你好世界"), "zh")

    def test_thai(self):
        self.assertEqual(ts.detect_language("สวัสดีครับ"), "th")

    def test_japanese_katakana(self):
        self.assertEqual(ts.detect_language("ハローワールド"), "ja")

    def test_vietnamese_diacritics(self):
        self.assertEqual(ts.detect_language("Xin chào thế giới, hẹn gặp lại"), "vi")

    def test_plain_latin_is_english(self):
        self.assertEqual(ts.detect_language("Hello world"), "en")

    def test_empty_or_punctuation_falls_back_en(self):
        self.assertEqual(ts.detect_language(""), "en")
        self.assertEqual(ts.detect_language("123 !!! ..."), "en")


class ServiceTokenTest(unittest.IsolatedAsyncioTestCase):
    async def test_no_token_configured_passes(self):
        old = ts.SERVICE_TOKEN
        try:
            ts.SERVICE_TOKEN = ""

            class FakeRequest(dict):
                headers = {}

            await ts._require_service_token(FakeRequest())  # must not raise
        finally:
            ts.SERVICE_TOKEN = old

    async def test_wrong_token_rejected(self):
        old = ts.SERVICE_TOKEN
        try:
            ts.SERVICE_TOKEN = "s3cret"

            class FakeRequest:
                headers = {"Authorization": "Bearer wrong"}

            with self.assertRaises(HTTPException) as ctx:
                await ts._require_service_token(FakeRequest())
            self.assertEqual(ctx.exception.status_code, 401)
        finally:
            ts.SERVICE_TOKEN = old

    async def test_correct_token_passes(self):
        old = ts.SERVICE_TOKEN
        try:
            ts.SERVICE_TOKEN = "s3cret"

            class FakeRequest:
                headers = {"Authorization": "Bearer s3cret"}

            await ts._require_service_token(FakeRequest())  # must not raise
        finally:
            ts.SERVICE_TOKEN = old


if __name__ == "__main__":
    unittest.main()
