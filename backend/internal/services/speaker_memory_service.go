package services

import (
	"bytes"
	"cohere-stt-backend/internal/models"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

const DefaultSpeakerSimilarityThreshold = 0.65

type SpeakerMemoryService struct {
	db                 *gorm.DB
	chromaURL          string
	chromaCollection   string
	chromaTenant       string
	chromaDatabase     string
	chromaToken        string
	chromaCollectionID string
	chromaMu           sync.Mutex
	httpClient         *http.Client
}

type SpeakerMatch struct {
	Profile    models.SpeakerProfile
	Embedding  models.SpeakerEmbedding
	Similarity float64
}

func NewSpeakerMemoryService(db *gorm.DB, chromaURL ...string) *SpeakerMemoryService {
	url := ""
	collection := "speaker_embeddings"
	if len(chromaURL) > 0 {
		url = strings.TrimRight(chromaURL[0], "/")
	}
	if len(chromaURL) > 1 && strings.TrimSpace(chromaURL[1]) != "" {
		collection = strings.TrimSpace(chromaURL[1])
	}
	tenant := "default_tenant"
	database := "default_database"
	token := ""
	if len(chromaURL) > 2 && strings.TrimSpace(chromaURL[2]) != "" {
		tenant = strings.TrimSpace(chromaURL[2])
	}
	if len(chromaURL) > 3 && strings.TrimSpace(chromaURL[3]) != "" {
		database = strings.TrimSpace(chromaURL[3])
	}
	if len(chromaURL) > 4 {
		token = strings.TrimSpace(chromaURL[4])
	}
	return &SpeakerMemoryService{
		db:               db,
		chromaURL:        url,
		chromaCollection: collection,
		chromaTenant:     tenant,
		chromaDatabase:   database,
		chromaToken:      token,
		httpClient:       &http.Client{Timeout: 5 * time.Second},
	}
}

func (s *SpeakerMemoryService) ListProfiles(orgID uint) ([]models.SpeakerProfile, error) {
	var profiles []models.SpeakerProfile
	err := s.db.Where("org_id = ?", orgID).Order("display_name ASC").Find(&profiles).Error
	return profiles, err
}

func (s *SpeakerMemoryService) Enroll(orgID, createdBy, meetingID uint, displayName, sourceLabel string, vector []float64) (*models.SpeakerProfile, bool, error) {
	displayName = strings.TrimSpace(displayName)
	sourceLabel = strings.TrimSpace(sourceLabel)
	if displayName == "" {
		return nil, false, errors.New("speaker name is required")
	}
	if len(vector) == 0 {
		return nil, false, errors.New("speaker embedding is required")
	}

	var profile models.SpeakerProfile
	createdProfile := false
	err := s.db.Where("org_id = ? AND lower(display_name) = lower(?)", orgID, displayName).First(&profile).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, err
		}
		profile = models.SpeakerProfile{
			OrgID:       orgID,
			DisplayName: displayName,
			CreatedBy:   createdBy,
		}
		if err := s.db.Create(&profile).Error; err != nil {
			return nil, false, err
		}
		createdProfile = true
	}

	if err := s.AddEmbedding(profile.ID, orgID, meetingID, sourceLabel, vector); err != nil {
		return nil, createdProfile, err
	}
	return &profile, createdProfile, nil
}

func (s *SpeakerMemoryService) AddEmbedding(profileID, orgID, meetingID uint, sourceLabel string, vector []float64) error {
	vectorJSON, err := json.Marshal(vector)
	if err != nil {
		return err
	}
	embedding := models.SpeakerEmbedding{
		ProfileID:       profileID,
		OrgID:           orgID,
		SourceMeetingID: meetingID,
		SourceLabel:     sourceLabel,
		VectorJSON:      string(vectorJSON),
		Dimensions:      len(vector),
	}
	if err := s.db.Create(&embedding).Error; err != nil {
		return err
	}
	if err := s.addEmbeddingToChroma(embedding, vector); err != nil {
		log.Printf("speaker memory chroma add failed: %v", err)
	}
	return nil
}

