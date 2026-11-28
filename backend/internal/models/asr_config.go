package models

import "time"

type UserAsrConfig struct {
	ID                uint   `gorm:"primaryKey" json:"id"`
	UserID            uint   `gorm:"not null" json:"user_id"`
	Name              string `gorm:"default:'Mặc định'" json:"name"`
	IsDefault         bool   `gorm:"default:false" json:"is_default"`
	IsDefaultRealtime bool   `gorm:"default:false" json:"is_default_realtime"`
	IsDefaultFile     bool   `gorm:"default:false" json:"is_default_file"`

	// Audio Processing Flags
	UseVAD            bool   `gorm:"default:true" json:"use_vad"`
	UseDedup          bool   `gorm:"default:true" json:"use_dedup"`
	UseEnhancement    bool   `gorm:"default:false" json:"use_enhancement"`
	UseWebRTCNS       bool   `gorm:"default:false" json:"use_webrtc_ns"`
	UseSpectralGating bool   `gorm:"default:false" json:"use_spectral_gating"`
	UseDiarization    bool   `gorm:"default:true" json:"use_diarization"`
	UsePostProcess    bool   `gorm:"default:false" json:"use_postprocess"`
	UseDualModel      bool   `gorm:"default:false" json:"use_dual_model"`
	DualModelStrategy string `gorm:"default:'cohere'" json:"dual_model_strategy"`
	PostprocessModel  string `gorm:"default:'tourmii'" json:"postprocess_model"`

	// Processing Parameters
	VadThreshold       float64 `gorm:"default:0.38" json:"vad_threshold"`
	ChunkSize          float64 `gorm:"default:3.0" json:"chunk_size"`
	MinChunkSize       float64 `gorm:"default:0.6" json:"min_chunk_size"`
	ChunkOverlap       float64 `gorm:"default:0.4" json:"chunk_overlap"`
	SilenceThreshold   float64 `gorm:"default:0.5" json:"silence_threshold"`
	BufferMaxDuration  float64 `gorm:"default:6.0" json:"buffer_max_duration"`
	ForceCommitTimeout float64 `gorm:"default:2.5" json:"force_commit_timeout"`
	DedupOverlap       float64 `gorm:"default:0.5" json:"dedup_overlap"`
	DedupMinNgram      int     `gorm:"default:2" json:"dedup_min_ngram"`
	DedupMaxNgram      int     `gorm:"default:15" json:"dedup_max_ngram"`

	// Diarization Parameters
	DiarizationInterval float64 `gorm:"default:8.0" json:"diarization_interval"`
	DiarizationMinAudio float64 `gorm:"default:5.0" json:"diarization_min_audio"`
	DiarizationOverlap  float64 `gorm:"default:6.0" json:"diarization_overlap"`
	MinSpeakers         int     `gorm:"default:0" json:"min_speakers"`
	MaxSpeakers         int     `gorm:"default:0" json:"max_speakers"`

	// Language
	Language string `gorm:"default:'vi'" json:"language"`

	// Phrase List (comma-separated proper nouns for runtime correction)
	PhraseList string `gorm:"type:text" json:"phrase_list"`

	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (c UserAsrConfig) EffectiveRealtimeEnhancement() bool {
	return c.UseEnhancement || c.UseWebRTCNS
}

func (c UserAsrConfig) EffectiveFileEnhancement() bool {
	return c.UseEnhancement || c.UseSpectralGating
}
