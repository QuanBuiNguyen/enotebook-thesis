package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupAIServiceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(uniqueTestDBName(t, "ai_service")), &gorm.Config{})
	if err != nil {
		t.Fatalf("Failed to open in-memory sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("Failed to get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.AIProviderConfig{}); err != nil {
		t.Fatalf("Failed to auto-migrate: %v", err)
	}
	return db
}

func TestParseChunkCorrections(t *testing.T) {
	lines := []splitLine{
		{speaker: "SPEAKER_01", body: "Xin chào mọi người"},
		{speaker: "SPEAKER_02", body: "Hôm nay chúng ta bàn về kế hoạch"},
	}

	t.Run("ValidJSON", func(t *testing.T) {
		content := `{"corrections":[{"index":0,"corrected":"Xin chào các bạn"}],"confidence":"high"}`
		corrs, conf := parseChunkCorrections(content, 0, lines)
		if conf != "high" {
			t.Fatalf("confidence = %q, want high", conf)
		}
		if len(corrs) != 1 {
			t.Fatalf("len(corrections) = %d, want 1", len(corrs))
		}
		if corrs[0].Index != 0 || corrs[0].Corrected != "Xin chào các bạn" {
			t.Fatalf("correction = %+v, want index 0 corrected 'Xin chào các bạn'", corrs[0])
		}
		if corrs[0].Original != "Xin chào mọi người" {
			t.Fatalf("original = %q, want thân bài gốc", corrs[0].Original)
		}
	})

	t.Run("MarkdownFences", func(t *testing.T) {
		content := "```json\n{\"corrections\":[],\"confidence\":\"medium\"}\n```"
		_, conf := parseChunkCorrections(content, 0, lines)
		if conf != "medium" {
			t.Fatalf("confidence = %q, want medium", conf)
		}
	})

	t.Run("InvalidJSONIsLow", func(t *testing.T) {
		corrs, conf := parseChunkCorrections("không phải JSON", 0, lines)
		if conf != "low" || len(corrs) != 0 {
			t.Fatalf("want (low, empty), got confidence=%q corrections=%d", conf, len(corrs))
		}
	})

	t.Run("FilterOutOfRangeIndex", func(t *testing.T) {
		content := `{"corrections":[{"index":5,"corrected":"y"}],"confidence":"high"}`
		corrs, _ := parseChunkCorrections(content, 0, lines)
		if len(corrs) != 0 {
			t.Fatalf("len(corrections) = %d, want 0 (index ngoài chunk bị lọc)", len(corrs))
		}
	})

	t.Run("FilterEmptyAndUnchanged", func(t *testing.T) {
		content := `{"corrections":[
			{"index":0,"corrected":""},
			{"index":1,"corrected":"Hôm nay chúng ta bàn về kế hoạch"}
		],"confidence":"high"}`
		corrs, _ := parseChunkCorrections(content, 0, lines)
		if len(corrs) != 0 {
			t.Fatalf("len(corrections) = %d, want 0 (empty/unchanged bị lọc)", len(corrs))
		}
	})

	t.Run("OffsetMapping", func(t *testing.T) {
		content := `{"corrections":[{"index":30,"corrected":"dòng 30 đã sửa"}],"confidence":"high"}`
		corrs, _ := parseChunkCorrections(content, 30, lines)
		if len(corrs) != 1 || corrs[0].Index != 30 {
			t.Fatalf("want index 30 kept, got %+v", corrs)
		}
	})
}