func (s *SpeakerMemoryService) FindSimilar(orgID uint, vector []float64, threshold float64) (*SpeakerMatch, error) {
	if len(vector) == 0 {
		return nil, nil
	}
	if threshold <= 0 {
		threshold = DefaultSpeakerSimilarityThreshold
	}
	if match, err := s.findSimilarChroma(orgID, vector, threshold); err != nil {
		log.Printf("speaker memory chroma query failed, falling back to sqlite: %v", err)
	} else if match != nil {
		return match, nil
	}

	var embeddings []models.SpeakerEmbedding
	if err := s.db.Preload("Profile").Where("org_id = ? AND dimensions = ?", orgID, len(vector)).Find(&embeddings).Error; err != nil {
		return nil, err
	}

	var best *SpeakerMatch
	for _, embedding := range embeddings {
		stored, err := decodeVector(embedding.VectorJSON)
		if err != nil || len(stored) != len(vector) {
			continue
		}
		similarity := cosineSimilarity(vector, stored)
		if similarity < threshold {
			continue
		}
		if best == nil || similarity > best.Similarity {
			embeddingCopy := embedding
			best = &SpeakerMatch{
				Profile:    embedding.Profile,
				Embedding:  embeddingCopy,
				Similarity: similarity,
			}
		}
	}
	return best, nil
}

func (s *SpeakerMemoryService) addEmbeddingToChroma(embedding models.SpeakerEmbedding, vector []float64) error {
	if s.chromaURL == "" {
		return nil
	}

	var profile models.SpeakerProfile
	if err := s.db.Where("id = ? AND org_id = ?", embedding.ProfileID, embedding.OrgID).First(&profile).Error; err != nil {
		return err
	}

	id := fmt.Sprintf("speaker:%d:embedding:%d", embedding.ProfileID, embedding.ID)
	payload := chromaAddRequest{
		IDs:        []string{id},
		Embeddings: [][]float64{vector},
		Metadatas: []map[string]interface{}{
			{
				"org_id":       embedding.OrgID,
				"profile_id":   embedding.ProfileID,
				"speaker_id":   fmt.Sprintf("%d", embedding.ProfileID),
				"display_name": profile.DisplayName,
				"meeting_id":   embedding.SourceMeetingID,
				"source_label": embedding.SourceLabel,
				"dimensions":   embedding.Dimensions,
			},
		},
		Documents: []string{profile.DisplayName},
	}
	return s.postChroma("/add", payload, nil)
}

func (s *SpeakerMemoryService) findSimilarChroma(orgID uint, vector []float64, threshold float64) (*SpeakerMatch, error) {
	if s.chromaURL == "" {
		return nil, nil
	}

	payload := chromaQueryRequest{
		QueryEmbeddings: [][]float64{vector},
		NResults:        1,
		Where: map[string]interface{}{
			"org_id": orgID,
		},
		Include: []string{"metadatas", "distances"},
	}
	var response chromaQueryResponse
	if err := s.postChroma("/query", payload, &response); err != nil {
		return nil, err
	}
	if len(response.Distances) == 0 || len(response.Distances[0]) == 0 {
		return nil, nil
	}
	similarity := 1 - response.Distances[0][0]
	if similarity < threshold {
		return nil, nil
	}

	metadata := map[string]interface{}{}
	if len(response.Metadatas) > 0 && len(response.Metadatas[0]) > 0 {
		metadata = response.Metadatas[0][0]
	}

	profileID := metadataUint(metadata["profile_id"])
	displayName := metadataString(metadata["display_name"])
	if profileID == 0 {
		profileID = metadataUint(metadata["speaker_id"])
	}

	profile := models.SpeakerProfile{ID: profileID, OrgID: orgID, DisplayName: displayName}
	if profileID > 0 {
		var dbProfile models.SpeakerProfile
		if err := s.db.Where("id = ? AND org_id = ?", profileID, orgID).First(&dbProfile).Error; err == nil {
			profile = dbProfile
		} else {
			// Hồ sơ đã bị xoá nhưng vector còn nằm trong Chroma (xoá Chroma lỗi) —
			// không trả về tên của hồ sơ không còn tồn tại.
			return nil, nil
		}
	}

	embedding := models.SpeakerEmbedding{
		ProfileID:   profile.ID,
		OrgID:       orgID,
		SourceLabel: metadataString(metadata["source_label"]),
		Dimensions:  len(vector),
	}
	return &SpeakerMatch{Profile: profile, Embedding: embedding, Similarity: similarity}, nil
}

