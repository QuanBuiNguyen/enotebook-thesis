package services

import (
	"bytes"
	"cohere-stt-backend/internal/models"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AIProviderService struct {
	db *gorm.DB
	// box — hộp mã hoá API key at rest (W05). Nil = giữ nguyên như cũ.
	box      *SecretBox
	envURL   string
	envKey   string
	envModel string
}

type AIProviderInput struct {
	Name      string `form:"name" json:"name"`
	BaseURL   string `form:"base_url" json:"base_url"`
	APIKey    string `form:"api_key" json:"api_key"`
	Model     string `form:"model" json:"model"`
	IsDefault bool   `form:"is_default" json:"is_default"`
	IsEnabled bool   `form:"is_enabled" json:"is_enabled"`
	// ContextTokens — dung lượng ngữ cảnh provider khai báo (token); 0 = chưa khai báo.
	ContextTokens int `form:"context_tokens" json:"context_tokens"`
	// Bốn cờ năng lực dùng CON TRỎ để phân biệt hai ý khác nhau:
	//   - nil  = phía gọi KHÔNG gửi trường này  ⇒ giữ nguyên giá trị đang lưu;
	//   - &false = phía gọi gửi rõ ràng "không hỗ trợ" ⇒ hạ cấp.
	// Biểu mẫu HTML luôn gửi đủ 4 ô (tick/không tick) nên không tick = &false, đúng ý
	// "chưa xác minh thì hạ cấp an toàn"; còn API JSON chỉ gửi phần cần đổi.
	SupportsJSONSchema *bool `form:"supports_json_schema" json:"supports_json_schema"`
	SupportsJSONObject *bool `form:"supports_json_object" json:"supports_json_object"`
	SupportsStreaming  *bool `form:"supports_streaming" json:"supports_streaming"`
	SupportsVision     *bool `form:"supports_vision" json:"supports_vision"`
}

// applyCapabilityFlagsInput — áp các cờ năng lực CHỈ KHI phía gọi có gửi (khác nil).
func applyCapabilityFlagsInput(provider *models.AIProviderConfig, input *AIProviderInput) {
	if input.SupportsJSONSchema != nil {
		provider.SupportsJSONSchema = *input.SupportsJSONSchema
	}
	if input.SupportsJSONObject != nil {
		provider.SupportsJSONObject = *input.SupportsJSONObject
	}
	if input.SupportsStreaming != nil {
		provider.SupportsStreaming = *input.SupportsStreaming
	}
	if input.SupportsVision != nil {
		provider.SupportsVision = *input.SupportsVision
	}
}

type AIProviderTestResult struct {
	Endpoint string
	Model    string
	Message  string
	Latency  time.Duration
}

// SetSecretBox — nối hộp mã hoá bí mật; không nối thì key giữ nguyên như trước.
func (s *AIProviderService) SetSecretBox(box *SecretBox) { s.box = box }

// decryptProviderKey — giải mã API key khi đọc để phần còn lại của hệ thống vẫn
// nhận được giá trị dùng được. Nếu không giải mã được (thiếu/sai khoá) thì trả
// key rỗng và ghi log: bản mã trong DB GIỮ NGUYÊN, khôi phục đúng khoá là dùng
// lại được, không mất cấu hình provider.
func (s *AIProviderService) decryptProviderKey(provider *models.AIProviderConfig) {
	if provider == nil || !IsEncryptedSecret(provider.APIKey) {
		return
	}
	plain, err := s.box.Decrypt(provider.APIKey)
	if err != nil {
		log.Printf("Không giải mã được API key của provider %d (%q): %v", provider.ID, provider.Name, err)
		provider.APIKey = ""
		return
	}
	provider.APIKey = plain
}

// encryptProviderKey — mã hoá trước khi ghi xuống DB. Idempotent: giá trị đã có tiền tố mã hoá
// thì bỏ qua (nếu không, gọi hai lần sẽ mã hoá chồng và khoá không giải ra được nữa).
func (s *AIProviderService) encryptProviderKey(provider *models.AIProviderConfig) error {
	if provider == nil || !s.box.Enabled() {
		return nil
	}
	if IsEncryptedSecret(provider.APIKey) {
		return nil
	}
	enc, err := s.box.Encrypt(provider.APIKey)
	if err != nil {
		return err
	}
	provider.APIKey = enc
	return nil
}

// EncryptExistingKeys — di trú một lần cho các key còn dạng chữ thường. Idempotent:
// giá trị đã có tiền tố mã hoá sẽ được bỏ qua.
func (s *AIProviderService) EncryptExistingKeys() (int, error) {
	if !s.box.Enabled() {
		return 0, nil
	}
	var providers []models.AIProviderConfig
	if err := s.db.Find(&providers).Error; err != nil {
		return 0, err
	}
	changed := 0
	for i := range providers {
		provider := providers[i]
		if strings.TrimSpace(provider.APIKey) == "" || IsEncryptedSecret(provider.APIKey) {
			continue
		}
		enc, err := s.box.Encrypt(provider.APIKey)
		if err != nil {
			return changed, err
		}
		if err := s.db.Model(&models.AIProviderConfig{}).Where("id = ?", provider.ID).
			Update("api_key", enc).Error; err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}

func NewAIProviderService(db *gorm.DB, envURL, envKey, envModel string) *AIProviderService {
	return &AIProviderService{
		db:       db,
		envURL:   strings.TrimSpace(envURL),
		envKey:   strings.TrimSpace(envKey),
		envModel: strings.TrimSpace(envModel),
	}
}

func (s *AIProviderService) EnsureDefaultsForAllUsers() error {
	if !s.hasUsableEnvProvider() {
		return nil
	}

	var users []models.User
	if err := s.db.Find(&users).Error; err != nil {
		return err
	}
	for _, user := range users {
		if err := s.EnsureDefaultForUser(user.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *AIProviderService) EnsureDefaultForUser(userID uint) error {
	if !s.hasUsableEnvProvider() {
		return nil
	}

	var count int64
	if err := s.db.Model(&models.AIProviderConfig{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	provider := &models.AIProviderConfig{
		UserID:    userID,
		Name:      "Mặc định từ .env",
		BaseURL:   s.envURL,
		APIKey:    s.envKey,
		Model:     s.envModel,
		IsDefault: true,
		IsEnabled: true,
	}
	if err := s.encryptProviderKey(provider); err != nil {
		return err
	}
	return s.db.Create(provider).Error
}

func (s *AIProviderService) GetProviders(userID uint) ([]models.AIProviderConfig, error) {
	_ = s.EnsureDefaultForUser(userID)
	var providers []models.AIProviderConfig
	err := s.db.Where("user_id = ?", userID).Order("is_default DESC, updated_at DESC").Find(&providers).Error
	if err != nil {
		return nil, err
	}
	for i := range providers {
		s.decryptProviderKey(&providers[i])
	}
	return providers, nil
}

func (s *AIProviderService) GetProvider(userID, id uint) (*models.AIProviderConfig, error) {
	var provider models.AIProviderConfig
	if err := s.db.Where("user_id = ? AND id = ?", userID, id).First(&provider).Error; err != nil {
		return nil, err
	}
	s.decryptProviderKey(&provider)
	return &provider, nil
}

func (s *AIProviderService) GetDefaultProvider(userID uint) (*models.AIProviderConfig, error) {
	_ = s.EnsureDefaultForUser(userID)

	var provider models.AIProviderConfig
	err := s.db.Where("user_id = ? AND is_default = ? AND is_enabled = ?", userID, true, true).First(&provider).Error
	if err == nil {
		s.decryptProviderKey(&provider)
		return &provider, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	err = s.db.Where("user_id = ? AND is_enabled = ?", userID, true).Order("updated_at DESC").First(&provider).Error
	if err != nil {
		return nil, err
	}
	s.decryptProviderKey(&provider)
	return &provider, nil
}

func (s *AIProviderService) CreateProvider(userID uint, input *AIProviderInput) (*models.AIProviderConfig, error) {
	provider := &models.AIProviderConfig{UserID: userID}
	applyAIProviderInput(provider, input, false)
	if provider.Name == "" {
		provider.Name = "AI provider"
	}
	if provider.IsDefault {
		if err := s.clearDefault(userID); err != nil {
			return nil, err
		}
	}

	var count int64
	_ = s.db.Model(&models.AIProviderConfig{}).Where("user_id = ?", userID).Count(&count).Error
	if count == 0 {
		provider.IsDefault = true
	}

	plainKey := provider.APIKey
	if err := s.encryptProviderKey(provider); err != nil {
		return nil, err
	}
	if err := s.db.Create(provider).Error; err != nil {
		return nil, err
	}
	// Trả về giá trị CHỮ THƯỜNG cho tầng trên: handler dùng lại giá trị này để
	// hiển thị/mask và để gọi provider, nếu trả bản mã thì lần lưu sau sẽ ghi
	// bản mã vào chỗ key và cuộc gọi AI sẽ hỏng.
	provider.APIKey = plainKey
	return provider, nil
}

func (s *AIProviderService) UpdateProvider(userID, id uint, input *AIProviderInput) (*models.AIProviderConfig, error) {
	provider, err := s.GetProvider(userID, id)
	if err != nil {
		return nil, err
	}
	if input.IsDefault {
		if err := s.clearDefault(userID); err != nil {
			return nil, err
		}
	}
	applyAIProviderInput(provider, input, true)
	plainKey := provider.APIKey
	if err := s.encryptProviderKey(provider); err != nil {
		return nil, err
	}
	if err := s.db.Save(provider).Error; err != nil {
		return nil, err
	}
	provider.APIKey = plainKey
	return provider, nil
}

func (s *AIProviderService) DeleteProvider(userID, id uint) error {
	provider, err := s.GetProvider(userID, id)
	if err != nil {
		return err
	}
	if err := s.db.Delete(provider).Error; err != nil {
		return err
	}
	if provider.IsDefault {
		var fallback models.AIProviderConfig
		if err := s.db.Where("user_id = ? AND is_enabled = ?", userID, true).Order("updated_at DESC").First(&fallback).Error; err == nil {
			return s.SetDefault(userID, fallback.ID)
		}
	}
	return nil
}

// SetDefault — đặt mặc định.
//
// ⚠ PHẢI mã hoá lại trước khi Save: GetProvider đã GIẢI MÃ khoá vào struct, nên Save thẳng là ghi
// API key dạng CHỮ THƯỜNG xuống DB. Đo thật 05/10/2026: sau khi đổi mặc định, `api_key` của provider
// id 3 trong CSDL thành `oZJ8QwRX…` (chữ thường) trong khi các provider khác vẫn `enc:v1:` — chỉ
// được sửa lại nhờ hàm di trú chạy lúc khởi động, tức là khoá vẫn nằm trần giữa hai lần khởi động
// (và mọi bản sao CSDL chụp trong khoảng đó đều lộ khoá).
func (s *AIProviderService) SetDefault(userID, id uint) error {
	provider, err := s.GetProvider(userID, id)
	if err != nil {
		return err
	}
	if err := s.clearDefault(userID); err != nil {
		return err
	}
	provider.IsDefault = true
	provider.IsEnabled = true
	if err := s.encryptProviderKey(provider); err != nil {
		return err
	}
	return s.db.Save(provider).Error
}

func (s *AIProviderService) TestProvider(ctx context.Context, provider *models.AIProviderConfig) (*AIProviderTestResult, error) {
	if provider == nil {
		return nil, errors.New("provider trống")
	}
	if !ValidateAIBaseURL(provider.BaseURL) {
		return nil, errors.New("Base URL không hợp lệ")
	}
	if strings.TrimSpace(provider.APIKey) == "" || strings.TrimSpace(provider.APIKey) == "ogw_live_your_key_here" {
		return nil, errors.New("API key trống hoặc chưa hợp lệ")
	}
	if strings.TrimSpace(provider.Model) == "" {
		return nil, errors.New("model trống")
	}

	endpoint := OpenAICompatibleChatURL(provider.BaseURL)
	payload := chatCompletionRequest{
		Model: strings.TrimSpace(provider.Model),
		Messages: []chatMessage{
			{Role: "system", Content: "You are a connection test. Reply briefly."},
			{Role: "user", Content: "Reply with exactly: OK"},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(provider.APIKey))

	client := &http.Client{Timeout: 20 * time.Second}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	latency := time.Since(start)

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("AI provider HTTP %d: %s", resp.StatusCode, limitRunes(string(respBody), 300))
	}

	message, err := parseAIProviderTestResponse(respBody)
	if err != nil {
		return nil, fmt.Errorf("không đọc được response AI: %w", err)
	}

	return &AIProviderTestResult{
		Endpoint: endpoint,
		Model:    strings.TrimSpace(provider.Model),
		Message:  limitRunes(message, 180),
		Latency:  latency,
	}, nil
}

func parseAIProviderTestResponse(respBody []byte) (string, error) {
	message, parseErr := parseChatCompletionMessage(respBody)
	if parseErr == nil {
		return message, nil
	}

	raw := strings.TrimSpace(string(respBody))
	if !strings.Contains(raw, "data:") {
		return "", parseErr
	}

	var builder strings.Builder
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if line == "" || line == "[DONE]" {
			continue
		}
		parsedMessage, err := parseChatCompletionMessage([]byte(line))
		if err != nil {
			continue
		}
		builder.WriteString(parsedMessage)
	}
	combinedMessage := strings.TrimSpace(builder.String())
	if combinedMessage == "" {
		return "", errors.New("AI provider trả response SSE nhưng không có nội dung đọc được")
	}
	return combinedMessage, nil
}

func parseChatCompletionMessage(data []byte) (string, error) {
	message, _, err := parseChatCompletion(data)
	return message, err
}

// parseChatCompletion — như parseChatCompletionMessage nhưng trả thêm `finish_reason`.
//
// VÌ SAO CẦN: `finish_reason=length` nghĩa là provider đã CẮT đầu ra vì hết ngân sách token.
// Khi đó JSON bị đứt giữa dòng — nơi gọi phải báo đúng "bị cắt" và yêu cầu trả NGẮN HƠN, chứ
// không được nhập nhằng với "model trả về không phải JSON" (hai nguyên nhân, hai cách sửa).
func parseChatCompletion(data []byte) (string, string, error) {
	var parsed struct {
		Choices []struct {
			Message      chatMessage `json:"message"`
			Delta        chatMessage `json:"delta"`
			Text         string      `json:"text"`
			FinishReason string      `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", "", err
	}
	if len(parsed.Choices) == 0 {
		return "", "", errors.New("AI provider trả response rỗng")
	}
	var builder strings.Builder
	for _, choice := range parsed.Choices {
		builder.WriteString(choice.Message.Content)
		builder.WriteString(choice.Delta.Content)
		builder.WriteString(choice.Text)
	}
	message := strings.TrimSpace(builder.String())
	if message == "" {
		return "", parsed.Choices[0].FinishReason, errors.New("AI provider trả response rỗng")
	}
	return message, parsed.Choices[0].FinishReason, nil
}

func (s *AIProviderService) clearDefault(userID uint) error {
	return s.db.Model(&models.AIProviderConfig{}).Where("user_id = ?", userID).Update("is_default", false).Error
}

func (s *AIProviderService) hasUsableEnvProvider() bool {
	return s.envURL != "" && s.envKey != "" && s.envKey != "ogw_live_your_key_here" && s.envModel != ""
}

func applyAIProviderInput(provider *models.AIProviderConfig, input *AIProviderInput, keepBlankKey bool) {
	provider.Name = strings.TrimSpace(input.Name)
	provider.BaseURL = strings.TrimSpace(input.BaseURL)
	provider.Model = strings.TrimSpace(input.Model)
	if !keepBlankKey || strings.TrimSpace(input.APIKey) != "" {
		provider.APIKey = strings.TrimSpace(input.APIKey)
	}
	provider.IsDefault = input.IsDefault
	provider.IsEnabled = input.IsEnabled
	// 0 = không khai báo (giữ nguyên khi sửa, để API cũ không vô tình xoá giá trị đang có).
	if input.ContextTokens > 0 {
		provider.ContextTokens = input.ContextTokens
	}
	applyCapabilityFlagsInput(provider, input)
}

func OpenAICompatibleChatURL(baseURL string) string {
	cleaned := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(cleaned, "/chat/completions") {
		return cleaned
	}
	return cleaned + "/chat/completions"
}

func ValidateAIBaseURL(value string) bool {
	parsed, err := url.ParseRequestURI(strings.TrimSpace(value))
	return err == nil && parsed.Scheme != "" && parsed.Host != ""
}