func TestAIServiceCorrectTranscript(t *testing.T) {
	segments := []TranscriptSegment{
		{Index: 0, Text: "SPEAKER_01: Xin chào mọi người"},
		{Index: 1, Text: "SPEAKER_02: Hôm nay chúng ta bàn về kế hoạch"},
	}

	t.Run("SuccessWithCorrections", func(t *testing.T) {
		correctionJSON := `{"corrections":[{"index":0,"corrected":"Xin chào các bạn"}],"confidence":"high"}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/chat/completions" {
				t.Fatalf("path = %q, want /chat/completions", r.URL.Path)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
				t.Fatalf("Authorization = %q, want Bearer test-key", got)
			}
			var payload chatCompletionRequest
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			if payload.Model != "test-model" {
				t.Fatalf("model = %q, want test-model", payload.Model)
			}
			if len(payload.Messages) != 2 {
				t.Fatalf("len(messages) = %d, want 2", len(payload.Messages))
			}
			// Prompt mới: thân bài KHÔNG chứa speaker label
			userMsg := payload.Messages[1].Content
			if strings.Contains(userMsg, "SPEAKER_01") {
				t.Fatalf("user prompt không được chứa speaker label: %q", userMsg)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":` + strconvQuote(correctionJSON) + `}}]}`))
		}))
		defer srv.Close()

		db := setupAIServiceTestDB(t)
		providers := NewAIProviderService(db, "", "", "")
		providers.db.Create(&models.AIProviderConfig{
			UserID: 1, Name: "test", BaseURL: srv.URL, APIKey: "test-key",
			Model: "test-model", IsDefault: true, IsEnabled: true,
		})
		ai := &AIService{providers: providers, client: srv.Client()}

		corr, err := ai.CorrectTranscript(context.Background(), 1, segments, nil)
		if err != nil {
			t.Fatalf("CorrectTranscript: %v", err)
		}
		if corr.Confidence != "high" {
			t.Fatalf("confidence = %q, want high", corr.Confidence)
		}
		if len(corr.Corrections) != 1 || corr.Corrections[0].Corrected != "Xin chào các bạn" {
			t.Fatalf("corrections = %+v, want 1 correction 'Xin chào các bạn'", corr.Corrections)
		}
	})

	t.Run("ProviderNotConfigured", func(t *testing.T) {
		db := setupAIServiceTestDB(t)
		providers := NewAIProviderService(db, "", "", "")
		ai := &AIService{providers: providers, client: http.DefaultClient}

		_, err := ai.CorrectTranscript(context.Background(), 1, segments, nil)
		if err == nil || !strings.Contains(err.Error(), "chưa cấu hình") {
			t.Fatalf("want 'chưa cấu hình' error, got %v", err)
		}
	})

	t.Run("HTTPError", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}))
		defer srv.Close()

		db := setupAIServiceTestDB(t)
		providers := NewAIProviderService(db, "", "", "")
		providers.db.Create(&models.AIProviderConfig{
			UserID: 1, Name: "test", BaseURL: srv.URL, APIKey: "test-key",
			Model: "test-model", IsDefault: true, IsEnabled: true,
		})
		ai := &AIService{providers: providers, client: srv.Client()}

		_, err := ai.CorrectTranscript(context.Background(), 1, segments, nil)
		if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
			t.Fatalf("want HTTP 500 error, got %v", err)
		}
	})

	t.Run("EmptyResponse", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[]}`))
		}))
		defer srv.Close()

		db := setupAIServiceTestDB(t)
		providers := NewAIProviderService(db, "", "", "")
		providers.db.Create(&models.AIProviderConfig{
			UserID: 1, Name: "test", BaseURL: srv.URL, APIKey: "test-key",
			Model: "test-model", IsDefault: true, IsEnabled: true,
		})
		ai := &AIService{providers: providers, client: srv.Client()}

		_, err := ai.CorrectTranscript(context.Background(), 1, segments, nil)
		if err == nil || !strings.Contains(err.Error(), "rỗng") {
			t.Fatalf("want empty-response error, got %v", err)
		}
	})
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestSummarizeMeetingWithTemplate(t *testing.T) {
	resp := `{"overview":"o","key_points":["k"],"decisions":[],"action_items":[]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload chatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if !strings.Contains(payload.Messages[0].Content, "MAU-BIEN-BAN-TEST") {
			t.Fatalf("system prompt thieu noi dung template: %q", payload.Messages[0].Content)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":` + strconvQuote(resp) + `}}]}`))
	}))
	defer srv.Close()

	db := setupAIServiceTestDB(t)
	if err := db.AutoMigrate(&models.SummaryTemplate{}); err != nil {
		t.Fatal(err)
	}
	providers := NewAIProviderService(db, "", "", "")
	providers.db.Create(&models.AIProviderConfig{
		UserID: 1, Name: "test", BaseURL: srv.URL, APIKey: "test-key",
		Model: "test-model", IsDefault: true, IsEnabled: true,
	})
	ai := &AIService{providers: providers, client: srv.Client()}
	ai.SetTemplateService(NewSummaryTemplateService(db))

	tpl, err := ai.templates.Create(1, "Mau test", "MAU-BIEN-BAN-TEST: tra loi ngan gon")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ai.SummarizeMeetingWithTemplate(context.Background(), 1, tpl.ID, "Hop", "dong mot\ndong hai")
	if err != nil {
		t.Fatalf("SummarizeMeetingWithTemplate: %v", err)
	}
	if got.Overview != "o" {
		t.Fatalf("overview = %q, want o", got.Overview)
	}
}