// DeleteProfile — xoá hồ sơ giọng mẫu của một đơn vị (vector trong Chroma + bản ghi SQLite).
//
// Xoá Chroma trước theo kiểu best-effort: nếu Chroma lỗi thì hồ sơ vẫn bị xoá khỏi
// SQLite, và findSimilarChroma bỏ qua vector mồ côi (xem nhánh hồ sơ không còn tồn tại).
// ─── Bổ sung không gian đặc trưng còn thiếu cho hồ sơ cũ ─────────────────────

// SpeakerSpaces — số vector của một hồ sơ theo từng không gian đặc trưng.
type SpeakerSpaces struct {
	File     int // vector pyannote 256 chiều (đường tải tệp)
	Realtime int // vector ECAPA 192 chiều (đường ghi âm trực tiếp)
}

// ProfileSpaces — thống kê không gian vector của mọi hồ sơ trong đơn vị.
func (s *SpeakerMemoryService) ProfileSpaces(orgID uint) (map[uint]SpeakerSpaces, error) {
	out := map[uint]SpeakerSpaces{}
	type dimRow struct {
		ProfileID  uint
		Dimensions int
		N          int
	}
	var rows []dimRow
	err := s.db.Model(&models.SpeakerEmbedding{}).
		Select("profile_id, dimensions, count(*) as n").
		Where("org_id = ?", orgID).
		Group("profile_id, dimensions").Scan(&rows).Error
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		cur := out[r.ProfileID]
		if r.Dimensions >= 200 {
			cur.File += r.N
		} else {
			cur.Realtime += r.N
		}
		out[r.ProfileID] = cur
	}
	return out, nil
}

// MeetingAudioFile — tệp audio gốc của cuộc họp (nếu còn lưu trong kho).
func (s *SpeakerMemoryService) MeetingAudioFile(meetingID uint) (string, string, error) {
	var f models.File
	if err := s.db.Where("meeting_id = ?", meetingID).Order("id desc").First(&f).Error; err != nil {
		return "", "", err
	}
	return f.Path, f.Filename, nil
}

// ProfileVoiceSegment — một đoạn nói của hồ sơ theo biên bản cuộc họp.
type ProfileVoiceSegment struct {
	MeetingID uint
	Start     float64
	End       float64
}

// ProfileSample — mẫu NGHE THỬ của một hồ sơ: đoạn nói dài nhất còn tệp gốc.
// Trả kèm mốc thời gian để giao diện phát đúng đoạn, không bắt người dùng tua tay.
func (s *SpeakerMemoryService) ProfileSample(orgID, profileID uint) (path, filename string, start, end float64, err error) {
	segs, err := s.ProfileVoiceSegments(orgID, profileID, 1, 1.5)
	if err != nil {
		return "", "", 0, 0, err
	}
	if len(segs) == 0 {
		return "", "", 0, 0, errors.New("hồ sơ chưa có đoạn nói nào còn tệp ghi âm gốc")
	}
	path, filename, err = s.MeetingAudioFile(segs[0].MeetingID)
	if err != nil {
		return "", "", 0, 0, err
	}
	return path, filename, segs[0].Start, segs[0].End, nil
}

