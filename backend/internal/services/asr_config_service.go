package services

import (
	"cohere-stt-backend/internal/models"
	"sync"
	"time"

	"gorm.io/gorm"
)

type cacheEntry struct {
	config    *models.UserAsrConfig
	expiresAt time.Time
}

type AsrConfigService struct {
	db            *gorm.DB
	fileCache     sync.Map // map[uint]*cacheEntry
	realtimeCache sync.Map // map[uint]*cacheEntry
}

func (s *AsrConfigService) getFromCache(cache *sync.Map, key uint) *models.UserAsrConfig {
	if val, ok := cache.Load(key); ok {
		entry := val.(*cacheEntry)
		if time.Now().Before(entry.expiresAt) {
			return entry.config
		}
		cache.Delete(key)
	}
	return nil
}

func (s *AsrConfigService) setCache(cache *sync.Map, key uint, config *models.UserAsrConfig) {
	cache.Store(key, &cacheEntry{
		config:    config,
		expiresAt: time.Now().Add(5 * time.Minute),
	})
}

func (s *AsrConfigService) invalidateConfigCaches(userID uint) {
	s.fileCache.Delete(userID)
	s.realtimeCache.Delete(userID)
}

type AsrConfigInput struct {
	Name                string  `json:"name" form:"name"`
	IsDefault           bool    `json:"is_default" form:"is_default"`
	IsDefaultRealtime   bool    `json:"is_default_realtime" form:"is_default_realtime"`
	IsDefaultFile       bool    `json:"is_default_file" form:"is_default_file"`
	UseVAD              bool    `json:"use_vad" form:"use_vad"`
	UseDedup            bool    `json:"use_dedup" form:"use_dedup"`
	UseEnhancement      bool    `json:"use_enhancement" form:"use_enhancement"`
	UseWebRTCNS         bool    `json:"use_webrtc_ns" form:"use_webrtc_ns"`
	UseSpectralGating   bool    `json:"use_spectral_gating" form:"use_spectral_gating"`
	UseDiarization      bool    `json:"use_diarization" form:"use_diarization"`
	UsePostProcess      bool    `json:"use_postprocess" form:"use_postprocess"`
	UseDualModel        bool    `json:"use_dual_model" form:"use_dual_model"`
	DualModelStrategy   string  `json:"dual_model_strategy" form:"dual_model_strategy"`
	VadThreshold        float64 `json:"vad_threshold" form:"vad_threshold"`
	ChunkSize           float64 `json:"chunk_size" form:"chunk_size"`
	MinChunkSize        float64 `json:"min_chunk_size" form:"min_chunk_size"`
	ChunkOverlap        float64 `json:"chunk_overlap" form:"chunk_overlap"`
	SilenceThreshold    float64 `json:"silence_threshold" form:"silence_threshold"`
	BufferMaxDuration   float64 `json:"buffer_max_duration" form:"buffer_max_duration"`
	ForceCommitTimeout  float64 `json:"force_commit_timeout" form:"force_commit_timeout"`
	DedupOverlap        float64 `json:"dedup_overlap" form:"dedup_overlap"`
	DedupMinNgram       int     `json:"dedup_min_ngram" form:"dedup_min_ngram"`
	DedupMaxNgram       int     `json:"dedup_max_ngram" form:"dedup_max_ngram"`
	DiarizationInterval float64 `json:"diarization_interval" form:"diarization_interval"`
	DiarizationMinAudio float64 `json:"diarization_min_audio" form:"diarization_min_audio"`
	DiarizationOverlap  float64 `json:"diarization_overlap" form:"diarization_overlap"`
	MinSpeakers         int     `json:"min_speakers" form:"min_speakers"`
	MaxSpeakers         int     `json:"max_speakers" form:"max_speakers"`
	Language            string  `json:"language" form:"language"`
	PostprocessModel    string  `json:"postprocess_model" form:"postprocess_model"`
	PhraseList          string  `json:"phrase_list" form:"phrase_list"`
}

func NewAsrConfigService(db *gorm.DB) *AsrConfigService {
	return &AsrConfigService{db: db}
}

