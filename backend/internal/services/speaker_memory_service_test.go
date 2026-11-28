package services

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cohere-stt-backend/internal/models"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestSpeakerMemoryAddsEmbeddingToChroma(t *testing.T) {
	var addPath string
	var addPayload chromaAddRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// API v2: list collections → trả array rỗng (chưa tồn tại) → tạo mới
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/collections") {
			_ = json.NewEncoder(w).Encode([]chromaCollectionResponse{})
			return
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/collections") {
			_ = json.NewEncoder(w).Encode(chromaCollectionResponse{ID: "collection-1", Name: "speaker_embeddings"})
			return
		}
		addPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&addPayload); err != nil {
			t.Fatalf("decode chroma add payload: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	db := newSpeakerMemoryTestDB(t)
	service := NewSpeakerMemoryService(db, server.URL, "speaker_embeddings")
	profile, _, err := service.Enroll(1, 7, 11, "Nguyen Van A", "SPEAKER_00", []float64{1, 0, 0})
	if err != nil {
		t.Fatalf("enroll speaker: %v", err)
	}

	if !strings.HasSuffix(addPath, "/collections/collection-1/add") {
		t.Fatalf("chroma add path = %q", addPath)
	}
	if len(addPayload.IDs) != 1 || !strings.Contains(addPayload.IDs[0], "speaker:") {
		t.Fatalf("unexpected chroma ids: %#v", addPayload.IDs)
	}
	if got := addPayload.Metadatas[0]["display_name"]; got != profile.DisplayName {
		t.Fatalf("display_name metadata = %#v, want %q", got, profile.DisplayName)
	}
}

func TestSpeakerMemoryFindSimilarUsesChromaFirst(t *testing.T) {
	db := newSpeakerMemoryTestDB(t)
	profile := models.SpeakerProfile{OrgID: 1, DisplayName: "Tran Thi B", CreatedBy: 7}
	if err := db.Create(&profile).Error; err != nil {
		t.Fatalf("seed profile: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// API v2: list collections → trả collection có UUID "collection-2"
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/collections") {
			_ = json.NewEncoder(w).Encode([]chromaCollectionResponse{
				{ID: "collection-2", Name: "speaker_embeddings"},
			})
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/query") {
			w.WriteHeader(http.StatusOK)
			return
		}
		_ = json.NewEncoder(w).Encode(chromaQueryResponse{
			Distances: [][]float64{{0.10}},
			Metadatas: [][]map[string]interface{}{{
				{
					"profile_id":   float64(profile.ID),
					"display_name": profile.DisplayName,
					"source_label": "SPEAKER_01",
				},
			}},
		})
	}))
	defer server.Close()

	service := NewSpeakerMemoryService(db, server.URL, "speaker_embeddings")
	match, err := service.FindSimilar(1, []float64{0, 1, 0}, 0)
	if err != nil {
		t.Fatalf("find similar: %v", err)
	}
	if match == nil {
		t.Fatal("expected chroma match")
	}
	if match.Profile.DisplayName != profile.DisplayName {
		t.Fatalf("match profile = %q, want %q", match.Profile.DisplayName, profile.DisplayName)
	}
	if match.Similarity != 0.90 {
		t.Fatalf("similarity = %.2f, want 0.90", match.Similarity)
	}
}

func TestSpeakerMemoryFallsBackToSQLiteWhenChromaFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	db := newSpeakerMemoryTestDB(t)
	service := NewSpeakerMemoryService(db, server.URL, "speaker_embeddings")
	if _, _, err := service.Enroll(1, 7, 11, "Le Van C", "SPEAKER_02", []float64{1, 0, 0}); err != nil {
		t.Fatalf("enroll speaker: %v", err)
	}

	match, err := service.FindSimilar(1, []float64{1, 0, 0}, 0)
	if err != nil {
		t.Fatalf("find similar: %v", err)
	}
	if match == nil || match.Profile.DisplayName != "Le Van C" {
		t.Fatalf("fallback match = %#v", match)
	}
}

func newSpeakerMemoryTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbName := strings.NewReplacer("/", "_", "\\", "_", " ", "_").Replace(t.Name())
	db, err := gorm.Open(sqlite.Open("file:"+dbName+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.SpeakerProfile{}, &models.SpeakerEmbedding{}); err != nil {
		t.Fatalf("migrate speaker memory: %v", err)
	}
	return db
}