// ProfileVoiceSegments — tìm các đoạn nói của hồ sơ (khớp TÊN trong biên bản).
// Chỉ lấy các đoạn thuộc MỘT cuộc họp còn lưu tệp audio (cuộc họp có tổng thời lượng
// khớp nhiều nhất), sắp theo độ dài giảm dần, tối đa maxSegments đoạn.
func (s *SpeakerMemoryService) ProfileVoiceSegments(orgID, profileID uint, maxSegments int, minSeconds float64) ([]ProfileVoiceSegment, error) {
	var profile models.SpeakerProfile
	if err := s.db.Where("id = ? AND org_id = ?", profileID, orgID).First(&profile).Error; err != nil {
		return nil, err
	}
	name := strings.TrimSpace(profile.DisplayName)
	if name == "" {
		return nil, errors.New("hồ sơ không có tên")
	}

	var transcripts []models.Transcript
	if err := s.db.Find(&transcripts).Error; err != nil {
		return nil, err
	}
	perMeeting := map[uint][]ProfileVoiceSegment{}
	durationByMeeting := map[uint]float64{}
	for _, tr := range transcripts {
		if strings.TrimSpace(tr.Segments) == "" {
			continue
		}
		var parsed []models.Segment
		if err := json.Unmarshal([]byte(tr.Segments), &parsed); err != nil {
			continue
		}
		for _, sg := range parsed {
			if !strings.EqualFold(strings.TrimSpace(sg.Speaker), name) {
				continue
			}
			if sg.End-sg.Start < minSeconds {
				continue
			}
			perMeeting[tr.MeetingID] = append(perMeeting[tr.MeetingID], ProfileVoiceSegment{
				MeetingID: tr.MeetingID, Start: sg.Start, End: sg.End,
			})
			durationByMeeting[tr.MeetingID] += sg.End - sg.Start
		}
	}

	bestMeeting, bestDuration := uint(0), 0.0
	for mid, total := range durationByMeeting {
		if total <= bestDuration {
			continue
		}
		if _, _, err := s.MeetingAudioFile(mid); err != nil {
			continue // tệp gốc đã bị dọn — không dùng được
		}
		bestMeeting, bestDuration = mid, total
	}
	if bestMeeting == 0 {
		return nil, nil
	}

	segs := perMeeting[bestMeeting]
	sort.Slice(segs, func(i, j int) bool {
		return (segs[i].End - segs[i].Start) > (segs[j].End - segs[j].Start)
	})
	if len(segs) > maxSegments {
		segs = segs[:maxSegments]
	}
	return segs, nil
}

func (s *SpeakerMemoryService) DeleteProfile(profileID, orgID uint) error {
	if profileID == 0 || orgID == 0 {
		return errors.New("speaker profile and org are required")
	}
	var profile models.SpeakerProfile
	if err := s.db.Where("id = ? AND org_id = ?", profileID, orgID).First(&profile).Error; err != nil {
		return err
	}
	if err := s.deleteProfileFromChroma(profileID, orgID); err != nil {
		log.Printf("speaker memory chroma delete failed (profile %d): %v", profileID, err)
	}
	if err := s.db.Where("profile_id = ? AND org_id = ?", profileID, orgID).Delete(&models.SpeakerEmbedding{}).Error; err != nil {
		return err
	}
	return s.db.Delete(&profile).Error
}

func (s *SpeakerMemoryService) deleteProfileFromChroma(profileID, orgID uint) error {
	if s.chromaURL == "" {
		return nil
	}
	payload := map[string]interface{}{
		"where": map[string]interface{}{
			"profile_id": profileID,
		},
	}
	return s.postChroma("/delete", payload, nil)
}

