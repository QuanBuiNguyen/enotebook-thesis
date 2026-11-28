package handlers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/stt"

	"github.com/gofiber/websocket/v2"
	gorillaws "github.com/gorilla/websocket"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

// PublicRealtimeHandler — một đầu WebSocket cho hệ thống ngoài (kiểu "mic của Google"):
// client gửi PCM thô, nhận về chữ đã chốt. Không tạo cuộc họp, không lưu gì.
//
//	wss://<host>/api/v1/ws/transcribe?key=<khoá API>&rate=16000[&partial=1]
//
// Client gửi BYTE âm thanh thô (PCM 16-bit little-endian, mono, đúng tần số khai ở `rate`).
// Server trả JSON: {"text": "câu vừa chốt"} / (tuỳ chọn) {"partial": "…"} / {"error": "…"}.
type PublicRealtimeHandler struct {
	db        *gorm.DB
	sttClient *stt.STTClient
	jwtSecret string
	// full — dùng lại đường TỆP cho lượt chốt: nhận dạng lại toàn bộ âm thanh phiên bằng cấu hình
	// của đường tệp (WER 8–10%, có dấu câu) thay vì ghép các cụm realtime (13–16%).
	full *PublicTranscribeHandler
}

func NewPublicRealtimeHandler(db *gorm.DB, sttClient *stt.STTClient, jwtSecret string, full *PublicTranscribeHandler) *PublicRealtimeHandler {
	return &PublicRealtimeHandler{db: db, sttClient: sttClient, jwtSecret: jwtSecret, full: full}
}

func (h *PublicRealtimeHandler) apiKeyOK(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || h.db == nil {
		return false
	}
	var key models.APIKey
	if err := h.db.Where("key_hash = ? AND revoked_at IS NULL", HashAPIKey(raw)).First(&key).Error; err != nil {
		return false
	}
	now := time.Now()
	_ = h.db.Model(&models.APIKey{}).Where("id = ?", key.ID).Update("last_used_at", now).Error
	return true
}

// mintASRToken — dịch vụ ASR chỉ kiểm chữ ký + hạn, dùng CHUNG JWT_SECRET với backend.
func (h *PublicRealtimeHandler) mintASRToken() (string, error) {
	claims := jwt.MapClaims{
		"username": "api-client",
		"exp":      time.Now().Add(2 * time.Hour).Unix(),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(h.jwtSecret))
}

// sessionMeta — cấu hình phiên gửi cho ASR. Đây là cấu hình "Realtime" của app (id 9 trong
// asr_configs), giữ nguyên để chất lượng bằng app; client KHÔNG cần biết tham số nào.
func (h *PublicRealtimeHandler) sessionMeta(rate int) map[string]any {
	return map[string]any{
		"sampleRate": rate, "language": "vi",
		"chunk_size": 3.0, "min_chunk_size": 0.6, "chunk_overlap": 0.4,
		"silence_threshold": 0.6, "vad_threshold": 0.38, "buffer_max_duration": 6.0,
		"force_commit_timeout": 2.5, "dedup_overlap": 0.5,
		"use_vad": true, "use_dedup": true, "use_postprocess": false,
		// use_enhancement: đo trên tệp 73 s, bật cho WER 11,5% so với 13,2% khi tắt.
		"use_enhancement": true,
		// Giữ tách người nói: cùng tệp, WER 9,8% (bật) so với 15,0% (tắt) — nhãn bị bỏ khi trả về,
		// nhưng ranh giới lượt giúp cắt cụm đúng hơn.
		"use_diarization": true, "diarization_interval": 8.0, "diarization_min_audio": 5.0,
		"min_speakers": 0, "max_speakers": 0,
	}
}

// buildFrame — khung dịch vụ ASR: 4 byte độ dài metadata (LE) + metadata JSON + PCM.
func buildFrame(meta map[string]any, pcm []byte) []byte {
	raw, _ := json.Marshal(meta)
	out := make([]byte, 4+len(raw)+len(pcm))
	binary.LittleEndian.PutUint32(out[:4], uint32(len(raw)))
	copy(out[4:], raw)
	copy(out[4+len(raw):], pcm)
	return out
}

// finalPass — chốt phiên bằng đường TỆP: nhận dạng lại toàn bộ âm thanh đã gom, thêm dấu câu.
// Chỉ chạy khi client gửi {"finalize": true}; mất thêm vài giây sau khi ngừng nói.
func (h *PublicRealtimeHandler) finalPass(pcm []byte, rate int, chunks []string) (string, float64, bool) {
	fallback := strings.Join(chunks, " ")
	if h.full == nil || len(pcm) < rate {
		return fallback, 0, fallback != ""
	}
	asr, err := h.full.callASRBytes(pcmToWAV(pcm, rate), "live.wav", "vi")
	if err != nil || len(asr.Results) == 0 {
		return fallback, 0, fallback != ""
	}
	item := asr.Results[0]
	text := item.Transcript
	if h.full.llmURL != "" && h.full.llmKey != "" && len(item.Segments) > 0 {
		if t, _, _ := h.full.addPunctuation(item.Segments); strings.TrimSpace(t) != "" {
			text = t
		}
	}
	if strings.TrimSpace(text) == "" {
		text = fallback
	}
	return text, item.DurationSec, true
}

