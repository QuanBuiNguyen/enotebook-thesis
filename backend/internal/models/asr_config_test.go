package models

import "testing"

func TestEnhancementBackwardCompat(t *testing.T) {
	legacy := UserAsrConfig{UseEnhancement: true}
	if !legacy.EffectiveRealtimeEnhancement() {
		t.Fatal("legacy UseEnhancement=true phải bật enhancement realtime")
	}
	if !legacy.EffectiveFileEnhancement() {
		t.Fatal("legacy UseEnhancement=true phải bật enhancement file")
	}

	fresh := UserAsrConfig{}
	if fresh.EffectiveRealtimeEnhancement() || fresh.EffectiveFileEnhancement() {
		t.Fatal("config trống phải tắt cả hai enhancement")
	}

	webrtc := UserAsrConfig{UseWebRTCNS: true}
	if !webrtc.EffectiveRealtimeEnhancement() {
		t.Fatal("UseWebRTCNS phải bật enhancement realtime")
	}
	if webrtc.EffectiveFileEnhancement() {
		t.Fatal("UseWebRTCNS không được bật enhancement file")
	}

	spectral := UserAsrConfig{UseSpectralGating: true}
	if spectral.EffectiveRealtimeEnhancement() {
		t.Fatal("UseSpectralGating không được bật enhancement realtime")
	}
	if !spectral.EffectiveFileEnhancement() {
		t.Fatal("UseSpectralGating phải bật enhancement file")
	}
}