func (s *SpeakerMemoryService) postChroma(action string, payload interface{}, output interface{}) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var lastErr error
	for _, url := range s.chromaEndpoints(action) {
		if err := s.postJSON(url, body, output); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

func (s *SpeakerMemoryService) chromaEndpoints(action string) []string {
	if s.chromaURL == "" {
		return nil
	}
	collectionID, err := s.ensureChromaCollection()
	if err != nil {
		// Không fallback về tên collection (Chroma 1.4+ chỉ nhận UUID). Trả
		// rỗng để caller fallback sqlite ngay thay vì spam 405 từ v1 đã bị bỏ.
		return nil
	}
	// Chroma 1.4.0 bỏ API v1 hoàn toàn — chỉ dùng v2.
	return []string{
		fmt.Sprintf(
			"%s/api/v2/tenants/%s/databases/%s/collections/%s%s",
			s.chromaURL,
			s.chromaTenant,
			s.chromaDatabase,
			collectionID,
			action,
		),
	}
}

func (s *SpeakerMemoryService) ensureChromaCollection() (string, error) {
	if s.chromaURL == "" {
		return "", nil
	}
	s.chromaMu.Lock()
	defer s.chromaMu.Unlock()

	if s.chromaCollectionID != "" {
		return s.chromaCollectionID, nil
	}

	var collection chromaCollectionResponse
	// Chroma 1.4+ API v2: lấy collection theo name cần list rồi lọc (GET by
	// path segment là UUID, không phải name). List collections để tìm UUID.
	listURL := fmt.Sprintf(
		"%s/api/v2/tenants/%s/databases/%s/collections",
		s.chromaURL,
		s.chromaTenant,
		s.chromaDatabase,
	)
	var collections []chromaCollectionResponse
	if err := s.getJSON(listURL, &collections); err == nil {
		for _, c := range collections {
			if c.Name == s.chromaCollection {
				s.chromaCollectionID = c.ID
				return c.ID, nil
			}
		}
	}

	createURL := fmt.Sprintf(
		"%s/api/v2/tenants/%s/databases/%s/collections",
		s.chromaURL,
		s.chromaTenant,
		s.chromaDatabase,
	)
	payload := chromaCreateCollectionRequest{
		Name:        s.chromaCollection,
		GetOrCreate: true,
		Metadata: map[string]interface{}{
			"hnsw:space": "cosine",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	if err := s.postJSON(createURL, body, &collection); err != nil {
		return "", err
	}
	// Chroma 1.4+ trả ID dạng UUID, không trùng với name.
	if collection.ID == "" {
		return "", errors.New("chroma create collection returned empty id")
	}
	s.chromaCollectionID = collection.ID
	return collection.ID, nil
}

func (s *SpeakerMemoryService) getJSON(url string, output interface{}) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if s.chromaToken != "" {
		req.Header.Set("x-chroma-token", s.chromaToken)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("chroma %s returned %d: %s", url, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if output == nil || len(respBody) == 0 {
		return nil
	}
	if err := json.Unmarshal(respBody, output); err != nil {
		return fmt.Errorf("decode chroma response from %s: %w", url, err)
	}
	return nil
}

func (s *SpeakerMemoryService) postJSON(url string, body []byte, output interface{}) error {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.chromaToken != "" {
		req.Header.Set("x-chroma-token", s.chromaToken)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("chroma %s returned %d: %s", url, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if output == nil || len(respBody) == 0 {
		return nil
	}
	if err := json.Unmarshal(respBody, output); err != nil {
		return fmt.Errorf("decode chroma response from %s: %w", url, err)
	}
	return nil
}

type chromaAddRequest struct {
	IDs        []string                 `json:"ids"`
	Embeddings [][]float64              `json:"embeddings"`
	Metadatas  []map[string]interface{} `json:"metadatas"`
	Documents  []string                 `json:"documents,omitempty"`
}

type chromaQueryRequest struct {
	QueryEmbeddings [][]float64            `json:"query_embeddings"`
	NResults        int                    `json:"n_results"`
	Where           map[string]interface{} `json:"where,omitempty"`
	Include         []string               `json:"include,omitempty"`
}

type chromaQueryResponse struct {
	IDs       [][]string                 `json:"ids"`
	Distances [][]float64                `json:"distances"`
	Metadatas [][]map[string]interface{} `json:"metadatas"`
}

type chromaCreateCollectionRequest struct {
	Name        string                 `json:"name"`
	Metadata    map[string]interface{} `json:"metadata,omitempty"`
	GetOrCreate bool                   `json:"get_or_create,omitempty"`
}

type chromaCollectionResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func metadataString(value interface{}) string {
	switch typed := value.(type) {
	case string:
		return typed
	case fmt.Stringer:
		return typed.String()
	default:
		return ""
	}
}

func metadataUint(value interface{}) uint {
	switch typed := value.(type) {
	case float64:
		if typed > 0 {
			return uint(typed)
		}
	case int:
		if typed > 0 {
			return uint(typed)
		}
	case uint:
		return typed
	case string:
		var parsed uint64
		if _, err := fmt.Sscanf(typed, "%d", &parsed); err == nil {
			return uint(parsed)
		}
	}
	return 0
}

func decodeVector(raw string) ([]float64, error) {
	var vector []float64
	if err := json.Unmarshal([]byte(raw), &vector); err != nil {
		return nil, err
	}
	return vector, nil
}

func cosineSimilarity(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}