// pcmToWAV — bọc PCM 16-bit mono thành WAV để dùng lại đường tệp.
func pcmToWAV(pcm []byte, rate int) []byte {
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+len(pcm)))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	_ = binary.Write(&b, binary.LittleEndian, uint32(rate))
	_ = binary.Write(&b, binary.LittleEndian, uint32(rate*2))
	_ = binary.Write(&b, binary.LittleEndian, uint16(2))
	_ = binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(pcm)))
	b.Write(pcm)
	return b.Bytes()
}

// stripFEHeader — khung kiểu FE Enote là 4 byte độ dài (LE) + metadata JSON + PCM; PCM thô thì
// giữ nguyên. Nhận ra khung FE thì cập nhật `rate` theo metadata và trả về đúng phần PCM.
func stripFEHeader(data []byte, rate *int) []byte {
	if len(data) < 4 {
		return data
	}
	metaLen := int(binary.LittleEndian.Uint32(data[:4]))
	if metaLen <= 0 || 4+metaLen > len(data) {
		return data
	}
	var m map[string]any
	if json.Unmarshal(data[4:4+metaLen], &m) != nil {
		return data
	}
	if v, ok := m["sampleRate"].(float64); ok && v > 0 {
		*rate = int(v)
	}
	return data[4+metaLen:]
}