func TestSummarizeChunk_Citations(t *testing.T) {

	makeServer := func(t *testing.T, respObj string, checkPrompt func(sys string)) *httptest.Server {
		t.Helper()
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload chatCompletionRequest
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			checkPrompt(payload.Messages[0].Content)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":` + strconvQuote(respObj) + `}}]}`))
		}))
	}
	providerOf := func(url string) *models.AIProviderConfig {
		return &models.AIProviderConfig{BaseURL: url, APIKey: "k", Model: "m"}
	}

	t.Run("KeepsValidIndicesDropsEmptyQuote", func(t *testing.T) {
		resp := `{"overview":"o","key_points":["k"],"decisions":[],"action_items":[],"citations":[
			{"claim":"k","segment_index":1,"quote":"dong 1"},
			{"claim":"x","segment_index":9,"quote":"ngoai vung"},
			{"claim":"y","segment_index":0,"quote":""}]}`
		srv := makeServer(t, resp, func(sys string) {
			if !strings.Contains(sys, "citations") {
				t.Fatalf("system prompt thieu yeu cau citations: %q", sys)
			}
		})
		defer srv.Close()
		ai := &AIService{client: srv.Client()}
		got, err := ai.summarizeChunk(context.Background(), providerOf(srv.URL), 1, "T", "dong 0\ndong 1\ndong 2", nil)
		if err != nil {
			t.Fatalf("summarizeChunk: %v", err)
		}
		// W08: lớp parse chỉ kiểm tra cấu trúc — chỉ số đoạn được giữ nguyên
		// (kể cả khi lớn hơn số dòng) để lớp kiểm chứng đối chiếu với bảng đoạn
		// khi lưu biên bản; trích dẫn thiếu nội dung thì bị loại.
		if len(got.Citations) != 2 {
			t.Fatalf("citations = %+v, want 2 (bo cau trong)", got.Citations)
		}
		if got.Citations[0].SegmentIndex != 1 || got.Citations[1].SegmentIndex != 9 {
			t.Fatalf("phai giu nguyen chi so doan: %+v", got.Citations)
		}
		if got.Citations[0].Verified || got.Citations[1].Verified {
			t.Fatalf("lop parse khong duoc tu nhan da kiem chung: %+v", got.Citations)
		}
	})

	t.Run("NoCitationsFieldStaysEmpty", func(t *testing.T) {
		resp := `{"overview":"o","key_points":["k"],"decisions":[],"action_items":[]}`
		srv := makeServer(t, resp, func(sys string) {})
		defer srv.Close()
		ai := &AIService{client: srv.Client()}
		got, err := ai.summarizeChunk(context.Background(), providerOf(srv.URL), 1, "T", "chi mot dong", nil)
		if err != nil {
			t.Fatalf("summarizeChunk: %v", err)
		}
		if len(got.Citations) != 0 {
			t.Fatalf("citations = %+v, want empty", got.Citations)
		}
	})
}

func TestCorrectTranscript_UsesVocab(t *testing.T) {
	segments := []TranscriptSegment{
		{Index: 0, Text: "dự án cầu giấy nghiệm thu"},
	}
	correctionJSON := `{"corrections":[{"index":0,"corrected":"dự án Cầu Giấy nghiệm thu"}],"confidence":"high"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload chatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		sysMsg := payload.Messages[0].Content
		if !strings.Contains(sysMsg, "Cầu Giấy") {
			t.Fatalf("system prompt thiếu từ vựng riêng: %q", sysMsg)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":` + strconvQuote(correctionJSON) + `}}]}`))
	}))
	defer srv.Close()

	db := setupAIServiceTestDB(t)
	providers := NewAIProviderService(db, "", "", "")
	providers.db.Create(&models.AIProviderConfig{
		UserID: 1, Name: "test", BaseURL: srv.URL, APIKey: "test-key",
		Model: "test-model", IsDefault: true, IsEnabled: true,
	})
	ai := &AIService{providers: providers, client: srv.Client()}

	corr, err := ai.CorrectTranscript(context.Background(), 1, segments, []string{"Cầu Giấy"})
	if err != nil {
		t.Fatalf("CorrectTranscript: %v", err)
	}
	if len(corr.Corrections) != 1 || corr.Corrections[0].Corrected != "dự án Cầu Giấy nghiệm thu" {
		t.Fatalf("corrections = %+v", corr.Corrections)
	}
}
