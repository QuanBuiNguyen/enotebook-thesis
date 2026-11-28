package handlers

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/gofiber/websocket/v2"
)

// Chế độ "tìm kiếm bằng giọng nói" (kiểu mic Google): KHÔNG cần chữ hiện dần trong lúc nói.
// Client bấm mic, nói vài từ, ngừng nói → server cắt ở khoảng lặng và trả nguyên câu.
//
// Vì sao không dùng đường stream của engine: engine Cohere cắt khung cứng 3 giây, nhịp nhả
// chữ ~2,3 giây/cụm (đo 2026-11-10), quá chậm và quá thừa cho một câu truy vấn ngắn. Ở đây
// server tự phát hiện hết tiếng rồi gọi đường TỆP trên đúng đoạn vừa nói — vừa nhanh hơn vừa
// chính xác hơn.
const (
	// 1200 ms: đo cho thấy người nói 2 câu rồi nghỉ 0,9–1,5 s là chuyện thường; ngưỡng 600 ms
	// cắt đôi câu thành 2 truy vấn. Muốn nhanh hơn thì client truyền `&silence=600`.
	voiceSilenceMS     = 1200
	voiceMinSpeechMS   = 300  // ngắn hơn mức này thì bỏ, tránh bấm nhầm
	voiceMaxUtteranceS = 20.0 // câu dài hơn thì cắt cưỡng bức

	// Ngưỡng im lặng KHÔNG cố định: phòng có quạt/điều hoà thì nền nhiễu RMS 800–2000, ngưỡng
	// cứng 700 khiến server không bao giờ thấy im lặng (đo 2026-11-11: nhiễu RMS 1200 → không
	// cắt được câu nào). Cách làm: đo nền nhiễu ở 500 ms ĐẦU của phiên (trung vị 5 khung), rồi
	// coi là tiếng nói khi RMS > nền × 2 + 150. Trong lúc chạy, nền vẫn bám chậm theo phòng.
	voiceNoiseWindow = 25  // số khung 100 ms giữ lại để ước lượng nền nhiễu (2,5 giây)
	voiceNoiseMin    = 60.0
	voiceSpeechK     = 1.6 // nền nhiễu × 1,6 + 120: đủ tách tiếng nói khỏi quạt/điều hoà
	voiceSpeechBias  = 120.0
	voiceFloorAbs    = 400.0
)