// Stream — handler Fiber WebSocket.
func (h *PublicRealtimeHandler) Stream(c *websocket.Conn) {
	key := c.Query("key")
	if key == "" {
		key = c.Query("api_key")
	}
	// Khoá API là TUỲ CHỌN: có gửi thì phải đúng, không gửi vẫn dùng được (chỉ để thử nghiệm
	// nội bộ; mở công khai thì bật lại bắt buộc khoá).
	if key != "" && !h.apiKeyOK(key) {
		_ = c.WriteJSON(map[string]string{"error": "thiếu hoặc sai khoá API (tham số 'key')"})
		_ = c.Close()
		return
	}

	rate := 16000
	if v := c.Query("rate"); v != "" {
		switch v {
		case "8000":
			rate = 8000
		case "16000":
			rate = 16000
		case "48000":
			rate = 48000
		case "44100":
			rate = 44100
		}
	}
	wantPartial := c.Query("partial") == "1"

	// Mặc định chế độ "tìm kiếm bằng giọng nói": chờ hết câu rồi trả một lần.
	// `?mode=stream` để lấy chữ hiện dần (nhịp ~2,3 giây/cụm của engine).
	if c.Query("mode", "search") != "stream" {
		// `&silence=<ms>`: chờ bao lâu sau khi hết tiếng thì chốt câu (mặc định 600 ms).
		// Nhỏ hơn = trả lời nhanh hơn nhưng dễ cắt ngang chỗ ngập ngừng.
		silenceMS := 0
		if v := c.Query("silence"); v != "" {
			silenceMS, _ = strconv.Atoi(v)
		}
		h.voiceSearch(c, rate, silenceMS, c.Query("dbg") == "1")
		return
	}

	token, err := h.mintASRToken()
	if err != nil {
		_ = c.WriteJSON(map[string]string{"error": "không tạo được phiên nhận dạng"})
		_ = c.Close()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	py, err := h.sttClient.ConnectToPythonSTT(ctx, token)
	cancel()
	if err != nil {
		log.Printf("[public-ws] không nối được ASR: %v", err)
		_ = c.WriteJSON(map[string]string{"error": "dịch vụ nhận dạng không dùng được"})
		_ = c.Close()
		return
	}
	defer py.Close()

	// Python -> client: chỉ gửi chữ đã chốt (và partial nếu client yêu cầu).
	// Gom âm thanh (tối đa 64 MB) để chốt phiên bằng đường tệp, và gom chữ để dự phòng.
	var audio bytes.Buffer
	var chunkMu sync.Mutex
	var chunks []string
	lastWord := ""

	var writeMu sync.Mutex
	send := func(v any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = c.WriteJSON(v)
	}
	go func() {
		for {
			_, msg, err := py.ReadMessage()
			if err != nil {
				return
			}
			// Giữ NGUYÊN payload của ASR (lines[].speaker/beg/end, speakers, buffer_transcription,
			// latency_ms, idle_break…) để code FE Enote dán vào là chạy; chỉ THÊM `text` đã ghép.
			var d map[string]any
			if json.Unmarshal(msg, &d) != nil {
				continue
			}
			if e, ok := d["error"].(string); ok && e != "" {
				send(map[string]string{"error": e})
				continue
			}
			lines, _ := d["lines"].([]any)
			if len(lines) > 0 {
				parts := make([]string, 0, len(lines))
				for _, l := range lines {
					if m, ok := l.(map[string]any); ok {
						if t, ok := m["text"].(string); ok && strings.TrimSpace(t) != "" {
							parts = append(parts, strings.TrimSpace(t))
						}
					}
				}
				if len(parts) > 0 {
					// Khử lặp ở mối nối cụm: bỏ từ đầu cụm nếu trùng từ cuối cụm trước
					// (đo trên tệp 73 s: 13,2% → 12,5% WER).
					chunkMu.Lock()
					kept := make([]string, 0, len(parts))
					for _, part := range parts {
						w := strings.Fields(part)
						for len(w) > 0 && lastWord != "" &&
							strings.EqualFold(strings.Trim(w[0], ".,?!;:"), strings.Trim(lastWord, ".,?!;:")) {
							w = w[1:]
						}
						if len(w) == 0 {
							continue
						}
						lastWord = w[len(w)-1]
						kept = append(kept, strings.Join(w, " "))
					}
					if len(kept) > 0 {
						chunks = append(chunks, kept...)
						chunkMu.Unlock()
						d["text"] = strings.Join(kept, " ") // tiện ích; `lines` giữ nguyên bản ASR
						send(d)
					} else {
						chunkMu.Unlock()
					}
				}
				continue
			}
			if wantPartial {
				if b, ok := d["buffer_transcription"].(string); ok && strings.TrimSpace(b) != "" {
					send(map[string]any{"partial": b, "buffer_transcription": b})
				}
			}
		}
	}()

	// Client -> Python: client gửi byte PCM thô, ta bọc thành khung cho ASR.
	first := true
	for {
		mt, data, err := c.ReadMessage()
		if err != nil {
			break
		}
		if mt == websocket.TextMessage {
			// Text frame: {"finalize": true} để chốt, hoặc {"audio": "<base64 PCM>"} cho client
			// gửi base64 (kiểu SendBase64 của FE cũ).
			var ctrl struct {
				Finalize bool   `json:"finalize"`
				Audio    string `json:"audio"`
				Rate     int    `json:"rate"`
			}
			if json.Unmarshal(data, &ctrl) != nil {
				continue
			}
			if ctrl.Finalize {
				_ = py.WriteMessage(gorillaws.BinaryMessage,
					buildFrame(map[string]any{"finalized": true}, nil))
				time.Sleep(1500 * time.Millisecond) // chờ ASR chốt nốt cụm cuối
				chunkMu.Lock()
				snapshot := append([]string(nil), chunks...)
				chunkMu.Unlock()
				if txt, dur, ok := h.finalPass(audio.Bytes(), rate, snapshot); ok {
					send(map[string]any{"full_text": txt, "duration_sec": dur})
				}
				_ = c.Close()
				return
			}
			if ctrl.Audio != "" {
				if ctrl.Rate > 0 {
					rate = ctrl.Rate
				}
				raw, err := base64.StdEncoding.DecodeString(ctrl.Audio)
				if err != nil {
					continue
				}
				meta := map[string]any{"sampleRate": rate}
				if first {
					meta = h.sessionMeta(rate)
					first = false
				}
				if audio.Len() < 64<<20 {
					audio.Write(raw)
				}
				if err := py.WriteMessage(gorillaws.BinaryMessage, buildFrame(meta, raw)); err != nil {
					break
				}
			}
			continue
		}
		// Nhận CẢ HAI kiểu khung:
		//   a) kiểu FE Enote: 4 byte độ dài (LE) + metadata JSON + PCM
		//   b) PCM thô thuần
		// Nếu nhận ra (a) thì bóc header để lấy đúng phần PCM và tần số client khai.
		pcm := stripFEHeader(data, &rate)

		// Khung ĐẦU phải mang đủ tham số phiên (nếu chỉ có sampleRate, ASR báo
		// "min_chunk_size > max_chunk_size"); các khung sau chỉ cần sampleRate.
		meta := map[string]any{"sampleRate": rate}
		if first {
			meta = h.sessionMeta(rate)
			first = false
		}
		if audio.Len() < 64<<20 {
			audio.Write(pcm)
		}
		if err := py.WriteMessage(gorillaws.BinaryMessage, buildFrame(meta, pcm)); err != nil {
			break
		}
	}

	_ = py.WriteMessage(gorillaws.BinaryMessage, buildFrame(map[string]any{"finalized": true}, nil))
	_ = c.Close()
}
