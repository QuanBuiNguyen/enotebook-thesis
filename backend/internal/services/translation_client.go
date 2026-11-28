package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"
)

// TranslationClient calls the Python NLLB translation service.
type TranslationClient struct {
	ServiceURL   string
	ServiceToken string
	client       *http.Client
}

type translateRequest struct {
	Text       string `json:"text"`
	SourceLang string `json:"source_lang"`
	TargetLang string `json:"target_lang,omitempty"`
}

type translateResponse struct {
	TranslatedText     string `json:"translated_text"`
	SourceLangDetected string `json:"source_lang_detected"`
}

type ocrResponse struct {
	Text string `json:"text"`
	Lang string `json:"lang"`
}

func NewTranslationClient(serviceURL string) *TranslationClient {
	return NewTranslationClientWithToken(serviceURL, os.Getenv("TRANSLATION_SERVICE_TOKEN"))
}

func NewTranslationClientWithToken(serviceURL, serviceToken string) *TranslationClient {
	if serviceURL == "" {
		return nil
	}
	return &TranslationClient{
		ServiceURL:   strings.TrimSuffix(serviceURL, "/"),
		ServiceToken: strings.TrimSpace(serviceToken),
		client:       &http.Client{Timeout: 120 * time.Second},
	}
}

func (c *TranslationClient) IsConfigured() bool {
	return c != nil && c.ServiceURL != "" && c.client != nil
}

func (c *TranslationClient) setAuth(req *http.Request) {
	if c.ServiceToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.ServiceToken)
	}
}

// Translate calls the Python translation service.
// sourceLang can be "auto", "lo", "km", "zh", etc.
// The returned second value is the language detected by the service when
// sourceLang is "auto"; it is empty otherwise.
// targetLang is a Babelon code like "vi", "en"; empty means the service
// default (Vietnamese).
func (c *TranslationClient) Translate(text, sourceLang, targetLang string) (string, error) {
	translated, _, err := c.TranslateDetected(text, sourceLang, targetLang)
	return translated, err
}

// TranslateDetected behaves like Translate but also returns the detected
// source language reported by the service.
func (c *TranslationClient) TranslateDetected(text, sourceLang, targetLang string) (string, string, error) {
	if !c.IsConfigured() {
		return "", "", fmt.Errorf("translation service chưa được cấu hình")
	}

	body, err := json.Marshal(translateRequest{
		Text:       text,
		SourceLang: sourceLang,
		TargetLang: targetLang,
	})
	if err != nil {
		return "", "", fmt.Errorf("lỗi mã hoá request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, c.ServiceURL+"/translate", bytes.NewReader(body))
	if err != nil {
		return "", "", fmt.Errorf("lỗi tạo request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	c.setAuth(req)

	resp, err := c.client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("không kết nối được translation service: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", "", fmt.Errorf("lỗi đọc response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("translation service HTTP %d: %s", resp.StatusCode, limitRunes(strings.TrimSpace(string(respBody)), 300))
	}

	var result translateResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", "", fmt.Errorf("lỗi parse response: %w", err)
	}

	return strings.TrimSpace(result.TranslatedText), strings.TrimSpace(result.SourceLangDetected), nil
}

// Ocr gửi ảnh lên Python service để nhận diện chữ (Tesseract).
// sourceLang: "auto", "lo", "km", "zh".
func (c *TranslationClient) Ocr(imageBytes []byte, sourceLang string) (string, error) {
	if !c.IsConfigured() {
		return "", fmt.Errorf("translation service chưa được cấu hình")
	}
	if len(imageBytes) == 0 {
		return "", fmt.Errorf("ảnh rỗng")
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "upload.png")
	if err != nil {
		return "", fmt.Errorf("lỗi tạo multipart: %w", err)
	}
	if _, err := part.Write(imageBytes); err != nil {
		return "", fmt.Errorf("lỗi ghi ảnh: %w", err)
	}
	if err := writer.WriteField("lang", sourceLang); err != nil {
		return "", fmt.Errorf("lỗi ghi lang: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("lỗi chốt multipart: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, c.ServiceURL+"/ocr", &body)
	if err != nil {
		return "", fmt.Errorf("lỗi tạo request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	c.setAuth(req)

	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("không kết nối được OCR service: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", fmt.Errorf("lỗi đọc response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("OCR service HTTP %d: %s", resp.StatusCode, limitRunes(strings.TrimSpace(string(respBody)), 300))
	}

	var result ocrResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("lỗi parse response: %w", err)
	}

	return strings.TrimSpace(result.Text), nil
}