func DefaultMeetingAsrConfig(userID uint) *models.UserAsrConfig {
	return &models.UserAsrConfig{
		UserID:              userID,
		Name:                "Mặc định - Xử lý tệp",
		IsDefault:           false,
		IsDefaultFile:       true,
		UseVAD:              true,
		UseDedup:            true,
		UseSpectralGating:   true, // đo trên 30 mẫu: bật lọc phổ lợi 5,6 điểm WER
		UseEnhancement:      false,
		UseDiarization:      true,  // đo trên 30/30 mẫu: không đổi văn bản, giữ nhãn người nói
		UsePostProcess:      false, // đo trên 30 mẫu: bật tốn 3,5 điểm WER, không thêm dấu câu
		UseDualModel:        false,
		DualModelStrategy:   "cohere",
		PostprocessModel:    "tourmii",
		VadThreshold:        0.3,  // đo: 0,38 → 0,30 tốt hơn
		ChunkSize:           10.0, // đo: gộp 25s làm MẤT 10% nội dung; khung 10s: WER 17,14% → 7,59%
		MinChunkSize:        3.5,
		ChunkOverlap:        1.0, // đo: 0,4 → 1,0 tốt hơn (cùng silence_threshold)
		SilenceThreshold:    0.3, // đo: 0,5 → 0,3 tốt hơn (ngưỡng cao gộp quá nhiều đoạn nói vào một khung)
		BufferMaxDuration:   6.0,
		ForceCommitTimeout:  2.5,
		DedupOverlap:        0.5,
		DedupMinNgram:       2,
		DedupMaxNgram:       15,
		DiarizationInterval: 8.0,
		DiarizationMinAudio: 5.0,
		DiarizationOverlap:  6.0,
		MinSpeakers:         0,
		MaxSpeakers:         0,
		Language:            "vi",
	}
}

func RealtimeAsrConfig(userID uint) *models.UserAsrConfig {
	return &models.UserAsrConfig{
		UserID:              userID,
		Name:                "Realtime - Họp trực tiếp",
		IsDefault:           false,
		IsDefaultRealtime:   true,
		UseVAD:              true,
		UseDedup:            true,
		UseEnhancement:      true,
		UseWebRTCNS:         true,
		UseDiarization:      false,
		UsePostProcess:      true,
		UseDualModel:        false,
		DualModelStrategy:   "cohere",
		PostprocessModel:    "tourmii",
		VadThreshold:        0.45,
		ChunkSize:           8.0,
		MinChunkSize:        5.0,
		ChunkOverlap:        2.0,
		SilenceThreshold:    1.0,
		BufferMaxDuration:   12.0,
		ForceCommitTimeout:  6.0,
		DedupOverlap:        0.5,
		DedupMinNgram:       3,
		DedupMaxNgram:       15,
		DiarizationInterval: 6.0,
		// PHẢI ≤ DiarizationOverlap (6,0): 8 > 6 làm ASR từ chối cấu hình
		// ("buffer sau trim < min_audio ⇒ should_run luôn False") ⇒ cài mới hỏng realtime.
		DiarizationMinAudio: 5.0,
		DiarizationOverlap:  6.0,
		MinSpeakers:         0,
		MaxSpeakers:         0,
		Language:            "vi",
	}
}

