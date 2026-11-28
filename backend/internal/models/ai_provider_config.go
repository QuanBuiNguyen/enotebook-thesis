package models

import "time"

type AIProviderConfig struct {
	ID      uint   `gorm:"primaryKey" json:"id"`
	UserID  uint   `gorm:"not null;index" json:"user_id"`
	Name    string `gorm:"not null" json:"name"`
	BaseURL string `gorm:"not null" json:"base_url"`
	APIKey  string `gorm:"type:text" json:"-"`
	Model   string `gorm:"not null" json:"model"`
	// ContextTokens — dung lượng ngữ cảnh provider khai báo (token). Dùng để
	// tính ngân sách transcript; 0 = chưa khai báo thì lấy mặc định.
	ContextTokens int `gorm:"default:0" json:"context_tokens"`
	// Các trường dưới đây là KHAI BÁO NĂNG LỰC của provider (W06). Mặc định false
	// = "chưa được xác minh", và hệ thống PHẢI hạ cấp có kiểm soát thay vì tin:
	// chưa khai báo JSON schema thì dùng prompt + tự kiểm tra JSON kèm đúng một
	// lượt sửa; chưa khai báo nhận ảnh thì đường gửi ảnh bị từ chối (model local
	// là text-only). Không suy ra năng lực từ tên model.
	SupportsJSONSchema bool      `gorm:"default:false" json:"supports_json_schema"`
	SupportsJSONObject bool      `gorm:"default:false" json:"supports_json_object"`
	SupportsStreaming  bool      `gorm:"default:false" json:"supports_streaming"`
	SupportsVision     bool      `gorm:"default:false" json:"supports_vision"`
	IsDefault          bool      `gorm:"default:false" json:"is_default"`
	IsEnabled          bool      `gorm:"default:true" json:"is_enabled"`
	CreatedAt          time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt          time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}
