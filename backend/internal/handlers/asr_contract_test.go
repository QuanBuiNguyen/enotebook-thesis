package handlers

import (
	"cohere-stt-backend/internal/models"
	"testing"
)

func TestFileEnhancementContract(t *testing.T) {
	for _, tc := range []struct {
		legacy, web, file bool
		want              string
	}{
		{false, false, false, "false"}, {false, true, false, "false"}, {false, false, true, "true"}, {true, false, false, "true"},
	} {
		cfg := &models.UserAsrConfig{UseEnhancement: tc.legacy, UseWebRTCNS: tc.web, UseSpectralGating: tc.file}
		for _, field := range asrConfigFormFields(cfg) {
			if field.name == "use_enhancement" && field.value != tc.want {
				t.Errorf("config %+v: file enhancement=%s want %s", tc, field.value, tc.want)
			}
		}
	}
}