// voiceSearch — vòng đọc khung của chế độ tìm kiếm.
func (h *PublicRealtimeHandler) voiceSearch(c *websocket.Conn, rate, silenceMS int, dbg bool) {
	if silenceMS <= 0 {
		silenceMS = voiceSilenceMS
	}
	var utt []byte
	speechFrames, silentFrames := 0, 0
	peak := 0.0 // mức to nhất trong câu hiện tại — dùng làm cổng "đã thật sự có tiếng nói"
	// Nền nhiễu ước lượng ĐỘNG: bách phân vị 25 của các khung trong 2,5 giây gần nhất. Không
	// hiệu chuẩn ở đầu phiên vì người dùng có thể nói ngay khi mở mic, và phòng có thể ồn lên
	// giữa phiên. Bách phân vị 25 bỏ qua đỉnh tiếng nói nên bám được cả hai trường hợp.
	recent := make([]float64, 0, voiceNoiseWindow)

	write := func(v any) { _ = c.WriteJSON(v) }

	// phat — nhận dạng đoạn đã gom rồi trả về client. `pcm` đã bỏ khoảng lặng ở đuôi.
	phat := func(pcm []byte) {
		if len(pcm) < rate*2*voiceMinSpeechMS/1000 {
			return
		}
		started := time.Now()
		asr, err := h.full.callASRBytes(pcmToWAV(pcm, rate), "mic.wav", "vi")
		if err != nil || len(asr.Results) == 0 {
			write(map[string]any{"error": "nhận dạng không được: " + errText(err)})
			return
		}
		text := strings.TrimSpace(asr.Results[0].Transcript)
		if text == "" {
			return
		}
		// Hình dạng GIỐNG FE Enote: `lines[]` có speaker/beg/end, `speakers[]`, `buffer_transcription`.
		// FE (web/live_transcription.html) đọc đúng các khoá này và hiển thị "Speaker X: text [beg - end]".
		// `text` là tiện ích cho client mới không cần dựng đoạn hội thoại.
		dur := asr.Results[0].DurationSec
		write(map[string]any{
			"text": text,
			"lines": []map[string]string{{
				"speaker": "SPEAKER_1",
				"text":    text,
				"beg":     feTime(0),
				"end":     feTime(dur),
			}},
			"speakers":             []map[string]string{{"speaker": "SPEAKER_1"}},
			"buffer_transcription": "",
			"duration_sec":         dur,
			"ms":                   time.Since(started).Milliseconds(),
		})
	}

	for {
		mt, data, err := c.ReadMessage()
		if err != nil {
			return
		}

		if mt == websocket.TextMessage {
			var ctrl struct {
				Finalize bool `json:"finalize"`
				Rate     int  `json:"rate"`
			}
			if json.Unmarshal(data, &ctrl) == nil {
				if ctrl.Rate > 0 {
					rate = ctrl.Rate
				}
				if ctrl.Finalize {
					if len(utt) > rate*2*voiceMinSpeechMS/1000 {
						phat(utt) // chốt nốt đoạn đang dở
					}
					_ = c.Close()
					return
				}
			}
			continue
		}

		pcm := stripFEHeader(data, &rate)
		utt = append(utt, pcm...)

		// Đo mức âm lượng của khung để biết còn nói hay đã ngừng.
		ms := len(pcm) / (rate * 2 / 1000)
		if ms <= 0 {
			ms = 100
		}
		level := rms16(pcm)

		// Cập nhật cửa sổ nền nhiễu rồi tính ngưỡng.
		if len(recent) == voiceNoiseWindow {
			copy(recent, recent[1:])
			recent[len(recent)-1] = level
		} else {
			recent = append(recent, level)
		}
		sorted := append([]float64(nil), recent...)
		sort.Float64s(sorted)
		noise := sorted[len(sorted)/4]
		if noise < voiceNoiseMin {
			noise = voiceNoiseMin
		}

		threshold := noise*voiceSpeechK + voiceSpeechBias
		if threshold < voiceFloorAbs {
			threshold = voiceFloorAbs
		}
		if level > threshold {
			speechFrames += ms
			silentFrames = 0
			if level > peak {
				peak = level
			}
		} else {
			if speechFrames > 0 {
				silentFrames += ms
			}
		}

		// Cắt khi: đã qua 500 ms hiệu chuẩn, đã từng có tiếng nói thật (đỉnh vượt ngưỡng ×1,2),
		// và im đủ lâu. Dùng ĐỈNH thay vì số khung nói: phòng ồn làm nhiều khung bị xếp nhầm
		// vào im lặng, nếu đòi đủ 300 ms "nói" thì không bao giờ cắt được.
		if dbg {
			println("[voice] lvl=", int(level), "thr=", int(threshold), "noise=", int(noise),
				"sil=", silentFrames, "sp=", speechFrames, "peak=", int(peak), "utt=", len(utt))
		}
		voiceSeen := peak > threshold*1.2
		if voiceSeen && silentFrames >= silenceMS && len(utt) > rate*2*voiceMinSpeechMS/1000 {
			// Cắt ở khoảng lặng: bỏ phần im lặng ở đuôi khỏi đoạn gửi đi nhận dạng.
			cut := len(utt) - silentFrames*(rate*2/1000)
			if cut < 0 {
				cut = len(utt)
			}
			println("[voice] CUT silent=", silentFrames, "peak=", int(peak), "thr=", int(threshold), "noise=", int(noise), "bytes=", cut)
			phat(utt[:cut])
			utt = utt[:0]
			speechFrames, silentFrames = 0, 0
			peak = 0
			continue
		}

		// Câu quá dài (người dùng quên tắt mic) — cắt cưỡng bức để không phình bộ nhớ.
		if len(utt) > 0 && float64(len(utt))/(float64(rate)*2) > voiceMaxUtteranceS {
			println("[voice] FORCE CUT len=", len(utt))
			phat(utt)
			utt = utt[:0]
			speechFrames, silentFrames = 0, 0
			peak = 0
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// feTime — định dạng mốc thời gian giống `format_time()` của server Python
// (`str(timedelta(seconds=int(s)))`): 73 giây → "0:01:13".
func feTime(sec float64) string {
	s := int(sec)
	return fmt.Sprintf("%d:%02d:%02d", s/3600, (s%3600)/60, s%60)
}

// rms16 — RMS của PCM 16-bit little-endian (thang 32768).
func rms16(pcm []byte) float64 {
	if len(pcm) < 2 {
		return 0
	}
	var sum float64
	n := len(pcm) / 2
	for i := 0; i < n; i++ {
		v := float64(int16(uint16(pcm[2*i]) | uint16(pcm[2*i+1])<<8))
		sum += v * v
	}
	return math.Sqrt(sum / float64(n))
}
