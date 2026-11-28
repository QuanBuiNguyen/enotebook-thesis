"""Browser regression checks against an isolated local Go server.

Run: .venv/Scripts/python.exe -m unittest discover -s tests/ui -v
ENOTE_QA_URL defaults to http://127.0.0.1:8098. Never targets production.
"""
import io
import os
from pathlib import Path
import unittest
from urllib.parse import urlparse
import wave

from playwright.sync_api import sync_playwright


class WorkspaceUI(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.base = os.environ.get("ENOTE_QA_URL", "http://127.0.0.1:8098")
        if urlparse(cls.base).hostname not in ("127.0.0.1", "localhost"):
            raise RuntimeError("UI tests require an isolated localhost server")
        cls.pw = sync_playwright().start()
        cls.browser = cls.pw.chromium.launch()

    @classmethod
    def tearDownClass(cls):
        cls.browser.close()
        cls.pw.stop()

    def setUp(self):
        self.context = self.browser.new_context(viewport={"width": 1440, "height": 1000})
        self.page = self.context.new_page()
        self.errors = []
        self.page.on("pageerror", lambda e: self.errors.append(str(e)))
        self.page.goto(self.base, wait_until="networkidle")

    def tearDown(self):
        self.context.close()

    def login(self):
        self.page.locator("#login-username").fill("admin")
        self.page.locator("#login-password").fill("admin")
        self.page.locator("#login-btn").click()
        self.page.locator("#login-overlay").wait_for(state="hidden")
        self.page.locator(".dashboard-page").wait_for()

    def test_login_error_is_visible(self):
        self.page.locator("#login-username").fill("qa-invalid-user")
        self.page.locator("#login-password").fill("invalid")
        self.page.locator("#login-btn").click()
        self.page.locator("#login-error").wait_for(state="visible", timeout=5000)
        self.assertTrue(self.page.locator("#login-error").inner_text())

    def test_root_service_worker_loads_shell_offline(self):
        self.login()
        self.page.wait_for_function("navigator.serviceWorker.controller !== null", timeout=10000)
        scopes = self.page.evaluate("async () => (await navigator.serviceWorker.getRegistrations()).map(r => new URL(r.scope).pathname)")
        self.assertIn("/", scopes)
        self.context.set_offline(True)
        self.page.reload(wait_until="load")
        self.assertTrue(self.page.locator("#app-shell").count())
        self.assertEqual(self.page.evaluate("typeof htmx"), "object")
        self.assertEqual(self.page.evaluate("typeof Alpine"), "object")
        self.context.set_offline(False)

    def test_new_form_has_accessible_names(self):
        self.login()
        self.page.evaluate("htmx.ajax('GET','/api/meetings/new',{target:'#main-area'})")
        self.page.wait_for_load_state("networkidle")
        missing = self.page.locator("#main-area input:not([type=hidden]),#main-area select,#main-area textarea").evaluate_all("els => els.filter(e => !e.labels.length && !e.getAttribute('aria-label') && !e.getAttribute('aria-labelledby')).map(e => e.name)")
        self.assertEqual(missing, [])

    def test_mobile_navigation_closes_and_restores_focus(self):
        self.page.set_viewport_size({"width": 390, "height": 844})
        self.login()
        toggle = self.page.locator("#mobile-menu-toggle")
        toggle.click(timeout=5000)
        self.assertEqual(toggle.get_attribute("aria-expanded"), "true")
        self.page.keyboard.press("Shift+Tab")
        self.assertTrue(self.page.evaluate("document.getElementById('app-sidebar').contains(document.activeElement)"))
        self.page.keyboard.press("Escape")
        self.assertEqual(toggle.get_attribute("aria-expanded"), "false")
        # Alpine restores focus in $nextTick after the drawer state changes.
        self.page.wait_for_function("document.activeElement === document.getElementById('mobile-menu-toggle')")
        self.assertTrue(toggle.evaluate("e => e === document.activeElement"))
        toggle.click()
        self.page.locator("#app-sidebar a[hx-get='/api/asr-configs/page']").click()
        self.page.wait_for_function("document.getElementById('mobile-menu-toggle').getAttribute('aria-expanded') === 'false'")
        self.assertEqual(self.page.locator("#page-title").inner_text().strip(), "Thiết lập ASR")
        self.assertFalse(self.errors, self.errors)

    def test_detail_audio_and_note_seek(self):
        self.login()
        token = self.page.evaluate("getToken()")
        api = self.pw.request.new_context(base_url=self.base, extra_http_headers={"Authorization": "Bearer " + token})
        mid = api.post("/api/meetings", data={"title": "QA UI audio & notes"}).json()["ID"]
        note = api.post(f"/api/meetings/{mid}/notes", data={"timestamp": 2, "content": "QA note <safe>"}).json()
        audio = io.BytesIO()
        with wave.open(audio, "wb") as wav:
            wav.setnchannels(1)
            wav.setsampwidth(2)
            wav.setframerate(16000)
            wav.writeframes(b"\0\0" * 16000 * 6)
        upload = api.post("/api/files/upload", multipart={"meeting_id": str(mid), "file": {"name": "qa-silence.wav", "mimeType": "audio/wav", "buffer": audio.getvalue()}})
        self.assertEqual(upload.status, 201)
        try:
            self.page.evaluate("id => htmx.ajax('GET', '/api/meetings/'+id+'/detail', {target:'#main-area'})", mid)
            self.page.locator(".audio-play-btn").first.wait_for()
            self.assertEqual(self.page.evaluate("typeof enoteTogglePlay"), "function")
            self.assertNotIn("%!", self.page.locator("#main-area").inner_html())
            self.page.locator(".audio-play-btn").first.click()
            self.page.wait_for_function("document.querySelector('audio').currentTime > 0")
            self.page.get_by_role("button", name="Ghi chú", exact=True).click()
            self.page.locator(".note-time-btn").first.click()
            self.page.wait_for_function("document.querySelector('audio').currentTime >= 2")
            for selector in (f"#summary-tab-{mid}", f"#action-tab-{mid}"):
                self.page.locator(selector).click()
                self.page.wait_for_load_state("networkidle")
                self.assertEqual(self.page.locator(selector).get_attribute("aria-pressed"), "true")
            self.page.get_by_role("button", name="Ghi chú", exact=True).click()
            for mode in ("light", "dark"):
                self.page.evaluate("mode => applyTheme(mode)", mode)
                for width in (1440, 768, 390, 375):
                    self.page.set_viewport_size({"width": width, "height": 1000})
                    self.page.wait_for_timeout(200)
                    self.assertFalse(self.page.locator("#main-area").evaluate("e => e.scrollWidth > e.clientWidth + 1"), f"detail/{mode}/{width}")
            self.assertFalse(self.errors, self.errors)
        finally:
            api.delete(f"/api/notes/{note['id']}")
            api.delete(f"/api/meetings/{mid}")
            api.dispose()

    def test_responsive_themes_and_repeated_navigation(self):
        self.login()
        for mode in ("light", "dark"):
            self.page.evaluate("mode => applyTheme(mode)", mode)
            self.assertTrue(self.page.evaluate("_activityChart.options.scales.x.ticks.color === getComputedStyle(document.body).getPropertyValue('--text-dim').trim()"))
            for width in (1440, 768, 390, 375):
                self.page.set_viewport_size({"width": width, "height": 1000})
                self.page.wait_for_timeout(200)
                overflow = self.page.evaluate("document.documentElement.scrollWidth > innerWidth")
                self.assertFalse(overflow, f"Page overflow at {width}px/{mode}")
                screenshot_dir = os.environ.get("ENOTE_QA_SCREENSHOTS")
                if screenshot_dir:
                    Path(screenshot_dir).mkdir(parents=True, exist_ok=True)
                    self.page.screenshot(path=str(Path(screenshot_dir) / f"dashboard-{mode}-{width}.png"), full_page=True, animations="disabled")
        for _ in range(3):
            self.page.evaluate("htmx.trigger('#dashboard-link', 'click')")
            self.page.wait_for_load_state("networkidle")
        self.assertFalse(self.errors, self.errors)

    def test_recorder_microphone_denied_and_upload_fallback(self):
        self.login()
        token = self.page.evaluate("getToken()")
        api = self.pw.request.new_context(base_url=self.base, extra_http_headers={"Authorization": "Bearer " + token})
        mid = api.post("/api/meetings", data={"title": "QA recorder fallback"}).json()["ID"]
        try:
            self.page.set_viewport_size({"width": 375, "height": 844})
            self.page.evaluate("id => htmx.trigger(document.body, 'startMeeting', {id, title:'QA recorder fallback'})", mid)
            self.page.locator("#toast-area").get_by_text("Không mở được micro:", exact=False).wait_for()
            self.assertFalse(self.page.locator("#recorder-area").evaluate("e => e.scrollWidth > e.clientWidth + 1"))
            self.page.locator("#tab-upload").click()
            self.assertTrue(self.page.locator("#upload-dropzone").is_visible())
            self.assertEqual(self.page.locator("#tab-upload").get_attribute("aria-selected"), "true")
            self.assertFalse(self.errors, self.errors)
        finally:
            api.delete(f"/api/meetings/{mid}")
            api.dispose()

    def test_admin_pages_keep_tables_inside_mobile_scroll_regions(self):
        self.login()
        self.page.set_viewport_size({"width": 375, "height": 844})
        routes = ("/api/meetings/new", "/api/users/management", "/api/orgs/management",
                  "/api/asr-configs/page", "/api/ai-providers/page",
                  "/api/system/settings", "/api/utilities/translate")
        for route in routes:
            self.page.evaluate("route => htmx.ajax('GET', route, {target:'#main-area'})", route)
            self.page.wait_for_load_state("networkidle")
            self.assertFalse(self.page.locator("#main-area").evaluate("e => e.scrollWidth > e.clientWidth + 1"), route)
            for table in self.page.locator("table.tactical").all():
                self.assertTrue(table.evaluate("e => !!e.closest('.table-scroll')"), route)
        self.assertFalse(self.errors, self.errors)


if __name__ == "__main__":
    unittest.main()
