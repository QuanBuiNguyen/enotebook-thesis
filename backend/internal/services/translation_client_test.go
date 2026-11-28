package services

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTranslationClientNotConfigured(t *testing.T) {
	c := NewTranslationClientWithToken("", "")
	if c != nil {
		t.Fatal("expected nil client for empty URL")
	}
	var nilClient *TranslationClient
	if nilClient.IsConfigured() {
		t.Fatal("nil client must not be configured")
	}
	if _, _, err := nilClient.TranslateDetected("xin chào", "auto", "vi"); err == nil {
		t.Fatal("expected error for unconfigured client")
	}
	if _, err := nilClient.Ocr([]byte{1}, "lo"); err == nil {
		t.Fatal("expected error for unconfigured client")
	}
}

func TestTranslateSendsAuthAndParsesResponse(t *testing.T) {
	var gotAuth, gotLang string
	var gotBody translateRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotLang = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"translated_text":"hello","source_lang_detected":"en"}`))
	}))
	defer srv.Close()

	c := NewTranslationClientWithToken(srv.URL, "secret-token")
	translated, detected, err := c.TranslateDetected("xin chào", "auto", "vi")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if translated != "hello" || detected != "en" {
		t.Fatalf("bad result: %q / %q", translated, detected)
	}
	if gotAuth != "Bearer secret-token" {
		t.Fatalf("missing bearer token: %q", gotAuth)
	}
	if gotLang != "/translate" {
		t.Fatalf("wrong endpoint: %s", gotLang)
	}
	if gotBody.SourceLang != "auto" || gotBody.Text != "xin chào" {
		t.Fatalf("bad request body: %+v", gotBody)
	}
}

func TestOcrSendsMultipartAndAuth(t *testing.T) {
	var gotAuth string
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"text":"สวัสดี","lang":"th"}`))
	}))
	defer srv.Close()

	c := NewTranslationClientWithToken(srv.URL, "tok")
	text, err := c.Ocr([]byte("fake-image"), "auto")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if text != "สวัสดี" {
		t.Fatalf("bad OCR text: %q", text)
	}
	if gotPath != "/ocr" {
		t.Fatalf("wrong endpoint: %s", gotPath)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("missing bearer token: %q", gotAuth)
	}
}

func TestTranslateUpstreamErrorSurfaced(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"model not loaded"}`))
	}))
	defer srv.Close()

	c := NewTranslationClientWithToken(srv.URL, "")
	_, _, err := c.TranslateDetected("xin chào", "vi", "en")
	if err == nil {
		t.Fatal("expected upstream error")
	}
	if !contains(err.Error(), "502") {
		t.Fatalf("error should contain status code: %v", err)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
