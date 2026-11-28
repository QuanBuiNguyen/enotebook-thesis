package services

import (
	"net/http"
	"testing"
	"time"

	"cohere-stt-backend/internal/models"
)

// W07 — dịch vụ AI phải ghi lại provider thực sự đã phục vụ, kể cả khi phải
// fallback sang endpoint khác, và biên bản phải mang theo mã provider đó.

func TestAIService_RecordsServedProviderFromRouter(t *testing.T) {
	cfg := DefaultAIRouterConfig()
	cfg.AttemptTimeout = 150 * time.Millisecond
	router, local, cloud, userID := setupRouter(t, cfg)
	local.setHandler(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(600 * time.Millisecond)
		reply(w, 200, "local qua muon")
	})

	providers := router.providers
	ai := NewAIService(providers)
	ai.SetCallRouter(router)

	req := chatRequest(t, local.chatURL())
	resp, err := ai.doCall(t.Context(), req, userID)
	if err != nil {
		t.Fatalf("phải fallback được sang endpoint dự phòng: %v", err)
	}
	resp.Body.Close()

	if cloud.calls.Load() != 1 {
		t.Fatalf("endpoint dự phòng phải được gọi, nhận %d", cloud.calls.Load())
	}
	// provider id của cloud là provider thứ hai được tạo trong setupRouter
	want := uint(0)
	list, err := providers.GetProviders(userID)
	if err != nil {
		t.Fatalf("đọc provider: %v", err)
	}
	for _, p := range list {
		if p.Name == "Cloud" {
			want = p.ID
		}
	}
	if want == 0 {
		t.Fatal("không tìm thấy provider Cloud")
	}
	if got := ai.ServedProviderFor(userID); got != want {
		t.Fatalf("phải ghi lại provider đã phục vụ (fallback) = %d, nhận %d", want, got)
	}
}

func TestAIService_SummaryStampsServedProvider(t *testing.T) {
	db := setupMeetingTestDB(t)
	if err := db.AutoMigrate(&models.AIProviderConfig{}, &models.MeetingAISummary{}, &models.SummaryTemplate{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	providers := NewAIProviderService(db, "", "", "")
	ai := NewAIService(providers)

	user := &models.User{Username: "w07-stamp", FullName: "W07", Password: "x", OrgID: 1, Role: "member", SessionVersion: 1}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("tạo user: %v", err)
	}
	summary := &MeetingAISummary{Overview: "nội dung"}
	got, err := ai.stampServedProvider(user.ID, summary, nil)
	if err != nil {
		t.Fatalf("lỗi ngoài dự kiến: %v", err)
	}
	if got.ProviderID != 0 {
		t.Fatalf("chưa gọi AI thì mã provider phải là 0, nhận %d", got.ProviderID)
	}

	ai.recordServed(user.ID, 42)
	got, err = ai.stampServedProvider(user.ID, summary, nil)
	if err != nil {
		t.Fatalf("lỗi ngoài dự kiến: %v", err)
	}
	if got.ProviderID != 42 {
		t.Fatalf("biên bản phải mang mã provider đã phục vụ, nhận %d", got.ProviderID)
	}

	// Lỗi thì không ghi gì thêm.
	if _, err := ai.stampServedProvider(user.ID, nil, http.ErrHandlerTimeout); err == nil {
		t.Fatal("phải giữ nguyên lỗi")
	}
}