func (s *AsrConfigService) ApplyMeetingRoomPreset(userID uint) (*models.UserAsrConfig, error) {
	cfg, err := s.GetDefaultRealtimeConfig(userID)
	if err != nil {
		return nil, err
	}
	cfg.VadThreshold = 0.45
	cfg.UseWebRTCNS = true
	cfg.DiarizationMinAudio = 3.0
	cfg.UseDiarization = true
	if err := s.UpdateConfig(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func HighQualityDiarizationConfig(userID uint) *models.UserAsrConfig {
	return &models.UserAsrConfig{
		UserID:              userID,
		Name:                "Chất lượng cao + Speaker",
		IsDefault:           false,
		UseVAD:              true,
		UseDedup:            true,
		UseEnhancement:      false,
		UseDiarization:      true,
		UsePostProcess:      true,
		UseDualModel:        false,
		DualModelStrategy:   "cohere",
		PostprocessModel:    "tourmii",
		VadThreshold:        0.5,
		ChunkSize:           5.0,
		MinChunkSize:        3.5,
		ChunkOverlap:        0.4,
		SilenceThreshold:    0.6,
		BufferMaxDuration:   6.0,
		ForceCommitTimeout:  2.5,
		DedupOverlap:        0.5,
		DedupMinNgram:       2,
		DedupMaxNgram:       15,
		DiarizationInterval: 15.0,
		DiarizationMinAudio: 10.0,
		DiarizationOverlap:  6.0,
		MinSpeakers:         2,
		MaxSpeakers:         4,
		Language:            "vi",
	}
}

func (s *AsrConfigService) EnsureDefaultFileConfig(userID uint) (*models.UserAsrConfig, error) {
	config, err := s.GetDefaultFileConfig(userID)
	if err == nil {
		updated := false
		if !config.IsDefaultFile {
			config.IsDefaultFile = true
			updated = true
		}
		if config.Name == "" || config.Name == "Mặc định - Họp tiếng Việt" || config.Name == "Mặc định - Ổn định tiếng Việt" {
			config.Name = "Mặc định - Xử lý tệp"
			updated = true
		}
		if config.UseDiarization {
			config.UseDiarization = false
			updated = true
		}
		if config.Language == "" {
			config.Language = "vi"
			updated = true
		}
		if config.VadThreshold == 0 {
			config.VadThreshold = 0.5
			updated = true
		}
		if config.ChunkSize == 0 {
			config.ChunkSize = 5.0
			updated = true
		}
		if config.MinChunkSize == 0 {
			config.MinChunkSize = 3.5
			updated = true
		}
		if config.MinChunkSize < 1.0 {
			config.MinChunkSize = 3.5
			updated = true
		}
		if config.ChunkOverlap == 0 {
			config.ChunkOverlap = 0.4
			updated = true
		}
		if config.SilenceThreshold == 0 {
			config.SilenceThreshold = 0.6
			updated = true
		}
		if config.BufferMaxDuration == 0 {
			config.BufferMaxDuration = 6.0
			updated = true
		}
		if config.ForceCommitTimeout == 0 {
			config.ForceCommitTimeout = 2.5
			updated = true
		}
		if config.DedupOverlap == 0 {
			config.DedupOverlap = 0.5
			updated = true
		}
		if config.DedupMinNgram == 0 {
			config.DedupMinNgram = 2
			updated = true
		}
		if config.DedupMaxNgram == 0 {
			config.DedupMaxNgram = 15
			updated = true
		}
		if config.DiarizationInterval == 0 {
			config.DiarizationInterval = 8.0
			updated = true
		}
		if config.DiarizationMinAudio == 0 {
			config.DiarizationMinAudio = 5.0
			updated = true
		}
		if config.DiarizationOverlap == 0 {
			config.DiarizationOverlap = 6.0
			updated = true
		}
		if updated {
			if err := s.UpdateConfig(config); err != nil {
				return nil, err
			}
		}
		return config, nil
	}

	config = DefaultMeetingAsrConfig(userID)
	if err := s.CreateConfig(config); err != nil {
		return nil, err
	}
	return config, nil
}

func (s *AsrConfigService) EnsureDefaultRealtimeConfig(userID uint) (*models.UserAsrConfig, error) {
	config, err := s.GetDefaultRealtimeConfig(userID)
	if err == nil {
		updated := false
		if !config.IsDefaultRealtime {
			config.IsDefaultRealtime = true
			updated = true
		}
		if config.MinChunkSize < 1.0 {
			config.MinChunkSize = 5.0
			updated = true
		}
		if config.ChunkSize == 0 {
			config.ChunkSize = 8.0
			updated = true
		}
		if config.MinChunkSize < 4.0 {
			config.MinChunkSize = 5.0
			updated = true
		}
		if config.SilenceThreshold < 1.0 {
			config.SilenceThreshold = 1.0
			updated = true
		}
		if config.BufferMaxDuration < 10.0 {
			config.BufferMaxDuration = 12.0
			updated = true
		}
		if config.ForceCommitTimeout < 4.0 {
			config.ForceCommitTimeout = 6.0
			updated = true
		}
		if config.ChunkOverlap < 1.9 {
			config.ChunkOverlap = 2.0
			updated = true
		}
		if config.DiarizationInterval > 6.5 {
			config.DiarizationInterval = 6.0
			updated = true
		}
		// Sàn này phải ≤ DiarizationOverlap (6,0), nếu không cấu hình preset không mở được phiên
		// khi người dùng bật lại tách người nói.
		if config.DiarizationMinAudio < 4.0 {
			config.DiarizationMinAudio = 5.0
			updated = true
		}
		if config.UseDiarization {
			config.UseDiarization = false
			updated = true
		}
		if updated {
			if err := s.UpdateConfig(config); err != nil {
				return nil, err
			}
		}
		return config, nil
	}

	config = RealtimeAsrConfig(userID)
	if err := s.CreateConfig(config); err != nil {
		return nil, err
	}
	return config, nil
}

func (s *AsrConfigService) EnsureHighQualityConfig(userID uint) (*models.UserAsrConfig, error) {
	var config models.UserAsrConfig
	err := s.db.Where("user_id = ? AND name = ?", userID, "Chất lượng cao + Speaker").First(&config).Error
	if err == nil {
		return &config, nil
	}

	configPtr := HighQualityDiarizationConfig(userID)
	if err := s.CreateConfig(configPtr); err != nil {
		return nil, err
	}
	return configPtr, nil
}

func (s *AsrConfigService) EnsureRealtimeConfig(userID uint) (*models.UserAsrConfig, error) {
	var config models.UserAsrConfig
	err := s.db.Where("user_id = ? AND name = ?", userID, "Realtime - Họp trực tiếp").First(&config).Error
	if err == nil {
		return &config, nil
	}

	configPtr := RealtimeAsrConfig(userID)
	if err := s.CreateConfig(configPtr); err != nil {
		return nil, err
	}
	return configPtr, nil
}

func (s *AsrConfigService) GetRealtimeConfig(userID uint) (*models.UserAsrConfig, error) {
	var config models.UserAsrConfig
	err := s.db.Where("user_id = ? AND name = ?", userID, "Realtime - Họp trực tiếp").First(&config).Error
	return &config, err
}

func (s *AsrConfigService) EnsureDefaultsForAllUsers() error {
	var users []models.User
	if err := s.db.Find(&users).Error; err != nil {
		return err
	}
	for _, user := range users {
		var count int64
		if err := s.db.Model(&models.UserAsrConfig{}).Where("user_id = ?", user.ID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := s.EnsureDefaultFileConfig(user.ID); err != nil {
			return err
		}
		if _, err := s.EnsureHighQualityConfig(user.ID); err != nil {
			return err
		}
		if _, err := s.EnsureDefaultRealtimeConfig(user.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *AsrConfigService) GetConfigs(userID uint) ([]models.UserAsrConfig, error) {
	var configs []models.UserAsrConfig
	err := s.db.Where("user_id = ?", userID).Order("created_at DESC").Find(&configs).Error
	return configs, err
}

func (s *AsrConfigService) CreateConfig(config *models.UserAsrConfig) error {
	if config.IsDefault {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ?", config.UserID).Update("is_default", false)
	}
	if config.IsDefaultRealtime {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ?", config.UserID).Update("is_default_realtime", false)
	}
	if config.IsDefaultFile {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ?", config.UserID).Update("is_default_file", false)
	}
	s.invalidateConfigCaches(config.UserID)
	return s.db.Create(config).Error
}

func (s *AsrConfigService) CreateConfigFromInput(userID uint, input *AsrConfigInput) (*models.UserAsrConfig, error) {
	normalizeAsrConfigInput(input)
	config := &models.UserAsrConfig{
		UserID:              userID,
		Name:                input.Name,
		IsDefault:           input.IsDefault,
		IsDefaultRealtime:   input.IsDefaultRealtime,
		IsDefaultFile:       input.IsDefaultFile,
		UseVAD:              input.UseVAD,
		UseDedup:            input.UseDedup,
		UseEnhancement:      input.UseEnhancement,
		UseWebRTCNS:         input.UseWebRTCNS || input.UseEnhancement,
		UseSpectralGating:   input.UseSpectralGating || input.UseEnhancement,
		UseDiarization:      input.UseDiarization,
		UsePostProcess:      input.UsePostProcess,
		UseDualModel:        input.UseDualModel,
		DualModelStrategy:   normalizeDualStrategy(input.DualModelStrategy),
		VadThreshold:        input.VadThreshold,
		ChunkSize:           input.ChunkSize,
		MinChunkSize:        input.MinChunkSize,
		ChunkOverlap:        input.ChunkOverlap,
		SilenceThreshold:    input.SilenceThreshold,
		BufferMaxDuration:   input.BufferMaxDuration,
		ForceCommitTimeout:  input.ForceCommitTimeout,
		DedupOverlap:        input.DedupOverlap,
		DedupMinNgram:       input.DedupMinNgram,
		DedupMaxNgram:       input.DedupMaxNgram,
		DiarizationInterval: input.DiarizationInterval,
		DiarizationMinAudio: input.DiarizationMinAudio,
		DiarizationOverlap:  input.DiarizationOverlap,
		MinSpeakers:         input.MinSpeakers,
		MaxSpeakers:         input.MaxSpeakers,
		Language:            input.Language,
		PostprocessModel:    normalizePostprocessModel(input.PostprocessModel),
		PhraseList:          input.PhraseList,
	}

	if config.IsDefault {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ?", userID).Update("is_default", false)
	}
	if config.IsDefaultRealtime {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ?", userID).Update("is_default_realtime", false)
	}
	if config.IsDefaultFile {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ?", userID).Update("is_default_file", false)
	}

	err := s.db.Create(config).Error
	if err == nil {
		s.invalidateConfigCaches(userID)
	}
	return config, err
}

func (s *AsrConfigService) GetConfig(id uint) (*models.UserAsrConfig, error) {
	var config models.UserAsrConfig
	err := s.db.First(&config, id).Error
	return &config, err
}

func (s *AsrConfigService) UpdateConfig(config *models.UserAsrConfig) error {
	if config.IsDefault {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ? AND id != ?", config.UserID, config.ID).Update("is_default", false)
	}
	if config.IsDefaultRealtime {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ? AND id != ?", config.UserID, config.ID).Update("is_default_realtime", false)
	}
	if config.IsDefaultFile {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ? AND id != ?", config.UserID, config.ID).Update("is_default_file", false)
	}
	s.invalidateConfigCaches(config.UserID)
	return s.db.Save(config).Error
}

func (s *AsrConfigService) UpdateConfigFromInput(id uint, input *AsrConfigInput) (*models.UserAsrConfig, error) {
	normalizeAsrConfigInput(input)
	var config models.UserAsrConfig
	if err := s.db.First(&config, id).Error; err != nil {
		return nil, err
	}

	config.Name = input.Name
	config.IsDefault = input.IsDefault
	config.IsDefaultRealtime = input.IsDefaultRealtime
	config.IsDefaultFile = input.IsDefaultFile
	config.UseVAD = input.UseVAD
	config.UseDedup = input.UseDedup
	config.UseEnhancement = input.UseEnhancement
	config.UseWebRTCNS = input.UseWebRTCNS || input.UseEnhancement
	config.UseSpectralGating = input.UseSpectralGating || input.UseEnhancement
	config.UseDiarization = input.UseDiarization
	config.UsePostProcess = input.UsePostProcess
	config.UseDualModel = input.UseDualModel
	config.DualModelStrategy = normalizeDualStrategy(input.DualModelStrategy)
	config.VadThreshold = input.VadThreshold
	config.ChunkSize = input.ChunkSize
	config.MinChunkSize = input.MinChunkSize
	config.ChunkOverlap = input.ChunkOverlap
	config.SilenceThreshold = input.SilenceThreshold
	config.BufferMaxDuration = input.BufferMaxDuration
	config.ForceCommitTimeout = input.ForceCommitTimeout
	config.DedupOverlap = input.DedupOverlap
	config.DedupMinNgram = input.DedupMinNgram
	config.DedupMaxNgram = input.DedupMaxNgram
	config.DiarizationInterval = input.DiarizationInterval
	config.DiarizationMinAudio = input.DiarizationMinAudio
	config.DiarizationOverlap = input.DiarizationOverlap
	config.MinSpeakers = input.MinSpeakers
	config.MaxSpeakers = input.MaxSpeakers
	config.Language = input.Language
	config.PostprocessModel = normalizePostprocessModel(input.PostprocessModel)
	config.PhraseList = input.PhraseList

	if config.IsDefault {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ? AND id != ?", config.UserID, config.ID).Update("is_default", false)
	}
	if config.IsDefaultRealtime {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ? AND id != ?", config.UserID, config.ID).Update("is_default_realtime", false)
	}
	if config.IsDefaultFile {
		s.db.Model(&models.UserAsrConfig{}).Where("user_id = ? AND id != ?", config.UserID, config.ID).Update("is_default_file", false)
	}

	err := s.db.Save(&config).Error
	if err == nil {
		s.invalidateConfigCaches(config.UserID)
	}
	return &config, err
}

func normalizeAsrConfigInput(input *AsrConfigInput) {
	if input.Name == "" {
		input.Name = "Cấu hình mới"
	}
	if input.Language == "" {
		input.Language = "vi"
	}
	if input.VadThreshold == 0 {
		input.VadThreshold = 0.5
	}
	if input.ChunkSize == 0 {
		input.ChunkSize = 5.0
	}
	if input.MinChunkSize == 0 {
		input.MinChunkSize = 3.5
	}
	// Ràng buộc của bộ chia khung realtime: `min_chunk_size` KHÔNG được lớn hơn `chunk_size`.
	// Bộ chia khung so `min_chunk_size` với trần (chính là `chunk_size`); cặp min > chunk bị TỪ CHỐI
	// ⇒ phiên realtime chết sau ~0,1 giây, socket đóng không kèm close frame và KHÔNG có biên bản.
	// Đo 2026-10-04: cặp 3,5/3,0 ⇒ 0/6 lượt ra biên bản; 0,6/3,0 ⇒ 6/6.
	// Xem docs/sua-quy-tac-cham-va-ab-realtime-2026-10-04.md (mục 4).
	// Không ảnh hưởng cấu hình đang giao: bộ tệp chuẩn dùng chunk 10,0 / min 3,5 (min < chunk).
	if input.MinChunkSize > input.ChunkSize {
		input.MinChunkSize = input.ChunkSize
	}
	if input.ChunkOverlap == 0 {
		input.ChunkOverlap = 0.4
	}
	if input.SilenceThreshold == 0 {
		input.SilenceThreshold = 0.6
	}
	if input.BufferMaxDuration == 0 {
		input.BufferMaxDuration = 6.0
	}
	if input.ForceCommitTimeout == 0 {
		input.ForceCommitTimeout = 2.5
	}
	if input.DedupOverlap == 0 {
		input.DedupOverlap = 0.5
	}
	if input.DedupMinNgram == 0 {
		input.DedupMinNgram = 2
	}
	if input.DedupMaxNgram == 0 {
		input.DedupMaxNgram = 15
	}
	if input.DiarizationInterval == 0 {
		input.DiarizationInterval = 8.0
	}
	if input.DiarizationMinAudio == 0 {
		input.DiarizationMinAudio = 5.0
	}
	if input.DiarizationOverlap == 0 {
		input.DiarizationOverlap = 6.0
	}
	if input.PostprocessModel == "" {
		input.PostprocessModel = "tourmii"
	}
	// PhraseList is optional; no normalization needed
}

func (s *AsrConfigService) DeleteConfig(id uint) error {
	var config models.UserAsrConfig
	if err := s.db.First(&config, id).Error; err != nil {
		return err
	}
	s.invalidateConfigCaches(config.UserID)
	return s.db.Delete(&models.UserAsrConfig{}, id).Error
}

func (s *AsrConfigService) GetDefaultConfig(userID uint) (*models.UserAsrConfig, error) {
	var config models.UserAsrConfig
	err := s.db.Where("user_id = ? AND is_default = ?", userID, true).First(&config).Error
	if err != nil {
		err = s.db.Where("user_id = ?", userID).First(&config).Error
	}
	return &config, err
}

func (s *AsrConfigService) GetDefaultFileConfig(userID uint) (*models.UserAsrConfig, error) {
	if cached := s.getFromCache(&s.fileCache, userID); cached != nil {
		return cached, nil
	}
	var config models.UserAsrConfig
	err := s.db.Where("user_id = ? AND is_default_file = ?", userID, true).First(&config).Error
	if err != nil {
		err = s.db.Where("user_id = ? AND is_default = ?", userID, true).First(&config).Error
		if err == nil {
			config.IsDefaultFile = true
			s.db.Save(&config)
			s.setCache(&s.fileCache, userID, &config)
			return &config, nil
		}
	}
	if err != nil {
		err = s.db.Where("user_id = ?", userID).First(&config).Error
	}
	if err == nil {
		s.setCache(&s.fileCache, userID, &config)
	}
	return &config, err
}

func (s *AsrConfigService) GetDefaultRealtimeConfig(userID uint) (*models.UserAsrConfig, error) {
	if cached := s.getFromCache(&s.realtimeCache, userID); cached != nil {
		return cached, nil
	}
	var config models.UserAsrConfig
	err := s.db.Where("user_id = ? AND is_default_realtime = ?", userID, true).First(&config).Error
	if err != nil {
		err = s.db.Where("user_id = ? AND name = ?", userID, "Realtime - Họp trực tiếp").First(&config).Error
	}
	if err != nil {
		// KHÔNG trả zero-value kèm error — caller bỏ qua error sẽ inject
		// use_vad=false vào phiên ghi âm → FixedChunkBuilder crash.
		return nil, err
	}
	s.setCache(&s.realtimeCache, userID, &config)
	return &config, nil
}

func (s *AsrConfigService) SetDefault(id uint) error {
	var config models.UserAsrConfig
	if err := s.db.First(&config, id).Error; err != nil {
		return err
	}

	s.db.Model(&models.UserAsrConfig{}).Where("user_id = ?", config.UserID).Update("is_default", false)
	config.IsDefault = true
	s.invalidateConfigCaches(config.UserID)
	return s.db.Save(&config).Error
}

func (s *AsrConfigService) SetDefaultFile(id uint) error {
	var config models.UserAsrConfig
	if err := s.db.First(&config, id).Error; err != nil {
		return err
	}

	s.db.Model(&models.UserAsrConfig{}).Where("user_id = ?", config.UserID).Update("is_default_file", false)
	config.IsDefaultFile = true
	s.invalidateConfigCaches(config.UserID)
	return s.db.Save(&config).Error
}

func (s *AsrConfigService) SetDefaultRealtime(id uint) error {
	var config models.UserAsrConfig
	if err := s.db.First(&config, id).Error; err != nil {
		return err
	}

	s.db.Model(&models.UserAsrConfig{}).Where("user_id = ?", config.UserID).Update("is_default_realtime", false)
	config.IsDefaultRealtime = true
	s.invalidateConfigCaches(config.UserID)
	return s.db.Save(&config).Error
}

func normalizeDualStrategy(strategy string) string {
	valid := map[string]bool{"cohere": true, "gipformer": true, "dual_cohere": true, "dual_auto": true}
	if !valid[strategy] {
		return "cohere"
	}
	return strategy
}

func normalizePostprocessModel(model string) string {
	valid := map[string]bool{"vibert": true, "tourmii": true}
	if !valid[model] {
		return "tourmii"
	}
	return model
}
