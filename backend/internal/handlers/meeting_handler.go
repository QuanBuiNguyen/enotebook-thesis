package handlers

import (
	"archive/zip"
	"bytes"
	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"
	"cohere-stt-backend/internal/stt"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	htmlpkg "html"
	"io"
	"log"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"github.com/gofiber/websocket/v2"
	gorillaws "github.com/gorilla/websocket"
)

type MeetingHandler struct {
	service          *services.MeetingService
	sttClient        *stt.STTClient
	asrConfigService *services.AsrConfigService
	aiService        *services.AIService
	speakerMemory    *services.SpeakerMemoryService
	fileService      *services.FileService
	httpClient       *http.Client
	pollClient       *http.Client
	roomHub          *RoomHub
	// jobQueue — hàng đợi tác vụ nền có trần (W05). Có thể để nil (test, hoặc khi chưa
	// nối) thì việc nền chạy bằng goroutine rời như trước.
	jobQueue *services.BoundedQueue
	// db — chỉ dùng cho bảng đếm lượt bấm có hạn (dụng cụ tạm, xem ui_click_handler.go).
	db *gorm.DB
}

// SetJobQueue — nối hàng đợi nền có trần vào handler (gọi lúc khởi động).
func (h *MeetingHandler) SetJobQueue(queue *services.BoundedQueue) { h.jobQueue = queue }

// SetDB — nối CSDL cho bảng đếm lượt bấm (gọi lúc khởi động).
func (h *MeetingHandler) SetDB(db *gorm.DB) { h.db = db }

// enqueueBackground — gửi việc nền qua hàng đợi có trần.
//
// Vì sao không dùng thẳng `go func()`: mỗi việc nền giữ segments/transcript trong bộ nhớ,
// nên số goroutine tỉ lệ với số yêu cầu — một đợt tải lớn làm phình bộ nhớ và dồn GPU. Khi
// hàng đợi đầy thì việc bị TỪ CHỐI (có mã máy đọc được + số liệu tải) chứ không xếp thêm.
// Bản ghi đã lưu vẫn là nguồn sự thật nên không mất dữ liệu: người dùng bấm "GỌI LẠI AI"
// trên màn hình chi tiết để chạy lại phần tóm tắt.
func (h *MeetingHandler) enqueueBackground(name string, job func(ctx context.Context) error) {
	if h.jobQueue == nil {
		go func() {
			if err := job(context.Background()); err != nil {
				log.Printf("Việc nền %s lỗi: %v", name, err)
			}
		}()
		return
	}
	if err := h.jobQueue.Submit(context.Background(), services.Job{Name: name, Run: job}); err != nil {
		var queueErr *services.QueueError
		if errors.As(err, &queueErr) {
			log.Printf("Việc nền %s bị từ chối [%s]: %s (đang chạy %d/%d, đang chờ %d/%d)",
				name, queueErr.Code, queueErr.Reason,
				queueErr.Running, queueErr.MaxRunning, queueErr.Pending, queueErr.MaxPending)
			return
		}
		log.Printf("Việc nền %s bị từ chối: %v", name, err)
	}
}

// WS Go->Python: deadline đọc dài cho họp im lặng lâu, nhưng ping định kỳ
// đảm bảo connection chết thật (mạng đứt) vẫn bị phát hiện đúng hạn.
const (
	sttReadDeadline = 5 * time.Minute
	sttPingInterval = 30 * time.Second
)

type dashboardMetrics struct {
	TotalMeetings   int
	TotalDuration   time.Duration
	StorageBytes    int64
	ActivityLabels  []string
	ActivityCounts  []int
	StatusLabels    []string
	StatusCounts    []int
	CompletedCount  int
	ProcessingCount int
	PendingCount    int
	FailedCount     int
}

type correctionDatasetRow struct {
	ID            string   `json:"id"`
	MeetingID     uint     `json:"meeting_id"`
	TranscriptID  uint     `json:"transcript_id"`
	CorrectionID  uint     `json:"correction_id"`
	SegmentIndex  *int     `json:"segment_index,omitempty"`
	Speaker       string   `json:"speaker,omitempty"`
	Start         *float64 `json:"start,omitempty"`
	End           *float64 `json:"end,omitempty"`
	OriginalText  string   `json:"original_text"`
	CorrectedText string   `json:"corrected_text"`
	ErrorType     string   `json:"error_type,omitempty"`
	DeltaChars    int      `json:"delta_chars"`
	DeltaWords    int      `json:"delta_words"`
	WER           float64  `json:"wer"`
	CER           float64  `json:"cer"`
	CreatedAt     string   `json:"created_at"`
}

func NewMeetingHandler(service *services.MeetingService, sttClient *stt.STTClient, asrConfigService *services.AsrConfigService, aiService *services.AIService, speakerMemory *services.SpeakerMemoryService, fileService *services.FileService) *MeetingHandler {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		IdleConnTimeout: 90 * time.Second,
	}
	return &MeetingHandler{
		service:          service,
		sttClient:        sttClient,
		asrConfigService: asrConfigService,
		speakerMemory:    speakerMemory,
		aiService:        aiService,
		fileService:      fileService,
		httpClient:       &http.Client{Transport: tr, Timeout: 300 * time.Second},
		pollClient:       &http.Client{Transport: tr.Clone(), Timeout: 10 * time.Second},
		roomHub:          NewRoomHub(),
	}
}

// StreamTranscription là WebSocket handler để trung chuyển audio từ Browser sang Python STT
func (h *MeetingHandler) StreamTranscription(c *websocket.Conn) {
	userID := websocketLocalUint(c, "user_id", 1)
	orgID := websocketLocalUint(c, "org_id", 1)
	role := "member"
	if rawRole, ok := c.Locals("role").(string); ok && rawRole != "" {
		role = rawRole
	}

	meetingIDStr := c.Query("meeting_id", "1")
	meetingIDUint, parseErr := strconv.ParseUint(meetingIDStr, 10, 32)
	meetingID := uint(meetingIDUint)

	// ── W11 — theo dõi phiên thu âm: đo mất/trùng gói và lệch thời gian ──
	// Số liệu được ghi lại khi phiên kết thúc (mọi đường thoát) và tra cứu được qua
	// GET /api/recordings/sessions. Không có số thứ tự ⇒ chế độ cũ, không bao giờ bỏ gói.
	recSession := services.NewRecordingSession("", meetingID, userID)
	droppedLogged := 0
	defer func() {
		stats := recSession.Snapshot()
		services.RecordRecordingSession(stats)
		if stats.ChunksReceived > 0 {
			log.Printf("[rec] %s", recSession.LogLine())
		}
	}()

	// ── Manual speaker turn state (đồng bộ giữa 2 goroutine read) ──
	var turnMu sync.Mutex
	activeSpeaker := ""      // speaker OVERRIDE manual; rỗng = chế độ tự động (diarization)
	currentTurnSpeaker := "" // label người nói thật của turn hiện tại (manual=tên, auto=SPEAKER_N)
	currentTurnID := uint(0)
	currentTurnText := strings.Builder{}

	// Auto diarization turn tracking: speaker label gần nhất Python báo để
	// phát hiện ranh giới lượt nói tự động (không cần host bấm chuyển mic).
	lastAutoSpeaker := ""

	// pythonConn được tạo sau nhưng closure handleSpeakerChange cần ghi frame
	// turn_boundary sang Python — biến dùng chung + mutex bảo vệ truy cập.
	var connMu sync.Mutex
	var pythonConn *gorillaws.Conn

	// Ghi lên pythonConn từ 3 nơi (audio loop, turn_boundary, ping ticker)
	// nên phải tuần tự hóa — gorilla cấm write đồng thời trên 1 conn.
	var pythonWriteMu sync.Mutex

	// Gorilla WS không cho ghi đồng thời trên 1 conn: goroutine đọc Python
	// và vòng lặp chính đều ghi về browser nên phải tuần tự hóa.
	var browserWriteMu sync.Mutex

	// ── Buffered transcript persistence ──
	// Mỗi line KHÔNG UPDATE full transcript nữa (O(n²) I/O với họp dài):
	// gom batch trong memory, flush theo ngưỡng số line / định kỳ / khi ngắt.
	const (
		transcriptFlushLines    = 16
		transcriptFlushInterval = 3 * time.Second
	)
	type pendingLineT struct{ text, seg string }
	var (
		pendingBufMu        sync.Mutex
		pendingLines        []pendingLineT
		pendingSpeakersJson string
		flushMu             sync.Mutex
	)

	flushPending := func() {
		flushMu.Lock()
		defer flushMu.Unlock()
		pendingBufMu.Lock()
		lines := pendingLines
		spk := pendingSpeakersJson
		pendingLines = nil
		pendingSpeakersJson = ""
		pendingBufMu.Unlock()
		if len(lines) == 0 {
			return
		}
		var rawSegs []json.RawMessage
		var textB strings.Builder
		for i, l := range lines {
			if i > 0 {
				textB.WriteString(" ")
			}
			textB.WriteString(l.text)
			trimmed := strings.TrimSpace(l.seg)
			if strings.HasPrefix(trimmed, "[") {
				var arr []json.RawMessage
				if json.Unmarshal([]byte(trimmed), &arr) == nil && len(arr) > 0 {
					rawSegs = append(rawSegs, arr...)
					continue
				}
			}
			rawSegs = append(rawSegs, json.RawMessage(trimmed))
		}
		segsJson, err := json.Marshal(rawSegs)
		if err != nil {
			log.Printf("Flush transcript meeting=%d: marshal segments: %v", meetingID, err)
			return
		}
		if err := h.service.UpdateTranscript(meetingID, textB.String(), string(segsJson), spk); err != nil {
			log.Printf("Flush transcript meeting=%d: %v", meetingID, err)
		}
	}
	defer flushPending()

	queueLine := func(text, seg, speakers string) {
		pendingBufMu.Lock()
		pendingLines = append(pendingLines, pendingLineT{text, seg})
		if speakers != "" {
			pendingSpeakersJson = speakers
		}
		shouldFlush := len(pendingLines) >= transcriptFlushLines
		pendingBufMu.Unlock()
		if shouldFlush {
			flushPending()
		}
	}

	// Secretary pulse debounce: tối thiểu 10 phút giữa 2 lần gọi AI
	var lastPulseMu sync.Mutex
	lastPulseAt := time.Time{}

	runSecretaryPulse := func(meetingID uint, userID, orgID uint, role string) {
		lastPulseMu.Lock()
		if time.Since(lastPulseAt) < 10*time.Minute {
			lastPulseMu.Unlock()
			return
		}
		lastPulseAt = time.Now() // đặt trước khi gọi để burst không lặp
		lastPulseMu.Unlock()

		go func() {
			if h.aiService == nil {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			summaries, err := h.service.GetTurnSummaries(meetingID)
			if err != nil || len(summaries) == 0 {
				return
			}
			meeting, err := h.service.GetMeetingByID(meetingID, userID, orgID, role)
			if err != nil {
				return
			}
			insights, err := h.aiService.AnalyzeMeetingPulse(ctx, meeting.UserID, meeting.Title, strings.Join(summaries, "\n"))
			if err != nil {
				log.Printf("Secretary pulse failed meeting=%d: %v", meetingID, err)
				return
			}
			for _, ins := range insights {
				saved, err := h.service.SaveInsight(meetingID, ins.Kind, ins.Text)
				if err != nil {
					continue
				}
				msg, _ := json.Marshal(fiber.Map{
					"type": "secretary_insight",
					"kind": saved.Kind,
					"text": saved.Text,
				})
				h.roomHub.broadcastToViewers(meetingID, msg)
				browserWriteMu.Lock()
				c.WriteMessage(websocket.TextMessage, msg)
				browserWriteMu.Unlock()
			}
		}()
	}

	// ── Voiceprint auto-attribution (auto mode) ──
	// Cache label→tên thật per connection: FindSimilar chỉ gọi lần đầu gặp
	// label, Chroma down thì cache kết quả âm để không retry mỗi message.
	var (
		voiceprintMu    sync.Mutex
		voiceprintCache = make(map[string]string) // label -> DisplayName ("" = không match)
	)
	resolveSpeakerLabel := func(label string, vector []float64) string {
		if label == "" || len(vector) == 0 {
			return ""
		}
		voiceprintMu.Lock()
		cached, ok := voiceprintCache[label]
		voiceprintMu.Unlock()
		if ok {
			return cached
		}
		resolved := ""
		if h.speakerMemory != nil {
			if match, err := h.speakerMemory.FindSimilar(orgID, vector, services.DefaultSpeakerSimilarityThreshold); err == nil && match != nil {
				resolved = match.Profile.DisplayName
			}
		}
		voiceprintMu.Lock()
		voiceprintCache[label] = resolved
		voiceprintMu.Unlock()
		return resolved
	}

	closeTurn := func() {
		turnMu.Lock()
		turnID := currentTurnID
		turnText := currentTurnText.String()
		speaker := currentTurnSpeaker
		currentTurnID = 0
		currentTurnSpeaker = ""
		currentTurnText.Reset()
		turnMu.Unlock()

		if turnID == 0 {
			return
		}
		if err := h.service.CloseTurn(turnID, turnText); err != nil {
			log.Printf("CloseTurn meeting=%d turn=%d: %v", meetingID, turnID, err)
			return
		}

		// Phase 2: tóm tắt per-turn bất đồng bộ — không chặn luồng audio.
		if h.aiService == nil || strings.TrimSpace(turnText) == "" || len(strings.Fields(turnText)) < 12 {
			return
		}
		go func(turnID uint, speaker, text string) {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			meeting, err := h.service.GetMeetingByID(meetingID, userID, orgID, role)
			if err != nil {
				return
			}
			summary, err := h.aiService.SummarizeTurn(ctx, meeting.UserID, speaker, meeting.Title, text)
			if err != nil {
				log.Printf("Turn summary failed meeting=%d turn=%d: %v", meetingID, turnID, err)
				return
			}
			if summary == "" {
				return
			}
			if err := h.service.SetTurnSummary(turnID, summary); err != nil {
				log.Printf("Save turn summary failed meeting=%d turn=%d: %v", meetingID, turnID, err)
			} else {
				log.Printf("Turn summarized meeting=%d turn=%d speaker=%s", meetingID, turnID, speaker)
				// Push summary realtime tới host + viewers
				sumMsg, _ := json.Marshal(fiber.Map{
					"type":    "turn_summary",
					"turn_id": turnID,
					"speaker": speaker,
					"summary": summary,
				})
				h.roomHub.broadcastToViewers(meetingID, sumMsg)
				browserWriteMu.Lock()
				c.WriteMessage(websocket.TextMessage, sumMsg)
				browserWriteMu.Unlock()

				// Secretary pulse: mỗi 4 turn summaries, debounce 10 phút
				if count, err := h.service.CountTurnSummaries(meetingID); err == nil && count > 0 && count%4 == 0 {
					runSecretaryPulse(meetingID, userID, orgID, role)
				}
			}
		}(turnID, speaker, turnText)
	}
	defer closeTurn()

	openTurn := func(speakerName string) error {
		turnMu.Lock()
		defer turnMu.Unlock()
		turn, err := h.service.OpenTurn(meetingID, speakerName)
		if err != nil {
			return err
		}
		currentTurnID = turn.ID
		currentTurnSpeaker = speakerName
		currentTurnText.Reset()
		return nil
	}

	// openAutoTurn: mở turn ở chế độ tự động (diarization). Đóng turn cũ trước
	// rồi mở turn mới với label diarization; KHÔNG đổi activeSpeaker (vẫn auto).
	openAutoTurn := func(speakerLabel string) error {
		closeTurn()
		return openTurn(speakerLabel)
	}

	appendTurnText := func(text string) {
		turnMu.Lock()
		defer turnMu.Unlock()
		if currentTurnID != 0 && text != "" {
			if currentTurnText.Len() > 0 {
				currentTurnText.WriteString(" ")
			}
			currentTurnText.WriteString(text)
		}
	}

	// handleSpeakerChange — xử lý TEXT frame từ browser: đóng turn cũ,
	// mở turn mới, báo Python force-commit pending text.
	handleSpeakerChange := func(msg []byte) error {
		if parseErr != nil || meetingID == 0 {
			return fmt.Errorf("invalid meeting_id: %s", meetingIDStr)
		}
		if _, err := h.service.GetMeetingForEdit(meetingID, userID, orgID, role); err != nil {
			return fmt.Errorf("meeting %d not accessible: %w", meetingID, err)
		}
		var ctrl struct {
			Type        string `json:"type"`
			SpeakerName string `json:"speaker_name"`
		}
		if err := json.Unmarshal(msg, &ctrl); err != nil {
			return err
		}
		speakerName := htmlpkg.EscapeString(strings.TrimSpace(ctrl.SpeakerName))
		if speakerName == "" {
			return fmt.Errorf("empty speaker_name")
		}

		// Đóng turn trước (nếu có), mở turn mới
		closeTurn()
		if err := openTurn(speakerName); err != nil {
			return err
		}

		turnMu.Lock()
		activeSpeaker = speakerName
		turnMu.Unlock()

		// Báo Python: force-commit pending tokens + gắn speaker override
		meta, _ := json.Marshal(map[string]interface{}{
			"turn_boundary": true,
			"speaker_name":  speakerName,
			"user_id":       userID,
			"org_id":        orgID,
		})
		frame := make([]byte, 4+len(meta))
		binary.LittleEndian.PutUint32(frame[:4], uint32(len(meta)))
		copy(frame[4:], meta)

		// Gửi frame turn_boundary sang Python (nil-check: conn có thể đã chết).
		// Lỗi notify KHÔNG chặn ACK/broadcast: turn DB vẫn hợp lệ, audio vẫn
		// stream bình thường — chỉ mất force-commit pending tokens ở Python.
		connMu.Lock()
		sttConn := pythonConn
		connMu.Unlock()
		if sttConn != nil {
			pythonWriteMu.Lock()
			err := sttConn.WriteMessage(websocket.BinaryMessage, frame)
			pythonWriteMu.Unlock()
			if err != nil {
				log.Printf("Notify STT turn boundary failed (meeting %d): %v", meetingID, err)
			}
		}

		// ACK cho browser (ghi tuần tự qua mutex — goroutine đọc Python cũng ghi)
		ackMsg, _ := json.Marshal(fiber.Map{
			"type":    "speaker_changed",
			"speaker": speakerName,
			"viewers": h.roomHub.viewerCount(meetingID),
		})
		browserWriteMu.Lock()
		err := c.WriteMessage(websocket.TextMessage, ackMsg)
		browserWriteMu.Unlock()
		if err != nil {
			return err
		}

		// Viewers cũng cần biết host vừa chuyển mic
		h.roomHub.broadcastToViewers(meetingID, ackMsg)
		return nil
	}

	// 1. Kết nối tới Python STT Service
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Pass JWT token to Python ASR for authentication
	token := c.Query("token")

	sttConn, err := h.sttClient.ConnectToPythonSTT(ctx, token)
	if err != nil {
		log.Printf("Failed to connect to Python STT: %v", err)
		c.WriteJSON(fiber.Map{"error": "STT service unavailable"})
		return
	}
	connMu.Lock()
	pythonConn = sttConn
	connMu.Unlock()
	defer sttConn.Close()

	// Kênh để dừng các goroutine
	done := make(chan struct{})
	defer close(done)

	// Flush transcript buffer định kỳ — đảm bảo DB không quá stale
	// kể cả khi lưu lượng line thưa.
	go func() {
		ticker := time.NewTicker(transcriptFlushInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				flushPending()
			}
		}
	}()

	// Ping Python STT định kỳ: giữ connection sống khi họp im lặng
	// (deadline đọc chỉ được gia hạn khi nhận pong/ping/data về).
	go func() {
		ticker := time.NewTicker(sttPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				connMu.Lock()
				sttConn := pythonConn
				connMu.Unlock()
				if sttConn == nil {
					continue
				}
				pythonWriteMu.Lock()
				err := sttConn.WriteControl(gorillaws.PingMessage, nil, time.Now().Add(10*time.Second))
				pythonWriteMu.Unlock()
				if err != nil {
					log.Printf("Ping Python STT failed: %v", err)
				}
			}
		}
	}()

	// Reconnect seed: tail text phiên trước (đã flush định kỳ vào DB) được
	// forward sang Python ở frame đầu tiên để dedup khử phần lặp khi ASR
	// phát lại đoạn đang nói dở sau khi stream nối lại.
	resumeSeeded := false
	var resumeText string
	if parseErr == nil && meetingID > 0 {
		var t models.Transcript
		if err := h.service.GetDB().Where("meeting_id = ?", meetingID).First(&t).Error; err == nil {
			words := strings.Fields(t.Text)
			if len(words) > 0 {
				if len(words) > 50 {
					words = words[len(words)-50:]
				}
				resumeText = strings.Join(words, " ")
			}
		}
	}

	// 2. Goroutine: Đọc kết quả từ Python STT -> gửi về Browser
	go func() {
		defer cancel()
		// Read deadline dài (họp có thể im lặng rất lâu) nhưng KHÔNG cứng:
		// ping định kỳ từ Go + pong/ping nhận về đều gia hạn deadline,
		// nên connection chết thật (mạng đứt) vẫn bị phát hiện.
		if err := pythonConn.SetReadDeadline(time.Now().Add(sttReadDeadline)); err != nil {
			log.Printf("Không đặt được hạn đọc cho phiên STT: %v", err)
		}
		pythonConn.SetPongHandler(func(string) error {
			return pythonConn.SetReadDeadline(time.Now().Add(sttReadDeadline))
		})
		// Ghi đè handler mặc định: vẫn phải trả Pong (uvicorn đóng connection
		// nếu thiếu Pong trong ws_ping_timeout) + gia hạn deadline đọc.
		pythonConn.SetPingHandler(func(appData string) error {
			_ = pythonConn.WriteControl(gorillaws.PongMessage, []byte(appData), time.Now().Add(10*time.Second))
			return pythonConn.SetReadDeadline(time.Now().Add(sttReadDeadline))
		})

		for {
			select {
			case <-done:
				return
			default:
				msgType, msg, err := pythonConn.ReadMessage()
				if err != nil {
					log.Printf("Python STT closed: %v", err)
					return
				}

				if err := pythonConn.SetReadDeadline(time.Now().Add(sttReadDeadline)); err != nil {
					log.Printf("Không gia hạn được hạn đọc phiên STT: %v", err)
				}

				// Parse tin nhắn và lưu vào DB nếu là finalized text
				var data struct {
					Lines []struct {
						Text    string `json:"text"`
						Speaker string `json:"speaker"`
						Beg     string `json:"beg"`
						End     string `json:"end"`
					} `json:"lines"`
					Speakers         []interface{} `json:"speakers"`
					RecordID         string        `json:"record_id"`
					AutoTurnBoundary bool          `json:"auto_turn_boundary"`
					AutoSpeaker      string        `json:"auto_speaker"`
				}

				if err := json.Unmarshal(msg, &data); err != nil {
					// Không parse được → forward nguyên bản tới browser (best effort)
				} else {
					// ── Auto diarization turn boundary ──
					// Python báo đổi người nói tự động. Chỉ xử lý khi đang ở chế
					// độ auto (activeSpeaker == ""). Đóng turn cũ + mở turn mới
					// bằng label diarization, rồi để turn text tích luỹ như manual.
					turnMu.Lock()
					isAuto := activeSpeaker == ""
					turnMu.Unlock()
					if isAuto && data.AutoTurnBoundary && data.AutoSpeaker != "" && data.AutoSpeaker != lastAutoSpeaker {
						lastAutoSpeaker = data.AutoSpeaker
						// Mở turn với tên label diarization (SPEAKER_N); voiceprint
						// attribution bên dưới sẽ map label → tên thật nếu enrolled.
						if err := openAutoTurn(data.AutoSpeaker); err != nil {
							log.Printf("auto turn open meeting=%d speaker=%s: %v", meetingID, data.AutoSpeaker, err)
						} else {
							log.Printf("auto turn boundary meeting=%d speaker=%s", meetingID, data.AutoSpeaker)
						}
					}

					if len(data.Lines) > 0 {
						meetingIDStr := c.Query("meeting_id", "1")
						meetingIDUint, parseErr := strconv.ParseUint(meetingIDStr, 10, 32)
						if parseErr != nil || meetingIDUint == 0 {
							log.Printf("Invalid meeting_id: %s", meetingIDStr)
							goto forwardMsg
						}
						meetingID := uint(meetingIDUint)
						if _, err := h.service.GetMeetingForEdit(meetingID, userID, orgID, role); err != nil {
							log.Printf("Skip transcript save for inaccessible meeting %d: %v", meetingID, err)
							goto forwardMsg
						}

						// Voiceprint auto-attribution: chỉ auto mode (không override).
						// Match embedding pyannote gửi kèm vào SpeakerProfile đã enroll
						// để thay SPEAKER_x bằng tên thật; không match giữ nguyên label.
						turnMu.Lock()
						override := activeSpeaker
						turnMu.Unlock()
						if override == "" && len(data.Speakers) > 0 && len(data.Lines) > 0 {
							var lines []lineLike
							if raw, err := json.Marshal(data.Lines); err == nil && json.Unmarshal(raw, &lines) == nil {
								if applyVoiceprintAttribution(lines, data.Speakers, resolveSpeakerLabel) {
									if edited, err := json.Marshal(struct {
										Lines    []lineLike    `json:"lines"`
										Speakers []interface{} `json:"speakers"`
										RecordID string        `json:"record_id"`
									}{Lines: lines, Speakers: data.Speakers, RecordID: data.RecordID}); err == nil {
										msg = edited
									}
								}
							}
						}

						// Manual mode: ghi đè speaker label bằng tên thật + tích luỹ turn text
						if override != "" {
							for i := range data.Lines {
								data.Lines[i].Speaker = override
							}
							// Forward msg đã chỉnh speaker cho browser
							if edited, err := json.Marshal(data); err == nil {
								msg = edited
							}
						}

						speakers := data.Speakers

						if len(speakers) == 0 {
							seenSpeakers := make(map[string]bool)
							for _, line := range data.Lines {
								if line.Speaker != "" && !seenSpeakers[line.Speaker] {
									seenSpeakers[line.Speaker] = true
									speakers = append(speakers, map[string]interface{}{"speaker": line.Speaker})
								}
							}
						}

						speakersJson, err := json.Marshal(speakers)
						if err != nil {
							log.Printf("Failed to marshal speakers: %v", err)
							goto forwardMsg
						}

						for _, line := range data.Lines {
							// Python gửi beg/end dạng "H:MM:SS" (str(timedelta)); models.Segment
							// cần start/end float64 giây — chuyển đổi để GetMeetingDetail parse được.
							seg := map[string]interface{}{
								"text":    line.Text,
								"speaker": line.Speaker,
								"start":   clockToSeconds(line.Beg),
								"end":     clockToSeconds(line.End),
							}
							segmentsJson, err := json.Marshal(seg)
							if err != nil {
								log.Printf("Failed to marshal segment: %v", err)
								continue
							}
							queueLine(line.Text, string(segmentsJson), string(speakersJson))
							appendTurnText(line.Text)
						}
						h.saveSpeakers(meetingID, speakers)
					}
				}

			forwardMsg:

				browserWriteMu.Lock()
				err = c.WriteMessage(msgType, msg)
				browserWriteMu.Unlock()
				if err != nil {
					log.Printf("Write to browser error: %v", err)
					return
				}

				// Room broadcast: viewers nhận cùng message đã chỉnh speaker
				h.roomHub.broadcastToViewers(meetingID, msg)
			}
		}
	}()

	// 3. Vòng lặp chính: Đọc audio từ Browser -> gửi sang Python STT
	for {
		select {
		case <-done:
			return
		default:
			msgType, msg, err := c.ReadMessage()
			if err != nil {
				log.Printf("Read from browser error: %v", err)
				return
			}

			// Control channel: TEXT frame {type:"speaker_change"} — xử lý tại Go,
			// KHÔNG forward Python (Python chỉ nhận binary audio frames).
			if msgType == websocket.TextMessage {
				var ctrl struct {
					Type string `json:"type"`
				}
				if json.Unmarshal(msg, &ctrl) == nil && ctrl.Type == "speaker_change" {
					if err := handleSpeakerChange(msg); err != nil {
						log.Printf("speaker_change error: %v", err)
						errMsg, _ := json.Marshal(fiber.Map{"type": "error", "error": err.Error()})
						browserWriteMu.Lock()
						c.WriteMessage(websocket.TextMessage, errMsg)
						browserWriteMu.Unlock()
					}
					continue
				}
				// TEXT frame khác: bỏ qua (protocol chỉ dùng binary cho audio)
				continue
			}

			// Intercept binary frames to inject ASR config flags
			if msgType == websocket.BinaryMessage && len(msg) >= 4 {
				metadataLen := binary.LittleEndian.Uint32(msg[:4])
				if len(msg) >= int(4+metadataLen) {
					metadataBytes := msg[4 : 4+metadataLen]
					audioBytes := msg[4+metadataLen:]

					var metadata map[string]interface{}
					if err := json.Unmarshal(metadataBytes, &metadata); err == nil {
						// Get user config from query param or default
						// FETCH FRESH CONFIG ON EVERY FRAME to pick up changes immediately
						var asrConfig *models.UserAsrConfig

						if configIDStr := c.Query("config_id"); configIDStr != "" {
							if id, err := strconv.Atoi(configIDStr); err == nil {
								if cfg, err := h.asrConfigService.GetConfig(uint(id)); err == nil {
									if cfg.UserID == userID {
										asrConfig = cfg
									}
								}
							}
						}

						if asrConfig == nil {
							// Fetch fresh default config (cache has 5m TTL, invalidated on update)
							asrConfig, _ = h.asrConfigService.GetDefaultRealtimeConfig(userID)
						}

						if asrConfig == nil {
							asrConfig = &models.UserAsrConfig{
								UseVAD: true, UseDedup: true, UseDiarization: true, UsePostProcess: true,
								Language: "vi", ChunkSize: 3.0, VadThreshold: 0.38,
								MinChunkSize: 0.6, ChunkOverlap: 0.4, SilenceThreshold: 0.6,
								BufferMaxDuration: 6.0, ForceCommitTimeout: 2.5, DedupOverlap: 0.5,
								DiarizationInterval: 8.0, DiarizationMinAudio: 5.0,
							}
						}

						// Inject flags
						metadata["language"] = asrConfig.Language
						metadata["use_vad"] = asrConfig.UseVAD
						metadata["use_dedup"] = asrConfig.UseDedup
						metadata["use_enhancement"] = asrConfig.EffectiveRealtimeEnhancement()
						metadata["use_webrtc_ns"] = asrConfig.EffectiveRealtimeEnhancement()
						metadata["use_spectral_gating"] = asrConfig.EffectiveFileEnhancement()
						metadata["use_diarization"] = asrConfig.UseDiarization
						metadata["use_postprocess"] = asrConfig.UsePostProcess
						metadata["use_dual_model"] = asrConfig.UseDualModel
						metadata["dual_model_strategy"] = asrConfig.DualModelStrategy
						metadata["vad_threshold"] = asrConfig.VadThreshold
						metadata["chunk_size"] = asrConfig.ChunkSize
						metadata["min_chunk_size"] = asrConfig.MinChunkSize
						metadata["chunk_overlap"] = asrConfig.ChunkOverlap
						metadata["silence_threshold"] = asrConfig.SilenceThreshold
						metadata["buffer_max_duration"] = asrConfig.BufferMaxDuration
						metadata["force_commit_timeout"] = asrConfig.ForceCommitTimeout
						metadata["dedup_overlap"] = asrConfig.DedupOverlap
						metadata["dedup_min_ngram"] = asrConfig.DedupMinNgram
						metadata["dedup_max_ngram"] = asrConfig.DedupMaxNgram
						metadata["diarization_interval"] = asrConfig.DiarizationInterval
						metadata["diarization_min_audio"] = asrConfig.DiarizationMinAudio
						metadata["diarization_overlap"] = asrConfig.DiarizationOverlap
						metadata["min_speakers"] = asrConfig.MinSpeakers
						metadata["max_speakers"] = asrConfig.MaxSpeakers
						metadata["postprocess_model"] = asrConfig.PostprocessModel
						metadata["org_id"] = orgID
						metadata["user_id"] = userID

						// Phrase list for proper noun correction (comma-separated string -> list)
						if asrConfig.PhraseList != "" {
							phrases := strings.Split(asrConfig.PhraseList, ",")
							for i, p := range phrases {
								phrases[i] = strings.TrimSpace(p)
							}
							metadata["phrase_list"] = phrases
						}

						// Frame đầu tiên của phiên: kèm tail text phiên trước (nếu có)
						// để Python seed dedup context — chỉ forward đúng 1 lần.
						if !resumeSeeded && resumeText != "" {
							metadata["resume_text"] = resumeText
							resumeSeeded = true
						}

						// Re-pack
						newMetadataBytes, err := json.Marshal(metadata)
						if err != nil {
							log.Printf("Failed to marshal metadata: %v", err)
						} else {
							newLen := uint32(len(newMetadataBytes))

							newMsg := make([]byte, 4+int(newLen)+len(audioBytes))
							binary.LittleEndian.PutUint32(newMsg[:4], newLen)
							copy(newMsg[4:4+newLen], newMetadataBytes)
							copy(newMsg[4+newLen:], audioBytes)

							msg = newMsg
						}
					}
				}
			}

			// W11 — chặn gói trùng / lệch thứ tự trước khi đẩy sang ASR. Gói không
			// có `seq` (client cũ) luôn được chuyển tiếp như trước.
			if msgType == websocket.BinaryMessage && len(msg) >= 4 {
				metaLen := binary.LittleEndian.Uint32(msg[:4])
				if len(msg) >= int(4+metaLen) {
					var meta struct {
						Seq        *int    `json:"seq"`
						StartMs    float64 `json:"start_ms"`
						SampleRate int     `json:"sampleRate"`
						RecordID   string  `json:"record_id"`
					}
					if json.Unmarshal(msg[4:4+metaLen], &meta) == nil {
						recSession.SetRecordID(meta.RecordID)
						seq := 0
						if meta.Seq != nil {
							seq = *meta.Seq
						}
						samples := (len(msg) - int(4+metaLen)) / 2
						accept, reason := recSession.Observe(seq, meta.Seq != nil, meta.StartMs, samples, meta.SampleRate)
						if !accept {
							if droppedLogged < 3 {
								droppedLogged++
								log.Printf("[rec] bỏ gói audio (cuộc họp %d, seq=%d, lý do=%s)", meetingID, seq, reason)
							}
							continue
						}
					}
				}
			}

			pythonWriteMu.Lock()
			err = pythonConn.WriteMessage(msgType, msg)
			pythonWriteMu.Unlock()
			if err != nil {
				log.Printf("Write to Python STT error: %v", err)
				return
			}
		}
	}
}

func websocketLocalUint(c *websocket.Conn, key string, fallback uint) uint {
	switch value := c.Locals(key).(type) {
	case uint:
		return value
	case int:
		if value > 0 {
			return uint(value)
		}
	case float64:
		if value > 0 {
			return uint(value)
		}
	case string:
		if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 {
			return uint(parsed)
		}
	}
	return fallback
}

func (h *MeetingHandler) CreateMeeting(c *fiber.Ctx) error {
	type Request struct {
		Title       string   `json:"title"`
		Description string   `json:"description"`
		StartTime   string   `json:"start_time"`
		UserID      uint     `json:"user_id"`
		ConfigID    string   `json:"config_id"`
		Attendees   []string `json:"attendees"` // tên người tham dự (tùy chọn)
		UserIDs     []uint   `json:"user_ids"`  // user id tương ứng (0 = khách ngoài)
	}
	var req Request
	if err := h.parseBody(c, &req); err != nil {
		return err
	}

	// HTMX form gửi application/x-www-form-urlencoded: attendees là 1 string
	// nhiều dòng (mỗi dòng một tên). Lưu ý: BodyParser của fiber tự nhặt field
	// "attendees" vào slice (case-insensitive) TRƯỚC khi tới đây, nên phải
	// tách theo \n trên từng phần tử — không thể chỉ xử lý khi slice rỗng.
	if len(req.Attendees) > 0 {
		var split []string
		for _, raw := range req.Attendees {
			for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
				line = strings.TrimSpace(line)
				if line != "" {
					split = append(split, line)
				}
			}
		}
		req.Attendees = split
	}

	startTime, _ := time.Parse(time.RFC3339, req.StartTime)
	if startTime.IsZero() {
		startTime = time.Now()
	}

	userID := currentUserID(c)
	meeting, err := h.service.CreateMeeting(req.Title, req.Description, startTime, time.Time{}, userID)
	// Mặc định của ĐƠN VỊ được chụp vào cuộc họp ngay lúc tạo; đổi mặc định về sau không
	// hồi tố (quyết định về dữ liệu của người đã họp không bị đổi sau lưng).
	if meeting != nil && h.db != nil {
		if off := !h.orgAIAutoDefault(currentOrgID(c)); off {
			h.db.Model(&models.Meeting{}).Where("id = ?", meeting.ID).Update("ai_auto_off", true)
			meeting.AIAutoOff = true
		}
	}
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	// Lưu người tham dự (cho chế độ chuyển mic thủ công). Danh sách KHÔNG nhét
	// vào HX-Trigger (ISO-8859-1 làm hỏng tên Việt) và không dùng ở phản hồi này —
	// frontend tự gọi /api/meetings/:id/attendees, nên không dựng slice thừa.
	if len(req.Attendees) > 0 {
		if err := h.service.ReplaceAttendees(meeting.ID, req.Attendees, req.UserIDs); err != nil {
			log.Printf("Failed to save attendees for meeting %d: %v", meeting.ID, err)
		}
	}

	// Nếu là HTMX request, trả về trigger để frontend bật recorder.
	// Attendees KHÔNG đưa vào header (HX-Trigger là ISO-8859-1, tên Việt hỏng) —
	// frontend tự fetch /api/meetings/:id/attendees sau khi nhận trigger.
	if c.Get("HX-Request") != "" {
		triggerData := fmt.Sprintf(`{"startMeeting": {"id": %d, "title": "%s"`, meeting.ID, meeting.Title)
		if req.ConfigID != "" {
			triggerData += fmt.Sprintf(`, "config_id": "%s"`, req.ConfigID)
		}
		triggerData += `}}`
		c.Set("HX-Trigger", triggerData)
		return c.SendString("<div class='loading-msg'>Đang khởi tạo phòng họp...</div>")
	}

	return c.Status(fiber.StatusCreated).JSON(meeting)
}

func (h *MeetingHandler) GetNewMeetingForm(c *fiber.Ctx) error {
	userID := currentUserID(c)

	configs, _ := h.asrConfigService.GetConfigs(userID)
	buildConfigHTML := func(defaultCfg *models.UserAsrConfig) string {
		html := `<select name="config_id" class="input input-sm" aria-label="Cấu hình nhận diện">`
		if len(configs) == 0 {
			html += `<option value="">-- Mặc định --</option>`
		} else {
			for _, cfg := range configs {
				selected := ""
				suffix := ""
				if defaultCfg != nil && cfg.ID == defaultCfg.ID {
					selected = " selected"
					if !strings.HasPrefix(strings.ToLower(cfg.Name), "mặc định") {
						suffix = " · mặc định"
					}
				}
				if cfg.UseDiarization {
					suffix += " · speaker"
				}
				html += fmt.Sprintf(`<option value="%d"%s>%s%s</option>`,
					cfg.ID,
					selected,
					htmlpkg.EscapeString(cfg.Name),
					htmlpkg.EscapeString(suffix))
			}
		}
		html += `</select>`
		return html
	}

	fileDefault, _ := h.asrConfigService.GetDefaultFileConfig(userID)
	realtimeDefault, _ := h.asrConfigService.GetDefaultRealtimeConfig(userID)
	configHTMLFile := buildConfigHTML(fileDefault)
	configHTMLRealtime := buildConfigHTML(realtimeDefault)

	html := `
		<div class="card max-w-36rem mx-auto-1" x-data="{ mode: 'upload' }" @enote-set-mode.window="mode = $event.detail">
			<div class="card-body">
				<div class="card-header px-0 pt-0">
					<span class="card-title"><i aria-hidden='true' class="fas fa-file-pen text-primary mr-15"></i> Tạo biên bản mới</span>
					<div class="tab-switch">
						<button @click="mode = 'upload'" :style="mode === 'upload' ? 'background:var(--surface-raised);border-color:var(--border);color:var(--text)' : 'color:var(--text-dim)'" class="tab-item">Tải tệp âm thanh</button>
						<button @click="mode = 'live'" :style="mode === 'live' ? 'background:var(--surface-raised);border-color:var(--border);color:var(--text)' : 'color:var(--text-dim)'" class="tab-item">Ghi trực tiếp</button>
					</div>
				</div>

				<form x-show="mode === 'upload'" hx-post="/api/meetings/transcribe-async" hx-encoding="multipart/form-data" hx-target="#main-area" class="flex flex-col gap-3">
					<div>
						<label class="card-label block mb-15">Tiêu đề cuộc họp</label>
						<input type="text" name="title" required class="input fw-700" placeholder="VD: Biên bản họp tuần" aria-label="Tiêu đề cuộc họp">
					</div>
					<div>
						<label class="card-label block mb-15">Cấu hình nhận diện</label>
						` + configHTMLFile + `
					</div>
					<div class="dashed-zone">
						<input type="file" name="file" accept="audio/*,video/*" class="file-input-overlay" required onchange="this.nextElementSibling.querySelector('[data-file-label]').innerText = this.files[0].name" aria-label="Tệp âm thanh">
						<div class="dashed-zone-label">
							<i aria-hidden='true' class="fas fa-file-audio text-hero mb-05-d"></i>
							<p data-file-label class="fw-700 fw-700-m0">Chọn tệp âm thanh hoặc kéo thả vào đây</p>
							<p class="text-xs opacity-70 subtitle">WAV / MP3 / M4A / WEBM / MP4</p>
						</div>
					</div>
					<div class="form-action-row gap-075">
						<button type="button" hx-get="/api/meetings/dashboard" hx-target="#main-area" class="btn btn-ghost flex-1 justify-center text-sm">Hủy</button>
						<button type="submit" class="btn btn-primary flex-1 justify-center text-sm">
							<i aria-hidden='true' class="fas fa-wand-magic-sparkles text-sm"></i> Chuyển thành văn bản
						</button>
					</div>
				</form>

				<form x-show="mode === 'live'" hx-post="/api/meetings" hx-target="#main-area" class="flex flex-col gap-3">
					<div>
						<label class="card-label block mb-15">Tiêu đề cuộc họp</label>
						<input type="text" name="title" required class="input fw-700" placeholder="VD: Họp giao ban sáng" aria-label="Tiêu đề cuộc họp">
					</div>
					<div>
						<label class="card-label block mb-15">Cấu hình nhận diện</label>
						` + configHTMLRealtime + `
						<p class="text-xs hint-mt">Chọn cấu hình nhận diện giọng nói. <a href="#" hx-get="/api/asr-configs/page" hx-target="#main-area" class="text-primary text-underline">Quản lý cấu hình</a></p>
					</div>
					<div>
						<label class="card-label block mb-15">Người tham dự <span class="text-dim">(tùy chọn)</span></label>
						<textarea name="attendees" rows="2" class="input" placeholder="Mỗi dòng một tên, VD:&#10;Nguyễn Văn A&#10;Trần Thị B" aria-label="Người tham dự"></textarea>
						<p class="text-xs hint-mt">Nhập danh sách để chủ trì bấm chuyển lượt nói — nhận diện người nói chính xác 100%, không cần tách giọng tự động.</p>
					</div>
					<div>
						<label class="card-label block mb-15">Mô tả nội dung</label>
						<textarea name="description" rows="3" class="input" placeholder="Ghi chú thêm..." aria-label="Mô tả nội dung"></textarea>
					</div>
					<div class="form-action-row gap-075">
						<button type="button" hx-get="/api/meetings/dashboard" hx-target="#main-area" class="btn btn-ghost flex-1 justify-center text-sm">Hủy</button>
						<button type="submit" class="btn btn-primary flex-1 justify-center text-sm">
							<i aria-hidden='true' class="fas fa-microphone icon-mic"></i> Bắt đầu ghi
						</button>
					</div>
				</form>
			</div>
		</div>
	`
	return c.SendString(html)
}

func (h *MeetingHandler) parseBody(c *fiber.Ctx, out interface{}) error {
	if err := c.BodyParser(out); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	return nil
}

func currentUserID(c *fiber.Ctx) uint {
	return localUint(c, "user_id", 1)
}

func currentOrgID(c *fiber.Ctx) uint {
	return localUint(c, "org_id", 1)
}

func currentRole(c *fiber.Ctx) string {
	if role, ok := c.Locals("role").(string); ok && role != "" {
		return role
	}
	return "member"
}

// ListRecordingSessions — GET /api/recordings/sessions: số liệu các phiên thu âm gần
// đây của CHÍNH người gọi (W11: mất/trùng gói, lỗ hổng, lệch thời gian).
func (h *MeetingHandler) ListRecordingSessions(c *fiber.Ctx) error {
	sessions := services.RecentRecordingSessions(currentUserID(c))
	return c.JSON(fiber.Map{"status": "ok", "count": len(sessions), "sessions": sessions})
}

func (h *MeetingHandler) getMeetingForCurrentUser(c *fiber.Ctx, id uint) (*models.Meeting, error) {
	return h.service.GetMeetingForScope(id, currentUserID(c), currentOrgID(c), currentRole(c))
}

// getMeetingForEdit — dùng cho các đường GHI: người chỉ được xem (thư mục chia sẻ ở
// mức view/comment) nhận cùng 404 như ngoài phạm vi.
func (h *MeetingHandler) getMeetingForEdit(c *fiber.Ctx, id uint) (*models.Meeting, error) {
	return h.service.GetMeetingForEdit(id, currentUserID(c), currentOrgID(c), currentRole(c))
}

func (h *MeetingHandler) SearchTranscripts(c *fiber.Ctx) error {
	q := strings.TrimSpace(c.Query("q"))
	limit, _ := strconv.Atoi(c.Query("limit", "10"))
	hits, err := h.service.SearchTranscripts(currentUserID(c), currentOrgID(c), currentRole(c), q, limit)
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}
	if hits == nil {
		hits = []services.SearchHit{}
	}
	return c.JSON(hits)
}

func (h *MeetingHandler) getTranscriptForCurrentUser(c *fiber.Ctx, id uint) (*models.Transcript, error) {
	var transcript models.Transcript
	if err := h.service.GetDB().First(&transcript, id).Error; err != nil {
		return nil, err
	}
	if _, err := h.getMeetingForCurrentUser(c, transcript.MeetingID); err != nil {
		return nil, err
	}
	return &transcript, nil
}

func localUint(c *fiber.Ctx, key string, fallback uint) uint {
	switch value := c.Locals(key).(type) {
	case uint:
		return value
	case int:
		if value > 0 {
			return uint(value)
		}
	case float64:
		if value > 0 {
			return uint(value)
		}
	case string:
		if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 {
			return uint(parsed)
		}
	}
	return fallback
}

func (h *MeetingHandler) GetMeetings(c *fiber.Ctx) error {
	userID := currentUserID(c)
	orgID := currentOrgID(c)
	role := currentRole(c)
	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "10"))
	search := c.Query("search", "")
	source := c.Query("source", "")

	// W12: lọc theo thư mục (folder_id=<số> | none = chưa xếp).
	filter, err := meetingListFilterFromQuery(c)
	if err != nil {
		return h.errorResponse(c, fiber.StatusBadRequest, err.Error())
	}
	meetings, total, err := h.service.GetMeetingsPaginatedInScope(userID, orgID, role, page, limit, search, source, filter)
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}

	return c.JSON(fiber.Map{
		"data":  meetings,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

// meetingsTablePageSize — số dòng mỗi trang của bảng cuộc họp (W09).
const meetingsTablePageSize = 20

// meetingsTableStatuses — trạng thái UI → tập giá trị lưu trong CSDL. "Đang xử lý" gộp
// hai giá trị thật (processing/upgrading) nên phải lọc theo tập, không theo một giá trị.
func meetingsTableStatuses(status string) []string {
	switch status {
	case "processing":
		return []string{"processing", "upgrading"}
	case "completed":
		return []string{"completed"}
	case "pending":
		return []string{"pending", ""}
	case "failed":
		return []string{"failed"}
	default:
		return nil
	}
}

// meetingsTableChrome — vùng đếm kết quả và phân trang, nằm CÙNG mảnh với bảng.
//
// Không dùng `hx-swap-oob` cho hai vùng này: HTMX chọn cách phân tích mảnh phản hồi theo
// THẺ ĐẦU TIÊN, thấy `<div>` thì phân tích trong ngữ cảnh body — ở đó `<tr>`/`<td>` là thẻ
// sai chỗ nên bị bỏ, mọi dòng dồn vào ô đầu tiên và bố cục bảng vỡ. Trả về một mảnh duy
// nhất (vùng đếm + <table> trọn vẹn) thì trình duyệt phân tích đúng.
//
// Vì sao cần đếm riêng: số liệu ở khu vực thống kê là số liệu TỔNG, không phải số kết quả
// đang khớp bộ lọc. Trước đây người dùng nhìn "10 cuộc họp" ở thống kê rồi tưởng bảng bị
// thiếu dữ liệu khi đang lọc — dòng đếm này nói rõ đang khớp bao nhiêu.
func meetingsTableChrome(search, source, status, folder string, page, perPage int, total int64) string {
	pages := int((total + int64(perPage) - 1) / int64(perPage))
	if pages < 1 {
		pages = 1
	}
	if page > pages {
		page = pages
	}

	var b strings.Builder
	b.WriteString(`<div id="meetings-count" class="text-dim" style="font-size:0.75rem">`)
	// Con số đếm không nhắc lại CÂU của trạng thái trống: câu đó đã nằm trong thân bảng
	// kèm hình, in thêm ở đây là đọc hai lần (thấy trên ảnh chụp /meetings, 08/11).
	// Các nhánh còn lại giữ nguyên lời cũ.
	if total == 0 {
		if search != "" || source != "" || status != "" || folder != "" {
			b.WriteString("0 cuộc họp khớp bộ lọc")
		} else {
			b.WriteString("Chưa có cuộc họp nào")
		}
	} else {
		fmt.Fprintf(&b, "%d cuộc họp khớp bộ lọc", total)
		if search != "" || source != "" || status != "" || folder != "" {
			b.WriteString(" (đang lọc)")
		}
	}
	b.WriteString(`</div>`)

	b.WriteString(`<div id="meetings-pagination" class="flex items-center gap-2">`)
	if pages > 1 {
		if page > 1 {
			fmt.Fprintf(&b, `<button type="button" class="btn btn-sm btn-ghost" data-page="%d">‹ Trước</button>`, page-1)
		} else {
			b.WriteString(`<span class="btn btn-sm btn-ghost" aria-disabled="true" style="opacity:0.45">‹ Trước</span>`)
		}
		fmt.Fprintf(&b, `<span class="text-dim" style="font-size:0.75rem">Trang %d/%d</span>`, page, pages)
		if page < pages {
			fmt.Fprintf(&b, `<button type="button" class="btn btn-sm btn-ghost" data-page="%d">Sau ›</button>`, page+1)
		} else {
			b.WriteString(`<span class="btn btn-sm btn-ghost" aria-disabled="true" style="opacity:0.45">Sau ›</span>`)
		}
	}
	b.WriteString(`</div>`)
	return b.String()
}

// meetingsTableHead — tiêu đề bảng, MỘT chỗ duy nhất (trước đây chép ở cả hai vỏ trang,
// sửa một chỗ là chỗ kia lệch).
//
// Ngân sách cột (đo 07/11 trên HTML thật, khung 1500px): trước đây cột "Thao tác" rộng
// 379 px — rộng NHẤT bảng, hơn cả cột tên (368 px) — vì cả bốn cột chia đều phần dư.
// Nay cột tên nhận phần dư (`th-name` 100%), ba cột còn lại co về đúng nội dung
// (`width: 1%` + nowrap), nên thứ người ta ĐỌC được nhiều chỗ nhất.
func meetingsTableHead() string {
	return `<thead><tr>` +
		`<th class="th-w-40"><input type="checkbox" id="select-all" class="checkbox chk-meeting" aria-label="Chọn tất cả cuộc họp"></th>` +
		`<th class="th-name">Tên cuộc họp</th><th class="th-time">Thời gian</th>` +
		`<th class="th-status">Trạng thái</th><th class="td-right th-act">Thao tác</th>` +
		`</tr></thead>`
}

// meetingsTableRegion — gói vùng đếm, phân trang và bảng vào MỘT mảnh HTML duy nhất.
//
// Vì sao phải là cả một <table>: HTMX phân tích mảnh phản hồi và trình duyệt BỎ ĐI các thẻ
// thuộc bảng (`<tr>`, `<td>`, `<tbody>`) khi chúng đứng trực tiếp trong ngữ cảnh body —
// nội dung vẫn còn nhưng mất cấu trúc dòng/cột, nên cả bảng dồn vào ô đầu tiên. Một
// <table> trọn vẹn thì hợp lệ trong ngữ cảnh đó và giữ nguyên các dòng.
func meetingsTableRegion(chrome, rowsHTML string) string {
	return chrome +
		`<div class="table-scroll" role="region" aria-label="Danh sách biên bản" tabindex="0"><table class="tactical meetings-table">` +
		meetingsTableHead() +
		`<tbody id="meetings-table-body">` + rowsHTML + `</tbody></table></div>`
}

// GetMeetingsPage — TRANG danh sách cuộc họp, tách khỏi Tổng quan.
//
// Trước đây trang Tổng quan gánh cả hai vai: số liệu + biểu đồ + danh sách. Đo được: trang
// cao 2.049 px ở khung 900 px (2,28 màn) và bảng chỉ bắt đầu ở y=1.047, tức phải cuộn hơn
// một màn mới thấy hàng đầu tiên — trong khi mục "Tất cả cuộc họp" trên thanh bên hứa đúng
// một danh sách. Nay: /dashboard = tổng quan (vừa một màn), /meetings = danh sách.
//
// Nhận `?folder=` để thư mục trên thanh bên mở đúng danh sách đã lọc (thay vì /dashboard).
func (h *MeetingHandler) GetMeetingsPage(c *fiber.Ctx) error {
	folder := c.Query("folder", "")
	subtitle := "Toàn bộ cuộc họp trong phạm vi bạn được xem."
	folderQuery, folderParam := "", ""
	if folder != "" {
		folderQuery = "?folder=" + url.QueryEscape(folder)
		folderParam = "&folder=" + url.QueryEscape(folder)
		subtitle = "Đang lọc theo thư mục."
		if folder == "none" {
			subtitle = "Những cuộc họp chưa xếp vào thư mục nào."
		} else if id, err := strconv.ParseUint(folder, 10, 64); err == nil {
			if folders, errFolders := h.service.ListFolders(currentUserID(c), currentOrgID(c), currentRole(c)); errFolders == nil {
				for _, f := range folders {
					if f.ID == uint(id) {
						subtitle = "Thư mục: " + f.Name
						break
					}
				}
			}
		}
	}
	page := meetingsPageHTML
	page = strings.ReplaceAll(page, "{{SUBTITLE}}", htmlpkg.EscapeString(subtitle))
	page = strings.ReplaceAll(page, "{{FOLDER}}", htmlpkg.EscapeString(folder))
	page = strings.ReplaceAll(page, "{{FOLDER_QUERY}}", folderQuery)
	page = strings.ReplaceAll(page, "{{FOLDER_PARAM}}", folderParam)
	return c.SendString(page)
}

func (h *MeetingHandler) GetMeetingsTable(c *fiber.Ctx) error {
	source := c.Query("source", "")
	search := c.Query("search", "")
	status := c.Query("status", "")

	// Phân trang: kẹp giá trị để tham số rác không tạo truy vấn lạ.
	page := 1
	if raw, err := strconv.Atoi(c.Query("page", "")); err == nil && raw > 0 {
		page = raw
	}
	perPage := meetingsTablePageSize
	if raw, err := strconv.Atoi(c.Query("per", "")); err == nil && raw > 0 {
		perPage = raw
	}
	if perPage > 100 {
		perPage = 100
	}

	filter := services.MeetingListFilter{Statuses: meetingsTableStatuses(status)}
	// Nhận cả "folder" (tham số trên URL giao diện, W09 giữ mọi bộ lọc trong URL) và
	// "folder_id" (tên tham số của API cũ) để hai đường gọi cùng một nghĩa.
	folder := c.Query("folder_id", "")
	if folder == "" {
		folder = c.Query("folder", "")
	}
	if folder != "" {
		if folder == "none" {
			filter.Unfiled = true
		} else if id, err := strconv.ParseUint(folder, 10, 64); err == nil {
			value := uint(id)
			filter.FolderID = &value
		}
	}

	meetings, total, err := h.service.GetMeetingsPaginatedInScope(
		currentUserID(c), currentOrgID(c), currentRole(c), page, perPage, search, source, filter)
	if err != nil {
		return c.SendString(meetingsTableRegion(
			meetingsTableChrome(search, source, status, folder, page, perPage, 0),
			`<tr><td colspan="5" class="td-cell text-center error-message">Không tải được danh sách cuộc họp.</td></tr>`))
	}

	// Tên thư mục: tra một lượt cho cả trang, không hỏi từng dòng.
	folderNames := map[uint]string{}
	if folders, errFolders := h.service.ListFolders(currentUserID(c), currentOrgID(c), currentRole(c)); errFolders == nil {
		for _, f := range folders {
			folderNames[f.ID] = f.Name
		}
	}

	// W12 (bước 5): thư mục NGƯỜI KHÁC chia sẻ cho tôi. Cần để nói rõ vì sao tôi thấy cuộc họp
	// này, và để KHÔNG mời bấm những nút mà máy chủ sẽ chặn (mời bấm rồi báo lỗi là nói dối
	// người dùng về quyền của họ).
	sharedFolders := map[uint]models.SharedFolderView{}
	if shared, errShared := h.service.ListFoldersSharedWithMe(currentUserID(c), currentOrgID(c)); errShared == nil {
		for _, f := range shared {
			sharedFolders[f.ID] = f
		}
	}

	// Vùng đếm và phân trang đi CÙNG mảnh với bảng, nhờ vậy người dùng luôn thấy "bao nhiêu
	// kết quả khớp bộ lọc" đang xem, không lẫn với số liệu tổng ở khu vực thống kê.
	header := meetingsTableChrome(search, source, status, folder, page, perPage, total)
	if len(meetings) == 0 {
		empty := "Chưa có dữ liệu."
		if search != "" || source != "" || status != "" || folder != "" {
			empty = "Không có cuộc họp nào khớp bộ lọc."
		}
		return c.SendString(meetingsTableRegion(header,
			`<tr><td colspan="5" class="td-cell text-center empty-message">`+empty+`</td></tr>`))
	}

	var html string
	for _, m := range meetings {
		// Nhãn trạng thái dùng CHUNG với khối "cần xử lý" trên trang chủ — một chỗ định nghĩa,
		// người dùng thấy cùng một cách gọi ở mọi màn hình.
		statusClass, statusText := meetingStatusTag(m.Status)

		sourceBadge := ""
		if m.Source == "file_upload" {
			sourceBadge = `<span class="tag tag-sm tag-file-upload">Tệp</span>`
		} else {
			sourceBadge = `<span class="tag tag-sm tag-realtime">Họp</span>`
		}

		// Thư mục hiện ngay trong ô tiêu đề: thêm một cột sẽ phải đổi lưới bảng, mà
		// người dùng đã quen bố cục hiện tại.
		//
		// Thư mục được chia sẻ phải TRÔNG KHÁC thư mục của mình, và phải nói rõ quyền:
		// người dùng cần biết vì sao họ thấy cuộc họp này và họ được làm gì với nó.
		folderTag := ""
		canWrite := true
		if m.FolderID != nil {
			if name, ok := folderNames[*m.FolderID]; ok {
				folderTag = fmt.Sprintf(`<span class="tag tag-sm tag-folder" title="Thư mục"><i class="fas fa-folder" aria-hidden="true"></i> %s</span>`, htmlpkg.EscapeString(name))
			} else if shared, ok := sharedFolders[*m.FolderID]; ok {
				owner := shared.OwnerName
				if owner == "" {
					owner = shared.OwnerUsername
				}
				level, levelLabel := shared.Permission, "chỉ xem"
				switch shared.Permission {
				case "edit":
					levelLabel = "được sửa"
				case "comment":
					levelLabel = "xem và bình luận"
				}
				canWrite = level == "edit"
				folderTag = fmt.Sprintf(`<span class="tag tag-sm tag-folder-shared" title="Thư mục của %s — bạn %s"><i class="fas fa-user-group" aria-hidden="true"></i> %s · %s</span>`,
					htmlpkg.EscapeString(owner), htmlpkg.EscapeString(levelLabel),
					htmlpkg.EscapeString(shared.Name), htmlpkg.EscapeString(levelLabel))
			}
		}

		// Cuộc họp trong thư mục chỉ được xem: không mời Sửa/Xóa (máy chủ vẫn chặn, đây là để
		// giao diện không hứa điều hệ thống không cho), và ô chọn hàng loạt cũng khoá lại —
		// nếu không người dùng chọn xong mới biết thao tác không áp dụng được.
		checkbox := fmt.Sprintf(`<input type="checkbox" value="%d" class="meeting-checkbox chk-meeting" aria-label="Chọn cuộc họp">`, m.ID)
		// Ba nút mỗi hàng = BA điểm dừng bàn phím một hàng (đo được: 82/106 điểm dừng của cả
		// trang nằm trong bảng). Gom vào một menu hành động: mỗi hàng còn ô chọn + một nút.
		// Bấm vào tên cuộc họp (chuột) vẫn mở biên bản ngay — đường nhanh không mất.
		actions := fmt.Sprintf(`
						<div class="act-menu">
							<button type="button" class="btn-icon-sm btn-no-border act-menu-btn" aria-haspopup="true" aria-expanded="false" aria-label="Thao tác khác cho cuộc họp" title="Thao tác khác">
								<i aria-hidden='true' class="fas fa-ellipsis"></i>
							</button>
							<div class="act-menu-list" role="menu" hidden>
								<button type="button" role="menuitem" hx-get="/api/meetings/%d/detail" hx-target="#main-area"><i aria-hidden='true' class="fas fa-eye"></i> Xem biên bản</button>
								<button type="button" role="menuitem" hx-get="/api/meetings/%d/edit" hx-target="#main-area"><i aria-hidden='true' class="fas fa-edit"></i> Sửa thông tin</button>
								<button type="button" role="menuitem" class="act-menu-danger" hx-delete="/api/meetings/%d" hx-confirm="Xóa cuộc họp này?" hx-target="#main-area"><i aria-hidden='true' class="fas fa-trash-alt"></i> Xóa</button>
							</div>
						</div>`,
			m.ID, m.ID, m.ID)
		if !canWrite {
			checkbox = fmt.Sprintf(`<input type="checkbox" value="%d" class="meeting-checkbox chk-meeting" aria-label="Chọn cuộc họp" disabled title="Bạn chỉ được xem cuộc họp này">`, m.ID)
			actions = fmt.Sprintf(`
						<div class="act-menu">
							<button type="button" class="btn-icon-sm btn-no-border act-menu-btn" aria-haspopup="true" aria-expanded="false" aria-label="Thao tác khác cho cuộc họp" title="Thao tác khác">
								<i aria-hidden='true' class="fas fa-ellipsis"></i>
							</button>
							<div class="act-menu-list" role="menu" hidden>
								<button type="button" role="menuitem" hx-get="/api/meetings/%d/detail" hx-target="#main-area"><i aria-hidden='true' class="fas fa-eye"></i> Xem biên bản</button>
							</div>
						</div>`, m.ID)
		}

		html += fmt.Sprintf(`
			<tr>
				<td class="td-cell th-w-15">
					%s
				</td>
				<td class="td-cell td-title-cell td-title-open" data-meeting-open="%d" title="Mở biên bản">%s%s%s</td>
				<td class="td-cell text-muted-mono text-xs">%s</td>
				<td class="td-cell">
                    <span class="%s text-xs">%s</span>
                </td>
				<td class="td-cell text-right">
					<div class="tr-actions">%s
					</div>
				</td>
			</tr>`,
			checkbox, m.ID, sourceBadge, htmlpkg.EscapeString(m.Title), folderTag, vnTime(m.StartTime).Format("02/01/2006 15:04"), statusClass, statusText, actions)
	}

	// Vùng đếm/phân trang đi kèm mọi phản hồi của bảng (kể cả khi rỗng).
	return c.SendString(meetingsTableRegion(header, html))
}

func (h *MeetingHandler) GetEditMeetingForm(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString(`<div class="error-message">Không tìm thấy cuộc họp</div>`)
	}

	html := fmt.Sprintf(editMeetingFormHTML,
		meeting.ID, meeting.ID,
		htmlpkg.EscapeString(meeting.Title),
		htmlpkg.EscapeString(meeting.Description),
		meetingStatusSelectOptions(meeting.Status),
		vnTime(meeting.StartTime).Format("02/01/2006 15:04"),
		meeting.ID)
	return c.SendString(html)
}

// meetingStatusSelectOptions — option cho form sửa; giá trị khớp meetingStatusTag.
func meetingStatusSelectOptions(current string) string {
	cur := strings.TrimSpace(current)
	if cur == "" {
		cur = "pending"
	}
	options := []struct {
		value string
		label string
	}{
		{"pending", "Chờ xử lý"},
		{"processing", "Đang xử lý"},
		{"upgrading", "Đang nâng cấp"},
		{"completed", "Hoàn thành"},
		{"failed", "Lỗi"},
	}
	var b strings.Builder
	known := false
	for _, opt := range options {
		selected := ""
		if opt.value == cur {
			selected = " selected"
			known = true
		}
		b.WriteString(fmt.Sprintf(`<option value="%s"%s>%s</option>`, opt.value, selected, opt.label))
	}
	if !known {
		b.WriteString(fmt.Sprintf(`<option value="%s" selected>%s</option>`,
			htmlpkg.EscapeString(cur), htmlpkg.EscapeString(cur)))
	}
	return b.String()
}

func (h *MeetingHandler) GetDashboard(c *fiber.Ctx) error {
	metrics := h.getDashboardMetricsForScope(currentUserID(c), currentOrgID(c), currentRole(c))
	activityLabels, _ := json.Marshal(metrics.ActivityLabels)
	activityCounts, _ := json.Marshal(metrics.ActivityCounts)
	statusLabels, _ := json.Marshal(metrics.StatusLabels)
	statusCounts, _ := json.Marshal(metrics.StatusCounts)

	total := 0
	for _, n := range metrics.StatusCounts {
		total += n
	}
	activeDays := 0
	for _, n := range metrics.ActivityCounts {
		if n > 0 {
			activeDays++
		}
	}
	chartsClass, emptyClass, activityClass, activityNoteClass := dashboardChartVisibility(total, activeDays)

	html := dashboardHTML
	html = strings.ReplaceAll(html, "{{CHARTS_CLASS}}", chartsClass)
	html = strings.ReplaceAll(html, "{{CHARTS_EMPTY_CLASS}}", emptyClass)
	html = strings.ReplaceAll(html, "{{ACTIVITY_CHART_CLASS}}", activityClass)
	html = strings.ReplaceAll(html, "{{ACTIVITY_NOTE_CLASS}}", activityNoteClass)
	html = strings.ReplaceAll(html, "{{ACTIVITY_NOTE_TEXT}}", activityNoteText(activeDays))
	html = strings.ReplaceAll(html, "{{ACTIVITY_LABELS}}", string(activityLabels))
	html = strings.ReplaceAll(html, "{{ACTIVITY_COUNTS}}", string(activityCounts))
	html = strings.ReplaceAll(html, "{{STATUS_LABELS}}", string(statusLabels))
	html = strings.ReplaceAll(html, "{{STATUS_COUNTS}}", string(statusCounts))
	// H1 của Tổng quan là NGÀY HÔM NAY, không phải chữ "Tổng quan": tên trang đã nằm ở
	// thanh bên, còn người mở trang chủ cần biết mình đang xem ngày nào. Thứ đọc bằng
	// chữ (serif), số đọc bằng mono để hai chữ số luôn thẳng cột.
	now := time.Now().In(vnLoc)
	html = strings.ReplaceAll(html, "{{TODAY_DOW}}", weekdayVN(now)+",")
	html = strings.ReplaceAll(html, "{{TODAY_NUM}}", now.Format("02/01/2006"))
	return c.SendString(html)
}

// weekdayVN — tên thứ theo tiếng Việt; không dùng time.Format vì Go không có locale.
func weekdayVN(t time.Time) string {
	switch t.Weekday() {
	case time.Monday:
		return "Thứ hai"
	case time.Tuesday:
		return "Thứ ba"
	case time.Wednesday:
		return "Thứ tư"
	case time.Thursday:
		return "Thứ năm"
	case time.Friday:
		return "Thứ sáu"
	case time.Saturday:
		return "Thứ bảy"
	default:
		return "Chủ nhật"
	}
}

// dashboardChartVisibility — hai biểu đồ KHÔNG cùng điều kiện:
//   - cột "Phân bố trạng thái" có nghĩa ngay từ cuộc họp đầu tiên;
//   - đường "Hoạt động" chỉ có nghĩa khi có chuỗi ngày, nên cần ≥5 ngày có cuộc họp
//     trong cửa sổ 7 ngày. Dưới ngưỡng đó thì thay bằng một câu nói đúng đơn vị đang đếm
//     (ngày), không vẽ đường phẳng ở 0 và không nói "cần 5 cuộc họp" khi đang đếm ngày.
// activityNoteText — câu nói đúng thứ đang thiếu, theo đơn vị NGÀY.
// 0 ngày phải nói là "không có cuộc họp trong 7 ngày", không phải "cần 5 ngày (hiện có 0)",
// vì người đọc sẽ đối chiếu với con số 19 cuộc họp ngay phía trên và thấy vô lý.
func activityNoteText(activeDays int) string {
	switch {
	case activeDays == 0:
		return "Không có cuộc họp nào trong 7 ngày gần nhất."
	case activeDays < 3:
		// Nhánh 1–2 ngày phải nói đúng "mới có N", không được mượn câu của nhánh 0 ngày.
		return fmt.Sprintf("Mới có %d ngày có cuộc họp trong 7 ngày gần nhất, cần 3 ngày để thấy xu hướng.", activeDays)
	default:
		return ""
	}
}

func dashboardChartVisibility(total, activeDays int) (gridClass, emptyClass, activityClass, activityNoteClass string) {
	if total == 0 {
		return "hidden", "", "hidden", "hidden"
	}
	if activeDays < 3 {
		return "", "hidden", "hidden", ""
	}
	return "", "hidden", "", "hidden"
}

func (h *MeetingHandler) getDashboardMetricsForScope(userID, orgID uint, role string) dashboardMetrics {
	meetings, _ := h.service.GetMeetingsForScope(userID, orgID, role, "")
	now := time.Now().In(vnLoc)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	activityLabels := make([]string, 0, 7)
	activityCounts := make([]int, 0, 7)
	countsByDay := map[string]int{}
	for i := 6; i >= 0; i-- {
		day := dayStart.AddDate(0, 0, -i)
		key := day.Format("2006-01-02")
		countsByDay[key] = 0
		activityLabels = append(activityLabels, day.Format("02/01"))
	}

	metrics := dashboardMetrics{
		TotalMeetings:  len(meetings),
		ActivityLabels: activityLabels,
		StatusLabels:   []string{"Hoàn thành", "Đang xử lý", "Chờ xử lý", "Lỗi"},
	}

	// Load transcripts for duration fallback + correction processing
	transcriptByMeeting := make(map[uint]models.Transcript)
	var allTranscripts []models.Transcript
	if len(meetings) > 0 {
		meetingIDs := make([]uint, 0, len(meetings))
		for _, meeting := range meetings {
			meetingIDs = append(meetingIDs, meeting.ID)
		}
		if err := h.service.GetDB().Where("meeting_id IN ?", meetingIDs).Find(&allTranscripts).Error; err == nil {
			for _, t := range allTranscripts {
				transcriptByMeeting[t.MeetingID] = t
			}
		}
	}

	for _, meeting := range meetings {
		key := vnTime(meeting.StartTime).Format("2006-01-02")
		if _, ok := countsByDay[key]; ok {
			countsByDay[key]++
		}

		if t, ok := transcriptByMeeting[meeting.ID]; ok && t.Segments != "" {
			// Real audio duration from segment timestamps (file uploads
			// carry a bogus EndTime == StartTime, so segments are the truth).
			var segs []models.Segment
			if err := json.Unmarshal([]byte(t.Segments), &segs); err == nil {
				var maxEnd float64
				for _, seg := range segs {
					if seg.End > maxEnd {
						maxEnd = seg.End
					}
				}
				if maxEnd > 0 {
					metrics.TotalDuration += time.Duration(maxEnd * float64(time.Second))
				}
			}
		} else if !meeting.EndTime.IsZero() && meeting.EndTime.After(meeting.StartTime) {
			metrics.TotalDuration += meeting.EndTime.Sub(meeting.StartTime)
		}

		switch meeting.Status {
		case "completed":
			metrics.CompletedCount++
		case "processing", "upgrading":
			metrics.ProcessingCount++
		case "failed":
			metrics.FailedCount++
		default:
			metrics.PendingCount++
		}
	}

	for i := 6; i >= 0; i-- {
		day := dayStart.AddDate(0, 0, -i)
		activityCounts = append(activityCounts, countsByDay[day.Format("2006-01-02")])
	}

	metrics.ActivityCounts = activityCounts
	metrics.StatusCounts = []int{metrics.CompletedCount, metrics.ProcessingCount, metrics.PendingCount, metrics.FailedCount}
	metrics.StorageBytes = h.computeStorageBytesForMeetings(meetings)
	return metrics
}

func (h *MeetingHandler) computeStorageBytesForMeetings(meetings []models.Meeting) int64 {
	if len(meetings) == 0 {
		return 0
	}

	meetingIDs := make([]uint, 0, len(meetings))
	for _, meeting := range meetings {
		meetingIDs = append(meetingIDs, meeting.ID)
	}

	var total int64
	var files []models.File
	if err := h.service.GetDB().Where("meeting_id IN ?", meetingIDs).Find(&files).Error; err == nil {
		seen := make(map[string]bool)
		for _, file := range files {
			if file.Path == "" || seen[file.Path] {
				continue
			}
			seen[file.Path] = true
			if info, err := os.Stat(file.Path); err == nil && !info.IsDir() {
				total += info.Size()
			}
		}
	}

	var transcripts []models.Transcript
	if err := h.service.GetDB().Where("meeting_id IN ?", meetingIDs).Find(&transcripts).Error; err == nil {
		for _, transcript := range transcripts {
			total += int64(len(transcript.Text) + len(transcript.Segments) + len(transcript.Speakers))
		}
	}
	return total
}

func formatDurationCompact(duration time.Duration) string {
	if duration <= 0 {
		return "0M"
	}
	hours := duration.Hours()
	if hours >= 1 {
		return fmt.Sprintf("%.1fH", hours)
	}
	minutes := duration.Minutes()
	if minutes < 1 {
		return "<1M"
	}
	return fmt.Sprintf("%.0fM", minutes)
}

func formatBytesCompact(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%dB", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit && exp < 3; n /= unit {
		div *= unit
		exp++
	}
	suffix := []string{"KB", "MB", "GB", "TB"}[exp]
	return fmt.Sprintf("%.1f%s", float64(bytes)/float64(div), suffix)
}

func emptyFallback(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func (h *MeetingHandler) GetMeetingDetail(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString(`<div class="pad-2 error-msg">Không tìm thấy cuộc họp.</div>`)
	}

	var transcript models.Transcript
	var transcriptEditorHtml string
	var transcriptDocumentHtml string
	var correctionInsightsHtml string
	transcriptChars := 0
	segmentCount := 0
	speakerCount := 0
	var segments []models.Segment
	if err := h.service.GetDB().Where("meeting_id = ?", meeting.ID).First(&transcript).Error; err == nil {
		_ = h.service.EnsureReadableTranscriptText(&transcript)
		transcriptEditorHtml = h.renderTranscriptEditor(&transcript)
		transcriptDocumentHtml = h.renderTranscriptDocumentEditor(&transcript)
		correctionInsightsHtml = h.renderCorrectionInsights(transcript.ID)
		transcriptChars = len([]rune(transcript.Text))
		if err := json.Unmarshal([]byte(transcript.Segments), &segments); err == nil {
			segmentCount = len(segments)
			seenSpeakers := make(map[string]bool)
			for _, segment := range segments {
				if segment.Speaker != "" {
					seenSpeakers[segment.Speaker] = true
				}
			}
			speakerCount = len(seenSpeakers)
		}
	} else {
		transcriptEditorHtml = `<div class="pad-2 empty-msg">Chưa có nội dung văn bản.</div>`
		transcriptDocumentHtml = transcriptEditorHtml
	}
	sourceAudioHtml := h.renderSourceAudioPanel(meeting.ID, segments)
	notesPanelHtml := h.renderNotesPanel(meeting.ID)

	audioDurationSec := 0.0
	for _, segment := range segments {
		if segment.End > audioDurationSec {
			audioDurationSec = segment.End
		}
	}
	if audioDurationSec <= 0 && !meeting.EndTime.IsZero() && meeting.EndTime.After(meeting.StartTime) {
		audioDurationSec = meeting.EndTime.Sub(meeting.StartTime).Seconds()
	}
	audioDurationLabel := formatDurationCompact(time.Duration(audioDurationSec * float64(time.Second)))

	html := fmt.Sprintf(meetingDetailHTML,
		htmlpkg.EscapeString(meeting.Title),
		meeting.ID, meeting.ID, meeting.ID, meeting.ID, meeting.ID, meeting.ID,
		meeting.ID, meeting.ID, meeting.ID, meeting.ID, meeting.ID,
		meeting.ID, meeting.ID,
		transcriptDocumentHtml,
		transcriptEditorHtml,
		meeting.ID,
		h.renderSpeakerTalkTimeChart(meeting.ID, segments),
		sourceAudioHtml,
		correctionInsightsHtml,
		meeting.ID,
		meeting.ID,
		htmlpkg.EscapeString(meeting.Status),
		vnTime(meeting.StartTime).Format("15:04, 02/01/2006"),
		meeting.ID,
		htmlpkg.EscapeString(meeting.Status),
		transcriptChars,
		segmentCount,
		speakerCount,
		audioDurationLabel,
		htmlpkg.EscapeString(emptyFallback(meeting.TaskID, "Không có task id")),
		notesPanelHtml,
		meeting.ID)

	// Banner nâng cấp chất lượng (re-ASR đang chạy) — chèn trước vùng nội dung
	if meeting.Status == "upgrading" || meeting.Status == "processing" {
		banner := fmt.Sprintf(`<div class="upgrade-banner" 
     hx-get="/api/meetings/%d/status" hx-trigger="every 3s" hx-target="this" hx-swap="outerHTML">
		<div class="upgrade-banner-icon"><i aria-hidden='true' class="fas fa-wand-magic-sparkles"></i></div>
		<div class="upgrade-banner-body">
			<p class="upgrade-banner-title">Đang nâng cấp chất lượng biên bản</p>
			<p class="upgrade-banner-sub">Nhận dạng lại từ bản ghi âm gốc với ngữ cảnh đầy đủ. Bản ghi tạm vẫn đang hiển thị bên dưới.</p>
			<div class="upgrade-banner-bar"><div class="upgrade-banner-fill upgrade-banner-fill-indeterminate"></div></div>
		</div>
	</div>`, meeting.ID)
		html = banner + html
	}

	if meeting.TaskError != "" {
		html = fmt.Sprintf(`<div class="status-error-box" role="status">%s — Bản ghi hiện có được giữ nguyên. Có thể chọn nhận dạng lại từ bản ghi âm.</div>`, htmlpkg.EscapeString(meeting.TaskError)) + html
	}
		html = strings.ReplaceAll(html, "{{SUMMARY_BADGE}}", h.summaryStageBadge(meeting.ID))
	return c.SendString(html)
}

type speakerTalkStat struct {
	Label    string
	Name     string
	Duration time.Duration
	Percent  float64
}

func (h *MeetingHandler) renderSpeakerTalkTimeChart(meetingID uint, segments []models.Segment) string {
	if len(segments) == 0 {
		return `
			<div class="insight-section">
				<p class="insight-label">Thời lượng nói</p>
				<p class="text-xs text-dim-mono mt-05">Chưa có segment để thống kê.</p>
			</div>`
	}

	nameByLabel := make(map[string]string)
	var savedSpeakers []models.Speaker
	h.service.GetDB().Where("meeting_id = ?", meetingID).Find(&savedSpeakers)
	for _, speaker := range savedSpeakers {
		nameByLabel[speaker.Label] = speaker.Name
	}

	durationByLabel := make(map[string]time.Duration)
	var total time.Duration
	for _, segment := range segments {
		label := strings.TrimSpace(segment.Speaker)
		if label == "" {
			label = "UNKNOWN"
		}
		if segment.End <= segment.Start {
			continue
		}
		duration := time.Duration((segment.End - segment.Start) * float64(time.Second))
		durationByLabel[label] += duration
		total += duration
	}
	if total <= 0 {
		return `
			<div class="insight-section">
				<p class="insight-label">Thời lượng nói</p>
				<p class="text-xs text-dim-mono mt-05">Segments chưa có mốc thời gian hợp lệ.</p>
			</div>`
	}

	stats := make([]speakerTalkStat, 0, len(durationByLabel))
	for label, duration := range durationByLabel {
		name := nameByLabel[label]
		if strings.TrimSpace(name) == "" {
			name = label
		}
		stats = append(stats, speakerTalkStat{
			Label:    label,
			Name:     name,
			Duration: duration,
			Percent:  float64(duration) / float64(total) * 100,
		})
	}
	sort.Slice(stats, func(i, j int) bool {
		return stats[i].Duration > stats[j].Duration
	})

	var builder strings.Builder
	builder.WriteString(`
		<div class="insight-section">
			<div class="page-head page-head-mb">
				<p class="insight-label">Thời lượng nói</p>
				<p class="insight-sub-label">Tổng `)
	builder.WriteString(htmlpkg.EscapeString(formatDurationCompact(total)))
	builder.WriteString(`</p>
			</div>
			<div class="flex flex-col gap-3">`)

	for _, stat := range stats {
		width := stat.Percent
		if width < 4 {
			width = 4
		}
		// Rail thời lượng chỉ nói ngôn ngữ của người: tên, thời lượng, phần trăm.
		// Mã máy (SPEAKER_00) rời khỏi mặt chữ và chỉ còn trong tooltip cho người bảo trì —
		// thư ký không đối chiếu gì với nó, và dòng phụ từng in nó đã bị bỏ.
		name := strings.TrimSpace(stat.Name)
		if name == "" || name == strings.TrimSpace(stat.Label) {
			name = speakerDisplayName(stat.Label)
		}
		builder.WriteString(fmt.Sprintf(`
				<div>
					<div class="flex items-center justify-between gap-3 mb-1">
						<div class="speaker-stat-label">
							<p class="speaker-stat-name" title="%s">%s</p>
						</div>
						<p class="speaker-stat-value">%s · %.0f%%</p>
					</div>
					<div class="progress-bar-bg">
						<div class="progress-bar-fill" style="width:%.1f%%"></div>
					</div>
				</div>`,
			htmlpkg.EscapeString(stat.Label),
			htmlpkg.EscapeString(name),
			htmlpkg.EscapeString(formatDurationCompact(stat.Duration)),
			stat.Percent,
			width))
	}

	builder.WriteString(`
			</div>
		</div>`)
	return builder.String()
}

func (h *MeetingHandler) renderSourceAudioPanel(meetingID uint, segments []models.Segment) string {
	var files []models.File
	if err := h.service.GetDB().Where("meeting_id = ?", meetingID).Order("created_at DESC").Find(&files).Error; err != nil || len(files) == 0 {
		return `
			<div class="insight-section">
				<p class="audio-panel-title">
					<i aria-hidden='true' class="fas fa-volume-high text-primary"></i> Nghe lại âm thanh
				</p>
				<p class="text-xs text-dim mt-05-lh">Chưa có file âm thanh gốc. File tải lên từ bây giờ sẽ được lưu cùng biên bản; ghi âm realtime sẽ được bổ sung ở bước lưu bản ghi.</p>
			</div>`
	}

	var builder strings.Builder
	builder.WriteString(`
		<div class="insight-section">
			<p class="audio-panel-title">
				<i aria-hidden='true' class="fas fa-volume-high text-primary"></i> Nghe lại âm thanh
			</p>
			<div class="flex flex-col gap-3 mt-075">`)
	for _, file := range files {
		contentType := mediaContentType(file.Filename)
		if !strings.HasPrefix(contentType, "audio/") && !strings.HasPrefix(contentType, "video/") {
			continue
		}
		builder.WriteString(fmt.Sprintf(`
				<div class="card card-pad-075">
					<div class="flex-between">
						<p class="audio-file-name" title="%s">Bản ghi <span class="audio-file-date">%s</span></p>
						<select onchange="enoteSetPlaybackRate(this.value)" class="speed-select" title="Tốc độ nghe">
							<option value="0.75">0.75x</option>
							<option value="1" selected>1x</option>
							<option value="1.25">1.25x</option>
							<option value="1.5">1.5x</option>
							<option value="2">2x</option>
						</select>
					</div>
					<audio preload="metadata" class="enote-source-audio">
						<source src="/api/files/%d/stream" data-audio-src="/api/files/%d/stream" type="%s">
					</audio>
					<div class="audio-player">
						<button type="button" class="audio-play-btn" onclick="enoteTogglePlay(this)" title="Phát / Dừng">
							<i aria-hidden='true' class="fas fa-play"></i>
						</button>
						<input type="range" class="audio-seek" min="0" max="100" step="0.1" value="0" oninput="enoteSeekFromInput(this)" aria-label="Tiến trình phát">
						<span class="audio-time">00:00</span>
						<span class="audio-duration">--:--</span>
					</div>
					<a href="/api/files/%d" data-download-src="/api/files/%d" class="audio-download-link">
						<i aria-hidden='true' class="fas fa-download"></i> Tải file gốc
					</a>
				</div>`,
			htmlpkg.EscapeString(file.Filename),
			htmlpkg.EscapeString(vnTime(file.CreatedAt).Format("02/01/2006 15:04")),
			file.ID,
			file.ID,
			htmlpkg.EscapeString(contentType),
			file.ID,
			file.ID))
	}
	builder.WriteString(`
			</div>
			<div class="now-playing-bar">
				<span class="insight-label">Đang phát</span>
				<span id="current-speaker-label" class="now-playing-label">Chưa chọn đoạn</span>
			</div>
			` + h.renderSpeakerTimeline(segments) + `
		</div>`)
	return builder.String()
}

func formatNoteTimestamp(seconds float64) string {
	if seconds < 0 {
		seconds = 0
	}
	total := int(seconds)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func (h *MeetingHandler) renderNotesPanel(meetingID uint) string {
	var notes []models.MeetingNote
	h.service.GetDB().Where("meeting_id = ?", meetingID).Order("timestamp ASC, id ASC").Find(&notes)

	var builder strings.Builder
	builder.WriteString(fmt.Sprintf(`
		<div class="notes-panel">
			<div class="audio-player notes-audio-player">
				<button type="button" class="audio-play-btn" onclick="enoteTogglePlay(this)" title="Phát / Dừng">
					<i aria-hidden='true' class="fas fa-play"></i>
				</button>
				<input type="range" class="audio-seek" min="0" max="100" step="0.1" value="0" oninput="enoteSeekFromInput(this)" aria-label="Tiến trình phát">
				<span class="audio-time">00:00</span>
				<span class="audio-duration">--:--</span>
			</div>
			<div class="notes-add-row">
				<button type="button" class="btn btn-ghost btn-sm" onclick="enoteCaptureNoteTime()" title="Lấy thời điểm đang phát của audio">
					<i aria-hidden='true' class="fas fa-clock gap-icon"></i> <span id="note-time-display">--:--:--</span>
				</button>
				<button type="button" class="btn btn-primary btn-sm" onclick="enoteAddNote(%d)">
					<i aria-hidden='true' class="fas fa-plus gap-icon"></i> Thêm ghi chú
				</button>
			</div>
			<textarea id="note-content-input" aria-label="Nội dung ghi chú" class="input input-sm" rows="2" placeholder="Ghi chú tại thời điểm này..."></textarea>
			<div id="notes-list" class="notes-list">`, meetingID))
	if len(notes) == 0 {
		builder.WriteString(`<p class="text-xs text-dim note-empty">Chưa có ghi chú.</p>`)
	} else {
		for _, note := range notes {
			builder.WriteString(fmt.Sprintf(`
				<div class="note-item" id="note-item-%d">
					<div class="note-item-head">
						<button type="button" class="note-time-btn" onclick="enoteSeekToNote(%f)" title="Nghe lại tại thời điểm này">
							<i aria-hidden='true' class="fas fa-play"></i> %s
						</button>
						<div class="note-item-actions">
							<button type="button" class="btn-icon-sm" onclick="enoteStartEditNote(%d)" title="Sửa ghi chú">
								<i aria-hidden='true' class="fas fa-pen"></i>
							</button>
							<button type="button" class="btn-icon-sm" onclick="enoteDeleteNote(%d)" title="Xóa ghi chú">
								<i aria-hidden='true' class="fas fa-trash-can"></i>
							</button>
						</div>
					</div>
					<p class="note-item-content">%s</p>
				</div>`,
				note.ID,
				note.Timestamp,
				htmlpkg.EscapeString(formatNoteTimestamp(note.Timestamp)),
				note.ID,
				note.ID,
				htmlpkg.EscapeString(note.Content)))
		}
	}
	builder.WriteString(`</div></div>`)
	return builder.String()
}

func mediaContentType(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	contentType := mime.TypeByExtension(ext)
	if contentType != "" {
		return contentType
	}
	switch ext {
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".flac":
		return "audio/flac"
	case ".ogg":
		return "audio/ogg"
	case ".webm":
		return "audio/webm"
	case ".mp4":
		return "video/mp4"
	default:
		return ""
	}
}

func (h *MeetingHandler) renderSpeakerTimeline(segments []models.Segment) string {
	if len(segments) == 0 {
		return ""
	}
	var totalEnd float64
	for _, segment := range segments {
		if segment.End > totalEnd {
			totalEnd = segment.End
		}
	}
	if totalEnd <= 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString(`
		<div class="timeline-section">
			<div class="page-head page-head-sm">
				<p class="insight-label">Timeline người nói</p>
				<p class="insight-sub-label">Click để nghe đoạn</p>
			</div>
			<div class="timeline-bar">`)
	for i, segment := range segments {
		if segment.End <= segment.Start || segment.Start < 0 {
			continue
		}
		left := segment.Start / totalEnd * 100
		width := (segment.End - segment.Start) / totalEnd * 100
		if width < 0.5 {
			width = 0.5
		}
		col := speakerTimelineColor(segment.Speaker)
		builder.WriteString(fmt.Sprintf(`
				<button type="button" class="timeline-segment" style="left:%.3f%%;width:%.3f%%;background:%s" title="%s %.1fs-%.1fs" onclick="enoteSeekToTranscript(%.3f)" data-timeline-index="%d"></button>`,
			left,
			width,
			col,
			htmlpkg.EscapeString(emptyFallback(segment.Speaker, "UNKNOWN")),
			segment.Start,
			segment.End,
			segment.Start,
			i))
	}
	builder.WriteString(`
			</div>
		</div>`)
	return builder.String()
}

func speakerTimelineColor(label string) string {
	switch strings.TrimSpace(label) {
	case "SPEAKER_0", "SPEAKER_00":
		return "#f87171"
	case "SPEAKER_1", "SPEAKER_01":
		return "#5eead4"
	case "SPEAKER_2", "SPEAKER_02":
		return "#93c5fd"
	case "SPEAKER_3", "SPEAKER_03":
		return "#fbbf24"
	case "SPEAKER_4", "SPEAKER_04":
		return "#c4b5fd"
	case "SPEAKER_5", "SPEAKER_05":
		return "#6ee7b7"
	default:
		return "#94a3b8"
	}
}

func (h *MeetingHandler) renderCorrectionInsights(transcriptID uint) string {
	var corrections []models.Correction
	if err := h.service.GetDB().Where("transcript_id = ?", transcriptID).Order("created_at DESC").Find(&corrections).Error; err != nil || len(corrections) == 0 {
		return `
			<div class="insight-section">
				<p class="insight-label">Dữ liệu sửa ASR</p>
				<p class="text-xs text-dim-mono mt-05">Chưa có lần sửa nào để học lỗi.</p>
			</div>`
	}

	type correctionTypeStat struct {
		Label string
		Count int
	}
	typeCounts := map[string]int{}
	speakerCounts := map[string]int{}
	var totalWER float64
	var totalCER float64
	for _, correction := range corrections {
		typeLabel := emptyFallback(correction.ErrorType, "unknown")
		typeCounts[typeLabel]++
		if strings.TrimSpace(correction.Speaker) != "" {
			speakerCounts[correction.Speaker]++
		}
		totalWER += correction.WER
		totalCER += correction.CER
	}
	avgWER := totalWER / float64(len(corrections))
	avgCER := totalCER / float64(len(corrections))
	typeStats := make([]correctionTypeStat, 0, len(typeCounts))
	for label, count := range typeCounts {
		typeStats = append(typeStats, correctionTypeStat{Label: label, Count: count})
	}
	sort.Slice(typeStats, func(i, j int) bool {
		if typeStats[i].Count == typeStats[j].Count {
			return typeStats[i].Label < typeStats[j].Label
		}
		return typeStats[i].Count > typeStats[j].Count
	})
	speakerStats := make([]correctionTypeStat, 0, len(speakerCounts))
	for label, count := range speakerCounts {
		speakerStats = append(speakerStats, correctionTypeStat{Label: label, Count: count})
	}
	sort.Slice(speakerStats, func(i, j int) bool {
		if speakerStats[i].Count == speakerStats[j].Count {
			return speakerStats[i].Label < speakerStats[j].Label
		}
		return speakerStats[i].Count > speakerStats[j].Count
	})

	var builder strings.Builder
	builder.WriteString(`
		<div class="insight-section">
			<div class="flex items-center justify-between">
				<p class="insight-label">Dữ liệu sửa ASR</p>
				<span class="insight-label insight-primary">`)
	builder.WriteString(strconv.Itoa(len(corrections)))
	builder.WriteString(` mẫu</span>
			</div>
			<div class="corr-grid">
				<div class="corr-card corr-red">
					<p class="fw-800-text">WER trung bình</p>
					<p class="corr-value text-e11">`)
	builder.WriteString(fmt.Sprintf("%.1f%%", avgWER*100))
	builder.WriteString(`</p>
				</div>
				<div class="corr-card corr-amber">
					<p class="fw-800-text">CER trung bình</p>
					<p class="corr-value text-d97">`)
	builder.WriteString(fmt.Sprintf("%.1f%%", avgCER*100))
	builder.WriteString(`</p>
				</div>`)
	for i, stat := range typeStats {
		if i >= 4 {
			break
		}
		builder.WriteString(fmt.Sprintf(`
				<div class="corr-card">
					<p class="fw-800-text">%s</p>
					<p class="corr-value">%d lần</p>
				</div>`, correctionTypeLabel(stat.Label), stat.Count))
	}
	builder.WriteString(`
			</div>`)
	if len(speakerStats) > 0 {
		builder.WriteString(`
			<div class="speaker-stats-panel">
				<p class="speaker-stats-title">Người nói cần sửa nhiều</p>`)
		for i, stat := range speakerStats {
			if i >= 3 {
				break
			}
			builder.WriteString(fmt.Sprintf(`
				<div class="speaker-stats-row">
					<span class="speaker-stats-label">%s</span>
					<span class="speaker-stats-count">%d</span>
				</div>`, htmlpkg.EscapeString(stat.Label), stat.Count))
		}
		builder.WriteString(`
			</div>`)
	}
	builder.WriteString(`
		</div>`)
	return builder.String()
}

func correctionTypeLabel(value string) string {
	switch value {
	case "capitalization":
		return "Viết hoa"
	case "punctuation":
		return "Dấu câu"
	case "word_count":
		return "Thiếu/thừa từ"
	case "wording":
		return "Nghe nhầm từ"
	case "empty_or_insert":
		return "Bổ sung mới"
	default:
		return "Khác"
	}
}

func (h *MeetingHandler) renderTranscriptDocumentEditor(transcript *models.Transcript) string {
	content := transcript.RichText
	if strings.TrimSpace(content) == "" {
		content = transcriptPlainTextToHTML(transcript.Text)
	} else {
		content = sanitizeTranscriptHTML(content)
	}

	return fmt.Sprintf(`
		<div class="doc-editor-wrap">
			<details class="doc-tools"><summary>Công cụ chỉnh sửa và lưu</summary><div class="doc-toolbar">
				<select onchange="enoteApplyDocCommand('fontName', this.value)" class="doc-toolbar-select" title="Font chữ">
					<option value="Arial">Arial</option>
					<option value="Times New Roman">Times New Roman</option>
					<option value="Calibri">Calibri</option>
					<option value="Verdana">Verdana</option>
				</select>
				<select onchange="enoteApplyDocCommand('fontSize', this.value)" class="doc-toolbar-select" title="Cỡ chữ">
					<option value="2">13px</option>
					<option value="3" selected>16px</option>
					<option value="4">18px</option>
					<option value="5">24px</option>
					<option value="6">32px</option>
				</select>
				<button type="button" data-click-key="detail.doc.bold" onclick="enoteApplyDocCommand('bold')" class="doc-toolbar-btn doc-tool-bold" title="Đậm"><i aria-hidden='true' class="fas fa-bold"></i></button>
				<button type="button" data-click-key="detail.doc.italic" onclick="enoteApplyDocCommand('italic')" class="doc-toolbar-btn doc-tool-italic" title="Nghiêng"><i aria-hidden='true' class="fas fa-italic"></i></button>
				<button type="button" data-click-key="detail.doc.underline" onclick="enoteApplyDocCommand('underline')" class="doc-toolbar-btn doc-tool-underline" title="Gạch chân"><i aria-hidden='true' class="fas fa-underline"></i></button>
				<span class="doc-toolbar-sep"></span>
				<label class="doc-toolbar-label" title="Màu chữ">
					<i aria-hidden='true' class="fas fa-font"></i>
					<input type="color" onchange="enoteApplyDocCommand('foreColor', this.value)" class="sr-only">
				</label>
				<label class="doc-toolbar-label" title="Tô màu nền">
					<i aria-hidden='true' class="fas fa-fill-drip"></i>
					<input type="color" onchange="enoteApplyDocCommand('hiliteColor', this.value)" class="sr-only">
				</label>
				<span class="doc-toolbar-sep"></span>
				<button type="button" data-click-key="detail.doc.justifyLeft" onclick="enoteApplyDocCommand('justifyLeft')" class="doc-toolbar-btn" title="Căn trái"><i aria-hidden='true' class="fas fa-align-left"></i></button>
				<button type="button" data-click-key="detail.doc.justifyCenter" onclick="enoteApplyDocCommand('justifyCenter')" class="doc-toolbar-btn" title="Căn giữa"><i aria-hidden='true' class="fas fa-align-center"></i></button>
				<button type="button" data-click-key="detail.doc.justifyRight" onclick="enoteApplyDocCommand('justifyRight')" class="doc-toolbar-btn" title="Căn phải"><i aria-hidden='true' class="fas fa-align-right"></i></button>
				<button type="button" data-click-key="detail.doc.justifyFull" onclick="enoteApplyDocCommand('justifyFull')" class="doc-toolbar-btn" title="Căn đều"><i aria-hidden='true' class="fas fa-align-justify"></i></button>
				<select onchange="enoteSetLineHeight(this.value)" class="doc-toolbar-select" title="Giãn dòng">
					<option value="1.4">1.4</option>
					<option value="1.6" selected>1.6</option>
					<option value="1.8">1.8</option>
					<option value="2">2.0</option>
				</select>
				<span class="doc-toolbar-sep"></span>
				<button type="button" data-click-key="detail.doc.insertUnorderedList" onclick="enoteApplyDocCommand('insertUnorderedList')" class="doc-toolbar-btn" title="Danh sách chấm"><i aria-hidden='true' class="fas fa-list-ul"></i></button>
				<button type="button" data-click-key="detail.doc.insertOrderedList" onclick="enoteApplyDocCommand('insertOrderedList')" class="doc-toolbar-btn" title="Danh sách số"><i aria-hidden='true' class="fas fa-list-ol"></i></button>
				<button type="button" onclick="enoteInsertLink()" class="doc-toolbar-btn" title="Chèn link"><i aria-hidden='true' class="fas fa-link"></i></button>
				<button type="button" onclick="enoteInsertImageUrl()" class="doc-toolbar-btn" title="Chèn ảnh bằng URL"><i aria-hidden='true' class="fas fa-image"></i></button>
				<label class="doc-toolbar-label search-wrapper" title="Chèn ảnh từ máy">
					<i aria-hidden='true' class="fas fa-file-image"></i>
					<input type="file" accept="image/*" onchange="enoteInsertImageFile(this)" class="sr-only">
				</label>
				<label class="doc-toolbar-label search-wrapper" title="Chèn file đính kèm">
					<i aria-hidden='true' class="fas fa-paperclip"></i>
					<input type="file" onchange="enoteInsertFileBadge(this)" class="sr-only">
				</label>
				<span class="doc-toolbar-sep"></span>
				<button type="button" data-click-key="detail.doc.undo" onclick="enoteApplyDocCommand('undo')" class="doc-toolbar-btn" title="Hoàn tác"><i aria-hidden='true' class="fas fa-rotate-left"></i></button>
				<button type="button" data-click-key="detail.doc.redo" onclick="enoteApplyDocCommand('redo')" class="doc-toolbar-btn" title="Làm lại"><i aria-hidden='true' class="fas fa-rotate-right"></i></button>
				<button type="button" onclick="enoteSaveTranscriptDocument(%d)" class="btn btn-primary doc-toolbar-save" title="Lưu văn bản">
<i aria-hidden='true' class="fas fa-floppy-disk mr-025"></i> Lưu
				</button>
			</div>
			</details><div class="doc-editor-scroll">
				<div id="rich-transcript-editor"
					class="transcript-searchable doc-editor-area"
					contenteditable="true" role="textbox" aria-multiline="true" aria-label="Nội dung biên bản"
					spellcheck="false">%s</div>
			</div>
			<script>
				function enoteDocEditor() {
					return document.getElementById('rich-transcript-editor');
				}
				function enoteFocusDocEditor() {
					const editor = enoteDocEditor();
					if (editor) editor.focus();
					return editor;
				}
				function enoteApplyDocCommand(command, value) {
					enoteFocusDocEditor();
					document.execCommand(command, false, value || null);
				}
				function enoteSetLineHeight(value) {
					const editor = enoteDocEditor();
					if (editor) editor.style.lineHeight = value;
				}
				function enoteInsertLink() {
					const url = prompt('URL');
					if (!url) return;
					enoteApplyDocCommand('createLink', url);
				}
				function enoteInsertImageUrl() {
					const url = prompt('URL ảnh');
					if (!url) return;
					enoteApplyDocCommand('insertHTML', '<img src="' + url.replaceAll('"', '&quot;') + '" style="max-width:100%%;height:auto;margin:12px 0;">');
				}
				function enoteInsertImageFile(input) {
					const file = input.files && input.files[0];
					if (!file) return;
					const reader = new FileReader();
					reader.onload = function() {
						enoteApplyDocCommand('insertHTML', '<img src="' + reader.result + '" alt="' + file.name.replaceAll('"', '&quot;') + '" style="max-width:100%%;height:auto;margin:12px 0;">');
						input.value = '';
					};
					reader.readAsDataURL(file);
				}
				function enoteInsertFileBadge(input) {
					const file = input.files && input.files[0];
					if (!file) return;
					const safeName = file.name.replace(/[<>"']/g, '');
					enoteApplyDocCommand('insertHTML', '<span style="display:inline-block;border:1px solid #cbd5e1;background:#f8fafc;padding:4px 8px;margin:2px 4px;font-size:12px;">FILE: ' + safeName + '</span>');
					input.value = '';
				}
				async function enoteSaveTranscriptDocument(transcriptID) {
					const editor = enoteDocEditor();
					const status = document.getElementById('save-status');
					if (!editor) return;
					if (status) status.innerHTML = '<span style="color:var(--primary);font-size:0.75rem;font-family:var(--font-mono)">Đang lưu...</span>';
					try {
						const token = localStorage.getItem('enote_token') || '';
						const response = await fetch('/api/transcripts/' + transcriptID + '/document', {
							method: 'POST',
							headers: {
								'Content-Type': 'application/json',
								'Authorization': token ? 'Bearer ' + token : ''
							},
							body: JSON.stringify({ html: editor.innerHTML, text: editor.innerText })
						});
						if (!response.ok) throw new Error(await response.text());
						if (status) status.innerHTML = '<span style="color:var(--success);font-size:0.75rem;font-family:var(--font-mono)"><i aria-hidden='true' class="fas fa-check" style="margin-right:0.25rem"></i>Đã lưu văn bản</span>';
					} catch (error) {
						if (status) status.innerHTML = '<span style="color:var(--error);font-size:0.75rem;font-family:var(--font-mono)">Lỗi lưu văn bản</span>';
					}
				}
			</script>
		</div>`, transcript.ID, content)
}

func transcriptPlainTextToHTML(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return `<p class="txt-dim">Chưa có nội dung transcript.</p>`
	}

	paragraphs := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var builder strings.Builder
	for _, paragraph := range paragraphs {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		builder.WriteString("<p>")
		builder.WriteString(htmlpkg.EscapeString(stripSpeakerPrefix(paragraph)))
		builder.WriteString("</p>")
	}
	if builder.Len() == 0 {
		return `<p class="txt-dim">Chưa có nội dung transcript.</p>`
	}
	return builder.String()
}

// sanitizeTranscriptHTML — làm sạch HTML từ contenteditable trước khi lưu.
// Lưu ý Go regexp KHÔNG hỗ trợ backreference (\1) — dùng vòng lặp xóa theo
// từng tag nguy hiểm thay vì 1 regex với \1 (panic lúc compile).
var (
	dangerousOpenCloseRe = regexp.MustCompile(`(?is)<\s*(script|style|iframe|object|embed|applet|base|form|input|button|textarea|select|meta|link)\b[^>]*>`)
	dangerousCloseRe     = regexp.MustCompile(`(?is)</\s*(script|style|iframe|object|embed|applet|base|form|input|button|textarea|select|meta|link)\s*>`)
	dangerousBlockRe     = regexp.MustCompile(`(?is)<\s*(script|style|iframe|object|embed|applet|base|form|input|button|textarea|select|meta|link)\b[^>]*>.*?<\s*/\s*(script|style|iframe|object|embed|applet|base|form|input|button|textarea|select|meta|link)\s*>`)
	eventAttrsRe         = regexp.MustCompile(`(?i)\s+on\w+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	jsProtocolRe         = regexp.MustCompile(`(?i)\s(href|src|action|formaction|data|xlink:href)\s*=\s*("[^"]*(javascript|data|vbscript):[^"]*"|'[^']*(javascript|data|vbscript):[^']*'|(javascript|data|vbscript):[^\s>]*)`)
)

func sanitizeTranscriptHTML(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	// Xóa cặp mở/đóng kèm nội dung (script.../script) — lặp vì nested.
	for i := 0; i < 10; i++ {
		cleaned := dangerousBlockRe.ReplaceAllString(value, "")
		if cleaned == value {
			break
		}
		value = cleaned
	}
	// Tag đơn lẻ còn sót (mở không đóng / đóng không mở / self-closing)
	value = dangerousOpenCloseRe.ReplaceAllString(value, "")
	value = dangerousCloseRe.ReplaceAllString(value, "")

	// Remove ALL event handlers (onclick, onerror, onload, etc.)
	value = eventAttrsRe.ReplaceAllString(value, "")

	// Remove javascript:/data:/vbscript: protocol từ attribute
	value = jsProtocolRe.ReplaceAllString(value, ` $1="#"`)

	return value
}

func (h *MeetingHandler) renderTranscriptEditor(transcript *models.Transcript) string {
	var segments []models.Segment
	if err := json.Unmarshal([]byte(transcript.Segments), &segments); err != nil {
		return fmt.Sprintf(`
			<div class="transcript-searchable ts-text-editor p-4" contenteditable="true"
                 hx-post="/api/correction"
                 hx-trigger="blur"
                 hx-target="#save-status"
                 hx-vals='js:{corrected_text: event.target.innerText, transcript_id: %d}'>
				%s
			</div>`, transcript.ID, htmlpkg.EscapeString(transcript.Text))
	}

	if len(segments) == 0 {
		return fmt.Sprintf(`
			<div class="transcript-searchable ts-text-editor p-4" contenteditable="true"
                 hx-post="/api/correction"
                 hx-trigger="blur"
                 hx-target="#save-status"
                 hx-vals='js:{corrected_text: event.target.innerText, transcript_id: %d}'>
				%s
			</div>`, transcript.ID, htmlpkg.EscapeString(transcript.Text))
	}

	var html string
	for i, seg := range segments {
		speakerInitials := "U"
		if len(seg.Speaker) > 0 {
			speakerInitials = seg.Speaker[len(seg.Speaker)-1:]
		}

		showSpeaker := true
		if i > 0 && segments[i-1].Speaker == seg.Speaker {
			showSpeaker = false
		}

		speakerHtml := ""
		if showSpeaker {
			speakerHtml = fmt.Sprintf(`
				<div class="flex items-center gap-2 mb-1">
					<span class="ts-speaker-label">%s</span>
				</div>`, htmlpkg.EscapeString(speakerDisplayName(seg.Speaker)))
		}

		html += fmt.Sprintf(`
			<div class="transcript-segment ts-segment" data-speaker="%s" data-segment-index="%d" data-start="%.3f" data-end="%.3f">
				<div class="ts-badge-col">
					%s
				</div>
				<div class="flex-1">
					%s
					<div class="ts-text"
                         contenteditable="true"
                         hx-post="/api/correction/segment"
                         hx-trigger="blur"
                         hx-target="#save-status"
                         hx-vals='js:{text: event.target.innerText, transcript_id: %d, segment_index: %d}'>
						%s
					</div>
				</div>
				<div class="ts-time-col">
					<button type="button" onclick="enoteSeekToTranscript(%.3f)" class="ts-timestamp" title="Nghe từ mốc này">T+%s</button>
				</div>
			</div>`,
			htmlpkg.EscapeString(seg.Speaker), i, seg.Start, seg.End,
			func() string {
				if showSpeaker {
					return fmt.Sprintf(`<div class="ts-speaker-badge">%s</div>`, htmlpkg.EscapeString(speakerInitials))
				}
				return ""
			}(),
			speakerHtml,
			transcript.ID, i,
			htmlpkg.EscapeString(stripSpeakerPrefix(seg.Text)),
			seg.Start,
			fmt.Sprintf("%.1f", seg.Start))
	}

	return html
}

func (h *MeetingHandler) GetStats(c *fiber.Ctx) error {
	userID, orgID, role := currentUserID(c), currentOrgID(c), currentRole(c)
	metrics := h.getDashboardMetricsForScope(userID, orgID, role)

	// "Hôm nay" = số cuộc họp có hoạt động trong ngày. ActivityCounts dựng theo vòng
	// i = 6..0 nên phần tử CUỐI là hôm nay; đọc theo vị trí, không đoán theo nhãn.
	todayMeetings := 0
	if n := len(metrics.ActivityCounts); n > 0 {
		todayMeetings = metrics.ActivityCounts[n-1]
	}

	// Việc đến hạn trong 7 ngày: đếm trên cùng nguồn dữ liệu mà khối "Việc cần xử lý"
	// dùng (ListActionItemsDueSoon) để hai chỗ không bao giờ nói hai số khác nhau.
	// Trần 200 là trần của phép ĐẾM, không phải trần hiển thị; vượt 200 thì con số là
	// "200+" và phải nói rõ — nên tách cờ, không im lặng cắt.
	overdue, dueWeek, capped := 0, 0, false
	if due, err := h.service.ListActionItemsDueSoon(userID, orgID, role, services.AttentionDueWithinDays, 200); err == nil {
		dueWeek = len(due)
		capped = len(due) >= 200
		for _, it := range due {
			if it.Overdue {
				overdue++
			}
		}
	}
	weekLabel := fmt.Sprintf("%d", dueWeek)
	if capped {
		weekLabel = "200+"
	}

	pill := ""
	if overdue > 0 {
		pill = fmt.Sprintf(`<span class="stat-pill">%d quá hạn</span>`, overdue)
	}

	// Thứ tự tham số phải khớp thứ tự placeholder trong meeting_stats.html:
	// pill (%s) → nhãn tuần (%s, có thể "200+") → số cuộc họp hôm nay (%d)
	// → tổng thời lượng (%s) → dung lượng (%s).
	html := fmt.Sprintf(meetingStatsHTML, pill, weekLabel, todayMeetings,
		formatDurationCompact(metrics.TotalDuration), formatBytesCompact(metrics.StorageBytes))
	return c.SendString(html)
}

func (h *MeetingHandler) errorResponse(c *fiber.Ctx, status int, msg string) error {
	return c.Status(status).JSON(fiber.Map{"error": msg})
}

func (h *MeetingHandler) GetMeeting(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		return h.errorResponse(c, fiber.StatusNotFound, "Meeting not found")
	}
	return c.JSON(meeting)
}

func (h *MeetingHandler) UpdateMeeting(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	if _, err := h.getMeetingForEdit(c, uint(id)); err != nil {
		return h.errorResponse(c, fiber.StatusNotFound, "Meeting not found")
	}
	type Request struct {
		Title       string `json:"title" form:"title"`
		Description string `json:"description" form:"description"`
		EndTime     string `json:"end_time" form:"end_time"`
		Status      string `json:"status" form:"status"`
	}
	var req Request
	if err := h.parseBody(c, &req); err != nil {
		return err
	}
	if status := strings.TrimSpace(req.Status); status != "" {
		switch status {
		case "pending", "processing", "upgrading", "completed", "failed":
			req.Status = status
		default:
			return h.errorResponse(c, fiber.StatusBadRequest, "Trạng thái không hợp lệ")
		}
	}

	endTime, _ := time.Parse(time.RFC3339, req.EndTime)
	meeting, err := h.service.UpdateMeeting(uint(id), req.Title, req.Description, endTime, req.Status)
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}
	if c.Get("HX-Request") != "" {
		return h.GetMeetingDetail(c)
	}
	return c.JSON(meeting)
}

func (h *MeetingHandler) DeleteMeeting(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	if _, err := h.getMeetingForEdit(c, uint(id)); err != nil {
		return h.errorResponse(c, fiber.StatusNotFound, "Meeting not found")
	}
	// W12: xoá là đưa vào THÙNG RÁC (khôi phục được), không xoá vĩnh viễn.
	// Xoá vĩnh viễn chỉ qua purge (theo lịch hết hạn giữ, hoặc do người dùng chọn).
	if _, err := h.service.TrashMeetingsScoped([]uint{uint(id)}, currentUserID(c), currentOrgID(c), currentRole(c), "xoá một cuộc họp"); err != nil {
		if errors.Is(err, services.ErrMeetingOutOfScope) || errors.Is(err, services.ErrMeetingEditDenied) {
			return h.errorResponse(c, fiber.StatusNotFound, "Meeting not found")
		}
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}
	if c.Get("HX-Request") != "" {
		return h.GetDashboard(c)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *MeetingHandler) BulkDeleteMeetings(c *fiber.Ctx) error {
	var req struct {
		IDs []uint `json:"ids"`
	}
	if err := c.BodyParser(&req); err != nil {
		return h.errorResponse(c, fiber.StatusBadRequest, "Invalid request body")
	}
	// Dedupe + từ chối danh sách rỗng/ID không hợp lệ trước khi chạm DB.
	ids, err := services.NormalizeMeetingIDs(req.IDs)
	if err != nil {
		return h.errorResponse(c, fiber.StatusBadRequest, "No valid meeting IDs provided")
	}
	// W12: vào thùng rác. Giữ khoá "deleted" trong phản hồi để giao diện hiện tại
	// không vỡ, thêm "trashed" cho lớp mới.
	reason := "xoá hàng loạt"
	var payload struct {
		Reason string `json:"reason"`
	}
	if err := c.BodyParser(&payload); err == nil && strings.TrimSpace(payload.Reason) != "" {
		reason = strings.TrimSpace(payload.Reason)
	}
	trashed, err := h.service.TrashMeetingsScoped(ids, currentUserID(c), currentOrgID(c), currentRole(c), reason)
	if err != nil {
		// Không tồn tại và ngoài phạm vi dùng cùng một 404 để không lộ sự tồn tại.
		if errors.Is(err, services.ErrMeetingOutOfScope) || errors.Is(err, services.ErrMeetingEditDenied) {
			return h.errorResponse(c, fiber.StatusNotFound, "Meeting not found")
		}
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}
	return c.JSON(fiber.Map{"status": "ok", "deleted": trashed, "trashed": trashed})
}

// ListTrashedMeetings — GET /api/meetings/trash: cuộc họp đang trong thùng rác
// trong phạm vi người gọi (W12).
func (h *MeetingHandler) ListTrashedMeetings(c *fiber.Ctx) error {
	meetings, err := h.service.ListTrashedMeetings(currentUserID(c), currentOrgID(c), currentRole(c))
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}
	items := make([]fiber.Map, 0, len(meetings))
	for _, meeting := range meetings {
		items = append(items, fiber.Map{
			"id":            meeting.ID,
			"title":         meeting.Title,
			"deleted_at":    meeting.DeletedAt.Time,
			"deleted_by":    meeting.DeletedBy,
			"delete_reason": meeting.DeleteReason,
		})
	}
	return c.JSON(fiber.Map{"status": "ok", "count": len(items), "meetings": items})
}

// RestoreMeetings — POST /api/meetings/restore {ids}: lấy lại từ thùng rác.
func (h *MeetingHandler) RestoreMeetings(c *fiber.Ctx) error {
	ids, ok := h.trashIDs(c)
	if !ok {
		return h.errorResponse(c, fiber.StatusBadRequest, "No valid meeting IDs provided")
	}
	restored, err := h.service.RestoreMeetingsScoped(ids, currentUserID(c), currentOrgID(c), currentRole(c))
	if err != nil {
		if errors.Is(err, services.ErrMeetingOutOfScope) || errors.Is(err, services.ErrMeetingEditDenied) {
			return h.errorResponse(c, fiber.StatusNotFound, "Meeting not found")
		}
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}
	return c.JSON(fiber.Map{"status": "ok", "restored": restored})
}

// PurgeMeetings — POST /api/meetings/purge {ids, reason}: xoá VĨNH VIỄN. Không có
// đường lùi, nên là endpoint riêng chứ không phải tuỳ chọn của xoá thường.
func (h *MeetingHandler) PurgeMeetings(c *fiber.Ctx) error {
	ids, ok := h.trashIDs(c)
	if !ok {
		return h.errorResponse(c, fiber.StatusBadRequest, "No valid meeting IDs provided")
	}
	var payload struct {
		Reason string `json:"reason"`
	}
	_ = c.BodyParser(&payload)
	purged, err := h.service.PurgeMeetingsScoped(ids, currentUserID(c), currentOrgID(c), currentRole(c), strings.TrimSpace(payload.Reason))
	if err != nil {
		if errors.Is(err, services.ErrMeetingOutOfScope) || errors.Is(err, services.ErrMeetingEditDenied) {
			return h.errorResponse(c, fiber.StatusNotFound, "Meeting not found")
		}
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}
	return c.JSON(fiber.Map{"status": "ok", "purged": purged})
}

// trashIDs — đọc và kiểm tra danh sách id cho restore/purge.
func (h *MeetingHandler) trashIDs(c *fiber.Ctx) ([]uint, bool) {
	var req struct {
		IDs []uint `json:"ids"`
	}
	if err := c.BodyParser(&req); err != nil {
		return nil, false
	}
	ids, err := services.NormalizeMeetingIDs(req.IDs)
	if err != nil || len(ids) == 0 {
		return nil, false
	}
	return ids, true
}

// detectAudioSignature — sniff magic bytes để validate file âm thanh/video
// server-side (client-side accept không đáng tin). Trả "" nếu không nhận ra.
func detectAudioSignature(head []byte) string {
	switch {
	case len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WAVE":
		return "wav"
	case len(head) >= 4 && string(head[0:4]) == "OggS":
		return "ogg"
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		return string(head[8:12]) // mp42/isom/M4A ...
	case len(head) >= 3 && head[0] == 0xFF && head[1]&0xE0 == 0xE0:
		return "mp3"
	case len(head) >= 10 && string(head[0:3]) == "ID3" && head[3] < 0xFF && head[4] < 0xFF:
		// MP3 có thẻ ID3v2 ở đầu (phần lớn MP3 xuất từ điện thoại/phần mềm): khung MPEG nằm sau thẻ.
		return "mp3"
	case len(head) >= 4 && string(head[0:4]) == "fLaC":
		return "flac"
	case len(head) >= 4 && string(head[0:4]) == "\x1aE\xdf\xa3":
		return "webm/mkv"
	}
	return ""
}

// proxyUploadToPython — stream file upload thẳng sang Python STT qua pipe,
// không buffer toàn bộ vào RAM. Trả về response của Python.
func (h *MeetingHandler) proxyUploadToPython(fh *multipart.FileHeader, endpoint string, asrConfig *models.UserAsrConfig) (*http.Response, error) {
	src, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		var head []byte
		part, partErr := mw.CreateFormFile("file", fh.Filename)
		if partErr != nil {
			pw.CloseWithError(partErr)
			return
		}
		// Sniff 16 bytes đầu cho magic-byte check rồi mới stream phần còn lại
		headBuf := make([]byte, 16)
		n, readErr := io.ReadFull(src, headBuf)
		if readErr != nil && readErr != io.ErrUnexpectedEOF && readErr != io.EOF {
			pw.CloseWithError(readErr)
			return
		}
		head = headBuf[:n]
		if _, err := part.Write(head); err != nil {
			pw.CloseWithError(err)
			return
		}
		if _, err := io.Copy(part, src); err != nil {
			pw.CloseWithError(err)
			return
		}
		for _, field := range asrConfigFormFields(asrConfig) {
			if err := mw.WriteField(field.name, field.value); err != nil {
				pw.CloseWithError(err)
				return
			}
		}
		pw.CloseWithError(mw.Close())
	}()

	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/%s", h.sttClient.ServiceURL, endpoint), pr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := h.httpClient.Do(req)
	if err != nil {
		_ = pw.Close() // giải phóng goroutine ghi nếu request fail sớm
		return nil, err
	}
	return resp, nil
}

type formField struct{ name, value string }

func asrConfigFormFields(cfg *models.UserAsrConfig) []formField {
	return []formField{
		{"language", cfg.Language},
		// Cụm từ ưu tiên (Phrase list) — đường tải tệp cũng phải sửa tên riêng như realtime.
		{"phrase_list", cfg.PhraseList},
		{"use_diarization", strconv.FormatBool(cfg.UseDiarization)},
		{"use_vad", strconv.FormatBool(cfg.UseVAD)},
		{"use_dedup", strconv.FormatBool(cfg.UseDedup)},
		{"use_enhancement", strconv.FormatBool(cfg.EffectiveFileEnhancement())},
		{"use_webrtc_ns", strconv.FormatBool(cfg.UseWebRTCNS)},
		{"use_spectral_gating", strconv.FormatBool(cfg.UseSpectralGating)},
		{"use_postprocess", strconv.FormatBool(cfg.UsePostProcess)},
		{"postprocess_model", cfg.PostprocessModel},
		{"use_dual_model", strconv.FormatBool(cfg.UseDualModel)},
		{"dual_model_strategy", cfg.DualModelStrategy},
		{"vad_threshold", fmt.Sprintf("%.2f", cfg.VadThreshold)},
		{"chunk_size", fmt.Sprintf("%.1f", cfg.ChunkSize)},
		{"min_chunk_size", fmt.Sprintf("%.1f", cfg.MinChunkSize)},
		{"chunk_overlap", fmt.Sprintf("%.1f", cfg.ChunkOverlap)},
		{"silence_threshold", fmt.Sprintf("%.1f", cfg.SilenceThreshold)},
		{"buffer_max_duration", fmt.Sprintf("%.1f", cfg.BufferMaxDuration)},
		{"force_commit_timeout", fmt.Sprintf("%.1f", cfg.ForceCommitTimeout)},
		{"dedup_overlap", fmt.Sprintf("%.1f", cfg.DedupOverlap)},
		{"diarization_interval", fmt.Sprintf("%.1f", cfg.DiarizationInterval)},
		{"diarization_min_audio", fmt.Sprintf("%.1f", cfg.DiarizationMinAudio)},
		{"min_speakers", fmt.Sprintf("%d", cfg.MinSpeakers)},
		{"max_speakers", fmt.Sprintf("%d", cfg.MaxSpeakers)},
		{"punctuation", strconv.FormatBool(true)},
	}
}

// newVoiceprintResolver — resolver tái dùng (WS + đường file): cache label
// → tên thật per session, FindSimilar chỉ gọi lần đầu gặp label.
func (h *MeetingHandler) newVoiceprintResolver(orgID uint) func(label string, vector []float64) string {
	var mu sync.Mutex
	cache := make(map[string]string)
	return func(label string, vector []float64) string {
		if label == "" || len(vector) == 0 {
			return ""
		}
		mu.Lock()
		cached, ok := cache[label]
		mu.Unlock()
		if ok {
			return cached
		}
		resolved := ""
		if h.speakerMemory != nil {
			if match, err := h.speakerMemory.FindSimilar(orgID, vector, services.DefaultSpeakerSimilarityThreshold); err == nil && match != nil {
				resolved = match.Profile.DisplayName
			}
		}
		mu.Lock()
		cache[label] = resolved
		mu.Unlock()
		return resolved
	}
}

func (h *MeetingHandler) getAsrConfig(c *fiber.Ctx) *models.UserAsrConfig {
	userID := currentUserID(c)

	// Check if config_id was passed
	configIDStr := c.FormValue("config_id")
	if configIDStr != "" {
		id, _ := strconv.Atoi(configIDStr)
		config, err := h.asrConfigService.GetConfig(uint(id))
		if err == nil && config.UserID == userID {
			return config
		}
	}

	// Fallback to default
	config, err := h.asrConfigService.GetDefaultFileConfig(userID)
	if err == nil {
		return config
	}

	return services.DefaultMeetingAsrConfig(userID)
}

func (h *MeetingHandler) TranscribeAudio(c *fiber.Ctx) error {
	file, err := c.FormFile("file")
	if err != nil {
		return h.errorResponse(c, fiber.StatusBadRequest, "No file uploaded")
	}

	title := c.FormValue("title", file.Filename)
	description := c.FormValue("description", "")
	userID := currentUserID(c)

	// Get ASR config
	asrConfig := h.getAsrConfig(c)

	// Validate magic bytes trước khi proxy
	{
		sniff, err := file.Open()
		if err != nil {
			return h.errorResponse(c, fiber.StatusInternalServerError, "Could not open file")
		}
		head := make([]byte, 16)
		n, _ := io.ReadFull(sniff, head)
		sniff.Close()
		if detectAudioSignature(head[:n]) == "" {
			return h.errorResponse(c, fiber.StatusUnsupportedMediaType,
				"Định dạng tệp không nhận diện được âm thanh (wav/mp3/ogg/flac/m4a/webm)")
		}
	}

	// 1. Proxy to Python STT — stream qua pipe, không RAM spike
	resp, err := h.proxyUploadToPython(file, "transcribe_file", asrConfig)
	if err != nil {
		log.Printf("Python STT proxy error: %v", err)
		return h.errorResponse(c, fiber.StatusServiceUnavailable, "Python STT service unavailable")
	}
	defer resp.Body.Close()

	var pythonResp struct {
		Transcript string        `json:"transcript"`
		Segments   []interface{} `json:"segments"`
		Speakers   []interface{} `json:"speakers"`
		Results    []struct {
			Transcript string        `json:"transcript"`
			Segments   []interface{} `json:"segments"`
			Speakers   []interface{} `json:"speakers"`
		} `json:"results"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&pythonResp); err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "Failed to decode Python STT response")
	}
	if resp.StatusCode >= 400 {
		if pythonResp.Error == "" {
			pythonResp.Error = fmt.Sprintf("Python STT returned HTTP %d", resp.StatusCode)
		}
		return h.errorResponse(c, fiber.StatusBadGateway, pythonResp.Error)
	}

	result := struct {
		Transcript string
		Segments   []interface{}
		Speakers   []interface{}
	}{
		Transcript: pythonResp.Transcript,
		Segments:   pythonResp.Segments,
		Speakers:   pythonResp.Speakers,
	}
	if len(pythonResp.Results) > 0 {
		result.Transcript = pythonResp.Results[0].Transcript
		result.Segments = pythonResp.Results[0].Segments
		result.Speakers = pythonResp.Results[0].Speakers
	}

	// 2. Create Meeting in DB
	meeting, err := h.service.CreateMeeting(title, description, time.Now(), time.Time{}, userID, "file_upload")
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "Failed to create meeting")
	}
	meeting.Status = "processing"
	if err := h.service.GetDB().Save(meeting).Error; err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "Không lưu được cuộc họp")
	}
	if h.fileService != nil {
		if saved, err := file.Open(); err == nil {
			if _, err := h.fileService.SaveFile(sourceAudioFilename(meeting, file.Filename), saved, meeting.ID); err != nil {
				log.Printf("Failed to save source audio for meeting %d: %v", meeting.ID, err)
			}
			saved.Close()
		}
	}

	// 3. Merge segments with speakers + voiceprint auto-attribution
	segmentsInterface := result.Segments
	if segmentsInterface == nil {
		segmentsInterface = make([]interface{}, 0)
	}
	speakersInterface := result.Speakers
	if speakersInterface == nil {
		speakersInterface = make([]interface{}, 0)
	}

	mergedSegments := mergeSegmentsWithSpeakers(segmentsInterface, speakersInterface)
	if len(speakersInterface) > 0 && len(mergedSegments) > 0 && h.speakerMemory != nil {
		resolve := h.newVoiceprintResolver(currentOrgID(c))
		embeddings := speakerEmbeddingsMap(mustJSON(speakersInterface))
		for i := range mergedSegments {
			label, _ := mergedSegments[i]["speaker"].(string)
			vec, okVec := embeddings[label]
			if !okVec {
				continue
			}
			if name := resolve(label, vec); name != "" {
				mergedSegments[i]["speaker"] = name
			}
		}
	}
	segmentsJson, _ := json.Marshal(mergedSegments)
	speakersJson, _ := json.Marshal(speakersInterface)

	if endSec := maxSegmentEndSec(mergedSegments); endSec > 0 {
		meeting.EndTime = meeting.StartTime.Add(time.Duration(endSec * float64(time.Second)))
	}

	// saveSpeakers first so speaker records exist before UpdateTranscript
	// queries them to build the readable transcript text.
	h.saveSpeakers(meeting.ID, speakersInterface)

	// 4. Save transcript through the shared service so the readable document text
	// is rebuilt consistently for every ASR entrypoint.
	if _, err := h.service.CompleteASRTask(meeting.ID, "", result.Transcript, string(segmentsJson), string(speakersJson), nil, meeting.EndTime); err != nil {
		log.Printf("Failed to save transcript for meeting %d: %v", meeting.ID, err)
		_ = h.failASRTask(*meeting, "Không lưu được bản ghi. Hãy thử lại.")
		return h.errorResponse(c, fiber.StatusInternalServerError, "Không lưu được bản ghi")
	}
	meeting.Status = "completed"

	// 5. Pseudo-turns + per-turn AI summary + secretary pulse (bất đồng bộ,
	// không chặn response; transcript ở trên là nguồn sự thật chính).
	//
	// Chụp giá trị ra biến TRƯỚC khi gửi việc: `c` là Fiber Ctx, bị thu hồi ngay sau khi
	// handler trả về, nên không được đọc `currentOrgID(c)` bên trong closure chạy sau đó.
	orgID := currentOrgID(c)
	role := currentRole(c)
	transcribedID := meeting.ID
	transcribedBy := userID
	h.enqueueBackground("tom-tat-sau-go-bang", func(context.Context) error {
		h.persistAndSummarizeFileTurns(transcribedID, transcribedBy, orgID, role, mergedSegments)
		return nil
	})

	// Tóm tắt TOÀN cuộc họp — cùng hành vi với đường ghi âm trực tiếp (applyASRResult gọi
	// hàm này ngay sau khi bản ghi chốt). Thiếu dòng này thì cuộc họp TẢI TỆP LÊN không bao
	// giờ có tóm tắt tự động: đo được bằng log — 90 phút không một dòng `tu-dong-tom-tat`
	// nào cho cuộc họp thử, dù ASR đã `completed`; và vì thế nhãn "Tóm tắt tự động chưa chạy
	// được" cũng không bao giờ xuất hiện ở nhánh này.
	h.enqueueAutoSummary(meeting.ID, userID)

	if c.Get("HX-Request") != "" {
		return c.SendString(fmt.Sprintf(`<div class="pad-075 txt-center txt-dim fs-xs" hx-get="/api/meetings/%d/detail" hx-target="#main-area" hx-swap="innerHTML" hx-trigger="load delay:300ms">Đang chuyển tới kết quả...</div>`, meeting.ID))
	}

	return c.JSON(meeting)
}

func (h *MeetingHandler) TranscribeAudioAsync(c *fiber.Ctx) error {
	file, err := c.FormFile("file")
	if err != nil {
		return h.errorResponse(c, fiber.StatusBadRequest, "No file uploaded")
	}

	title := c.FormValue("title", file.Filename)
	description := c.FormValue("description", "")
	userID := currentUserID(c)

	// Get ASR config
	asrConfig := h.getAsrConfig(c)

	// Validate magic bytes trước khi proxy (đọc 16 byte đầu, không buffer cả file)
	{
		sniff, err := file.Open()
		if err != nil {
			return h.errorResponse(c, fiber.StatusInternalServerError, "Could not open file")
		}
		head := make([]byte, 16)
		n, _ := io.ReadFull(sniff, head)
		sniff.Close()
		if detectAudioSignature(head[:n]) == "" {
			return h.errorResponse(c, fiber.StatusUnsupportedMediaType,
				"Định dạng tệp không nhận diện được âm thanh (wav/mp3/ogg/flac/m4a/webm)")
		}
	}

	// 1. Proxy to Python STT (Async endpoint) — stream qua pipe, không RAM spike
	resp, err := h.proxyUploadToPython(file, "transcribe_file_async", asrConfig)
	if err != nil {
		log.Printf("Python STT proxy error: %v", err)
		return h.errorResponse(c, fiber.StatusServiceUnavailable, "Python STT service unavailable")
	}
	defer resp.Body.Close()

	var asyncResult struct {
		TaskID  string `json:"task_id"`
		Status  string `json:"status"`
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&asyncResult); err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "Failed to decode Python STT response")
	}
	if resp.StatusCode >= 400 {
		if asyncResult.Error == "" {
			asyncResult.Error = asyncResult.Message
		}
		if asyncResult.Error == "" {
			asyncResult.Error = fmt.Sprintf("Python STT returned HTTP %d", resp.StatusCode)
		}
		return h.errorResponse(c, fiber.StatusBadGateway, asyncResult.Error)
	}

	// 2. Create Meeting in DB with status "processing" and TaskID
	meeting, err := h.service.CreateMeeting(title, description, time.Now(), time.Time{}, userID, "file_upload")
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "Failed to create meeting")
	}
	meeting.Status = "processing"
	meeting.TaskID = asyncResult.TaskID
	if meeting.TaskID == "" {
		return h.errorResponse(c, fiber.StatusBadGateway, "Dịch vụ ASR không trả mã tác vụ")
	}
	started := time.Now()
	meeting.TaskStartedAt = &started
	meeting.TaskError = ""
	meeting.TaskProgress = 0
	if err := h.service.GetDB().Save(meeting).Error; err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "Không lưu được tác vụ")
	}
	if h.fileService != nil {
		// Re-open FormFile để lưu bản gốc (proxy đã stream xong, không có buffer)
		if saved, err := file.Open(); err == nil {
			if _, err := h.fileService.SaveFile(sourceAudioFilename(meeting, file.Filename), saved, meeting.ID); err != nil {
				log.Printf("Failed to save source audio for meeting %d: %v", meeting.ID, err)
			}
			saved.Close()
		}
	}

	// 3. Return polling UI if HTMX request
	if c.Get("HX-Request") != "" {
		return c.SendString(fmt.Sprintf(`
			<div class="card redirect-card" 
                 hx-get="/api/meetings/%d/status" 
                 hx-trigger="every 3s" 
                 hx-target="this" 
                 hx-swap="outerHTML">
				<div class="spinner-wrap">
					<div class="spinner-ring"></div>
					<div class="spinner-active"></div>
					<div class="spinner-icon">
						<i aria-hidden='true' class="fas fa-microchip txt-primary fs-lg"></i>
					</div>
				</div>
				<div>
<h3 class="fs-1 fw-700 txt-text">Đang xử lý âm thanh</h3>
<p class="fs-xs txt-muted mt-025">Hệ thống đã nhận tệp và đang bắt đầu chuyển thành văn bản.</p>
				</div>
<div class="progress-bar-track mx-auto">
<div class="progress-bar-ani"></div>
				</div>
				<div class="processing-grid mx-auto">
					<div class="card-info">
						<p class="font-mono-label">Cấu hình</p>
						<p class="font-mono-value">%s</p>
					</div>
					<div class="card-info">
						<p class="font-mono-label">Task ID</p>
						<p class="font-mono-value" style="word-break:break-all">%s</p>
					</div>
				</div>
			</div>
		`, meeting.ID, htmlpkg.EscapeString(asrConfig.Name), htmlpkg.EscapeString(meeting.TaskID)))
	}

	return c.JSON(meeting)
}

// Status requests only read durable state; the background reconciler saves ASR output.
func (h *MeetingHandler) GetMeetingStatus(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("Meeting not found")
	}
	if meeting.TaskError != "" || meeting.Status == "failed" {
		return c.SendString(fmt.Sprintf(`<div class="status-error-box" role="status">%s <button class="btn btn-secondary" hx-get="/api/meetings/%d/detail" hx-target="#main-area">Mở bản ghi và thử lại</button></div>`, htmlpkg.EscapeString(emptyFallback(meeting.TaskError, "Nhận dạng không thành công")), meeting.ID))
	}
	if meeting.Status == "completed" {
		return h.renderCompletedStatus(c, meeting.ID)
	}
	return c.SendString(fmt.Sprintf(`<div class="card status-card" role="status" aria-live="polite" hx-get="/api/meetings/%d/status" hx-trigger="every 3s" hx-target="this" hx-swap="outerHTML"><h3>Đang nhận dạng âm thanh</h3><p>%.0f%% — Bạn có thể đóng trang. Hệ thống sẽ tự lưu kết quả.</p><progress max="100" value="%.0f" aria-label="Tiến trình nhận dạng"></progress></div>`, meeting.ID, meeting.TaskProgress, meeting.TaskProgress))
}

// RetranscribeMeeting: nâng cấp chất lượng biên bản sau cuộc họp — re-ASR
// bản ghi âm gốc (batch, full-context) rồi ghi đè transcript streaming.
// The background reconciler imports results; UI polling only displays progress.
func (h *MeetingHandler) RetranscribeMeeting(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForEdit(c, uint(id))
	if err != nil {
		return h.errorResponse(c, fiber.StatusNotFound, "Không tìm thấy cuộc họp")
	}

	if meeting.Status == "processing" || meeting.Status == "upgrading" {
		return h.errorResponse(c, fiber.StatusConflict, "Cuộc họp đang được xử lý, vui lòng đợi")
	}

	// Ưu tiên bản ghi âm archive mới nhất của phiên realtime; fallback mọi file
	var audioFile *models.File
	var files []models.File
	h.service.GetDB().Where("meeting_id = ?", meeting.ID).Order("created_at DESC").Find(&files)
	for i := range files {
		ct := mediaContentType(files[i].Filename)
		if strings.HasPrefix(ct, "audio/") || strings.HasPrefix(ct, "video/") {
			audioFile = &files[i]
			break
		}
	}
	if audioFile == nil {
		return h.errorResponse(c, fiber.StatusUnprocessableEntity, "Không có bản ghi âm gốc để nâng cấp chất lượng")
	}

	// Config file (chunk 25s full-context) — chất lượng batch cao hơn realtime
	asrConfig := h.getAsrConfig(c)

	resp, err := h.proxyUploadToPythonFile(audioFile.Path, audioFile.Filename, "transcribe_file_async", asrConfig)
	if err != nil {
		log.Printf("Retranscribe: proxy error meeting %d: %v", meeting.ID, err)
		return h.errorResponse(c, fiber.StatusServiceUnavailable, "Không kết nối được dịch vụ nhận dạng giọng nói")
	}
	defer resp.Body.Close()

	var asyncResult struct {
		TaskID string `json:"task_id"`
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&asyncResult); err != nil || resp.StatusCode >= 400 {
		msg := asyncResult.Error
		if msg == "" {
			msg = "Dịch vụ nhận dạng giọng nói từ chối yêu cầu"
		}
		return h.errorResponse(c, fiber.StatusBadGateway, msg)
	}

	previousTaskID, previousStatus := meeting.TaskID, meeting.Status
	meeting.Status = "upgrading"
	meeting.TaskID = asyncResult.TaskID
	if meeting.TaskID == "" {
		return h.errorResponse(c, fiber.StatusBadGateway, "Dịch vụ ASR không trả mã tác vụ")
	}
	started := time.Now()
	meeting.TaskStartedAt = &started
	meeting.TaskError = ""
	meeting.TaskProgress = 0
	attached := h.service.GetDB().Model(&models.Meeting{}).Where("id = ? AND task_id = ? AND status = ?", meeting.ID, previousTaskID, previousStatus).Updates(map[string]interface{}{
		"status": meeting.Status, "task_id": meeting.TaskID, "task_started_at": started, "task_error": "", "task_progress": 0,
	})
	if attached.Error != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "Không lưu được tác vụ")
	}
	if attached.RowsAffected == 0 {
		return h.errorResponse(c, fiber.StatusConflict, "Cuộc họp đã thay đổi. Hãy tải lại bản ghi.")
	}

	log.Printf("Retranscribe: meeting %d upgraded task=%s (file=%s)", meeting.ID, asyncResult.TaskID, audioFile.Filename)
	return c.JSON(fiber.Map{
		"meeting_id": meeting.ID,
		"status":     "upgrading",
		"task_id":    asyncResult.TaskID,
	})
}

// proxyUploadToPythonFile stream file từ disk archive tới Python STT
// (không load cả file vào RAM) với filename gốc để giữ extension.
func (h *MeetingHandler) proxyUploadToPythonFile(path, originalName, endpoint string, asrConfig *models.UserAsrConfig) (*http.Response, error) {
	src, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer src.Close()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		part, partErr := mw.CreateFormFile("file", originalName)
		if partErr != nil {
			pw.CloseWithError(partErr)
			return
		}
		if _, err := io.Copy(part, src); err != nil {
			pw.CloseWithError(err)
			return
		}
		for _, field := range asrConfigFormFields(asrConfig) {
			if err := mw.WriteField(field.name, field.value); err != nil {
				pw.CloseWithError(err)
				return
			}
		}
		pw.CloseWithError(mw.Close())
	}()

	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/%s", h.sttClient.ServiceURL, endpoint), pr)
	if err != nil {
		_ = pw.Close()
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := h.httpClient.Do(req)
	if err != nil {
		_ = pw.Close()
		return nil, err
	}
	return resp, nil
}

func (h *MeetingHandler) renderCompletedStatus(c *fiber.Ctx, meetingID uint) error {
	return c.SendString(fmt.Sprintf(`
		<div class="card status-card"
		     hx-get="/api/meetings/%d/detail" hx-target="#main-area" hx-swap="innerHTML" hx-trigger="load delay:300ms">
			<div class="status-loading-box">
				<i aria-hidden='true' class="fas fa-check-double"></i>
			</div>
			<div>
				<h3 class="status-title">Đã xử lý xong</h3>
				<p class="status-desc mt-02">Đang chuyển tới kết quả...</p>
			</div>
		</div>
	`, meetingID))
}

func (h *MeetingHandler) GetTranscription(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Không tìm thấy cuộc họp."})
	}
	var transcript models.Transcript
	if err := h.service.GetDB().Where("meeting_id = ?", meeting.ID).First(&transcript).Error; err != nil {
		return c.JSON(fiber.Map{"text": "", "segments": []interface{}{}})
	}
	var segments []interface{}
	if err := json.Unmarshal([]byte(transcript.Segments), &segments); err != nil {
		log.Printf("Giải mã segments hỏng (meeting=%d): %v", meeting.ID, err)
	}
	return c.JSON(fiber.Map{
		"text":     transcript.Text,
		"segments": segments,
	})
}

func (h *MeetingHandler) SubmitCorrection(c *fiber.Ctx) error {
	type Request struct {
		TranscriptID  uint   `json:"transcript_id"`
		OriginalText  string `json:"original_text"`
		CorrectedText string `json:"corrected_text"`
	}
	var req Request
	if err := h.parseBody(c, &req); err != nil {
		return err
	}

	transcript, err := h.getTranscriptForCurrentUser(c, req.TranscriptID)
	if err != nil {
		return h.errorResponse(c, fiber.StatusNotFound, "Transcript not found")
	}
	if strings.TrimSpace(req.OriginalText) == "" {
		req.OriginalText = transcript.Text
	}

	correction, err := h.service.AddCorrection(req.TranscriptID, req.OriginalText, req.CorrectedText)
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}

	// Update the main transcript text as well
	h.service.GetDB().Model(&models.Transcript{}).Where("id = ?", req.TranscriptID).Update("text", req.CorrectedText)

	if c.Get("HX-Request") != "" {
		return c.SendString("<span class='saved-msg'><i aria-hidden='true' class='fas fa-check mr-025'></i>Đã lưu</span>")
	}

	return c.Status(fiber.StatusCreated).JSON(correction)
}

func (h *MeetingHandler) SubmitSegmentCorrection(c *fiber.Ctx) error {
	type Request struct {
		TranscriptID uint   `json:"transcript_id"`
		SegmentIndex int    `json:"segment_index"`
		Text         string `json:"text"`
	}
	var req Request
	if err := h.parseBody(c, &req); err != nil {
		return err
	}

	transcript, err := h.getTranscriptForCurrentUser(c, req.TranscriptID)
	if err != nil {
		return h.errorResponse(c, fiber.StatusNotFound, "Transcript not found")
	}

	var originalSegment models.Segment
	var segments []models.Segment
	if err := json.Unmarshal([]byte(transcript.Segments), &segments); err == nil && req.SegmentIndex >= 0 && req.SegmentIndex < len(segments) {
		originalSegment = segments[req.SegmentIndex]
	}

	err = h.service.UpdateSegment(req.TranscriptID, req.SegmentIndex, req.Text)
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}
	if strings.TrimSpace(originalSegment.Text) != strings.TrimSpace(req.Text) {
		if _, err := h.service.AddSegmentCorrection(req.TranscriptID, req.SegmentIndex, originalSegment.Text, req.Text, originalSegment.Speaker, originalSegment.Start, originalSegment.End); err != nil {
			log.Printf("Failed to save segment correction metadata: %v", err)
		}
	}

	if c.Get("HX-Request") != "" {
		return c.SendString("<span class='saved-msg-ani'><i aria-hidden='true' class='fas fa-check mr-025'></i>Đã lưu</span>")
	}

	return c.SendStatus(fiber.StatusOK)
}

func userVocab(cfg *models.UserAsrConfig, err error) []string {
	if err != nil || cfg == nil {
		return nil
	}
	var vocab []string
	for _, p := range strings.Split(cfg.PhraseList, ",") {
		if t := strings.TrimSpace(p); t != "" {
			vocab = append(vocab, t)
		}
	}
	return vocab
}

func (h *MeetingHandler) AICorrectTranscript(c *fiber.Ctx) error {
	type Request struct {
		Text string `json:"text"`
	}
	var req Request
	if err := h.parseBody(c, &req); err != nil {
		return err
	}
	if strings.TrimSpace(req.Text) == "" {
		return h.errorResponse(c, fiber.StatusBadRequest, "Text is required")
	}

	userID := currentUserID(c)
	if !h.aiService.IsConfigured(userID) {
		return h.errorResponse(c, fiber.StatusBadRequest,
			"Chưa cấu hình AI provider. Vào Cài đặt → AI Provider để thiết lập.")
	}

	// Chunking phía service đã làm mỗi request nhỏ; tổng thời gian tỉ lệ số
	// chunk (mỗi chunk ~5-10s). 3 phút đủ cho transcript ~3000 dòng.
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	segments := buildTranscriptSegments(req.Text)
	if len(segments) == 0 {
		return h.errorResponse(c, fiber.StatusBadRequest, "Transcript trống")
	}

	vocab := userVocab(h.asrConfigService.GetDefaultRealtimeConfig(userID))
	correction, err := h.aiService.CorrectTranscript(ctx, userID, segments, vocab)
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}

	if correction.Confidence != "low" && len(correction.Corrections) > 0 {
		// correctedText luôn được gán ở dưới (ghép lại từ lines) — khởi tạo bằng
		// req.Text chỉ tạo ra một phép gán chết.
		var correctedText string
		lines := strings.Split(req.Text, "\n")
		segToLine := make([]int, len(segments))
		for i := range segToLine {
			segToLine[i] = -1
		}
		segIdx := 0
		for li, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if segIdx < len(segToLine) {
				segToLine[segIdx] = li
			}
			segIdx++
		}
		// Ghi đè theo index: corr.Original (thân bài lúc gửi) phải còn khớp
		// phần thân của dòng — chống hallucinate index ghi nhầm dòng khác.
		// Speaker label được giữ nguyên: chỉ thay phần thân sau nhãn.
		for _, corr := range correction.Corrections {
			idx := corr.Index
			if idx < 0 || idx >= len(segments) {
				continue
			}
			li := segToLine[idx]
			if li < 0 || li >= len(lines) {
				continue
			}
			line := lines[li]
			trimmed := strings.TrimSpace(line)
			if trimmed != segments[idx].Text {
				continue
			}
			lead := ""
			body := trimmed
			if m := services.SpeakerLabelFind(line); m != nil {
				lead = line[:m[0]]
				body = strings.TrimSpace(line[m[0]:])
			}
			if body != corr.Original {
				continue
			}
			lines[li] = lead + corr.Corrected
		}
		correctedText = strings.Join(lines, "\n")
		log.Printf("AI correct meeting=%s: %d/%d dòng được sửa (confidence=%s)",
			c.Params("meetingId"), len(correction.Corrections), len(segments), correction.Confidence)

		// Try to find transcript and save (non-blocking for UI)
		meetingID := c.Params("meetingId")
		if meetingID != "" {
			if mid, parseErr := strconv.ParseUint(meetingID, 10, 64); parseErr == nil {
				var transcript models.Transcript
				if h.service.GetDB().Where("meeting_id = ?", uint(mid)).First(&transcript).Error == nil {
					if _, err := h.service.AddCorrection(transcript.ID, req.Text, correctedText); err != nil {
						log.Printf("Lưu bản sửa thất bại (transcript=%d): %v", transcript.ID, err)
					}
					h.service.GetDB().Model(&transcript).Update("text", correctedText)
				}
			}
		}

		return c.JSON(fiber.Map{
			"original_text":  req.Text,
			"corrected_text": correctedText,
			"corrections":    correction.Corrections,
			"confidence":     correction.Confidence,
		})
	}

	return c.JSON(fiber.Map{
		"original_text":  req.Text,
		"corrected_text": req.Text,
		"corrections":    []services.SegmentCorrection{},
		"confidence":     correction.Confidence,
		"message":        "Không phát hiện lỗi cần sửa hoặc confidence thấp",
	})
}

func buildTranscriptSegments(text string) []services.TranscriptSegment {
	lines := strings.Split(text, "\n")
	segments := make([]services.TranscriptSegment, 0, len(lines))
	idx := 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		segments = append(segments, services.TranscriptSegment{
			Index: idx,
			Text:  line,
		})
		idx++
	}
	return segments
}

func (h *MeetingHandler) ExportCorrectionDataset(c *fiber.Ctx) error {
	rows, err := h.buildCorrectionDatasetRows(currentUserID(c), currentOrgID(c), currentRole(c))
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}

	payload, err := buildCorrectionDatasetZip(rows)
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "Không tạo được dataset")
	}

	filename := fmt.Sprintf("asr_correction_dataset_%s.zip", time.Now().Format("20060102_150405"))
	c.Set("Content-Type", "application/zip")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	return c.Send(payload)
}

func (h *MeetingHandler) buildCorrectionDatasetRows(userID, orgID uint, role string) ([]correctionDatasetRow, error) {
	meetings, err := h.service.GetMeetingsForScope(userID, orgID, role, "")
	if err != nil {
		return nil, err
	}
	if len(meetings) == 0 {
		return []correctionDatasetRow{}, nil
	}

	meetingIDs := make([]uint, 0, len(meetings))
	for _, meeting := range meetings {
		meetingIDs = append(meetingIDs, meeting.ID)
	}

	var transcripts []models.Transcript
	if err := h.service.GetDB().Where("meeting_id IN ?", meetingIDs).Find(&transcripts).Error; err != nil {
		return nil, err
	}
	if len(transcripts) == 0 {
		return []correctionDatasetRow{}, nil
	}

	transcriptMeeting := make(map[uint]uint, len(transcripts))
	transcriptIDs := make([]uint, 0, len(transcripts))
	for _, transcript := range transcripts {
		transcriptIDs = append(transcriptIDs, transcript.ID)
		transcriptMeeting[transcript.ID] = transcript.MeetingID
	}

	var corrections []models.Correction
	if err := h.service.GetDB().Where("transcript_id IN ?", transcriptIDs).Order("id ASC").Find(&corrections).Error; err != nil {
		return nil, err
	}

	rows := make([]correctionDatasetRow, 0, len(corrections))
	for _, correction := range corrections {
		original := strings.TrimSpace(correction.OriginalText)
		corrected := strings.TrimSpace(correction.CorrectedText)
		if original == "" && corrected == "" {
			continue
		}
		meetingID := transcriptMeeting[correction.TranscriptID]
		rows = append(rows, correctionDatasetRow{
			ID:            fmt.Sprintf("meeting-%d-transcript-%d-correction-%d", meetingID, correction.TranscriptID, correction.ID),
			MeetingID:     meetingID,
			TranscriptID:  correction.TranscriptID,
			CorrectionID:  correction.ID,
			SegmentIndex:  correction.SegmentIndex,
			Speaker:       correction.Speaker,
			Start:         correction.Start,
			End:           correction.End,
			OriginalText:  original,
			CorrectedText: corrected,
			ErrorType:     correction.ErrorType,
			DeltaChars:    correction.DeltaChars,
			DeltaWords:    correction.DeltaWords,
			WER:           correction.WER,
			CER:           correction.CER,
			CreatedAt:     correction.CreatedAt.Format(time.RFC3339),
		})
	}
	return rows, nil
}

func buildCorrectionDatasetZip(rows []correctionDatasetRow) ([]byte, error) {
	var buffer bytes.Buffer
	zipWriter := zip.NewWriter(&buffer)

	splits := map[string][]correctionDatasetRow{
		"train": {},
		"dev":   {},
		"test":  {},
	}
	for _, row := range rows {
		split := correctionDatasetSplit(row.CorrectionID)
		splits[split] = append(splits[split], row)
	}

	manifest := map[string]interface{}{
		"format":      "e-notebook-asr-corrections-v1",
		"description": "User correction dataset. original_text is ASR output; corrected_text is user-approved text.",
		"created_at":  time.Now().Format(time.RFC3339),
		"total":       len(rows),
		"train":       len(splits["train"]),
		"dev":         len(splits["dev"]),
		"test":        len(splits["test"]),
		"split_rule":  "stable by correction_id modulo 10: 0-7 train, 8 dev, 9 test",
	}
	if err := writeZipJSON(zipWriter, "manifest.json", manifest); err != nil {
		_ = zipWriter.Close()
		return nil, err
	}
	for _, split := range []string{"train", "dev", "test"} {
		if err := writeCorrectionJSONL(zipWriter, split+".jsonl", splits[split]); err != nil {
			_ = zipWriter.Close()
			return nil, err
		}
	}
	if err := zipWriter.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func correctionDatasetSplit(correctionID uint) string {
	switch correctionID % 10 {
	case 8:
		return "dev"
	case 9:
		return "test"
	default:
		return "train"
	}
}

func writeZipJSON(zipWriter *zip.Writer, name string, value interface{}) error {
	writer, err := zipWriter.Create(name)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func writeCorrectionJSONL(zipWriter *zip.Writer, name string, rows []correctionDatasetRow) error {
	writer, err := zipWriter.Create(name)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(writer)
	for _, row := range rows {
		if err := encoder.Encode(row); err != nil {
			return err
		}
	}
	return nil
}

func (h *MeetingHandler) SaveTranscriptDocument(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	if id <= 0 {
		return h.errorResponse(c, fiber.StatusBadRequest, "Invalid transcript id")
	}

	type Request struct {
		HTML string `json:"html" form:"html"`
		Text string `json:"text" form:"text"`
	}
	var req Request
	if err := h.parseBody(c, &req); err != nil {
		return err
	}

	if _, err := h.getTranscriptForCurrentUser(c, uint(id)); err != nil {
		return h.errorResponse(c, fiber.StatusNotFound, "Transcript not found")
	}

	cleanText := strings.TrimSpace(req.Text)
	cleanHTML := sanitizeTranscriptHTML(req.HTML)
	if strings.TrimSpace(cleanHTML) == "" && cleanText != "" {
		cleanHTML = transcriptPlainTextToHTML(cleanText)
	}

	if err := h.service.UpdateTranscriptDocument(uint(id), cleanText, cleanHTML); err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}

	return c.JSON(fiber.Map{"status": "ok"})
}

func (h *MeetingHandler) ExportDocx(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		return h.errorResponse(c, fiber.StatusNotFound, "Meeting not found")
	}

	var transcript models.Transcript
	h.service.GetDB().Where("meeting_id = ?", meeting.ID).First(&transcript)
	_ = h.service.EnsureReadableTranscriptText(&transcript)

	var savedSummary *services.MeetingAISummary
	if summary, _, err := h.service.GetSavedAISummary(meeting.ID); err == nil {
		savedSummary = summary
	}

	// Tài liệu xuất ra giấy tờ cũng phải nói thật về xuất xứ: biên bản đọc bản ghi ở phiên bản nào,
	// đã được người đối chiếu chưa, và bản ghi có đổi sau khi biên bản được tạo hay không.
	// Chỉ hỏi trạng thái khi THỰC SỰ có biên bản — hỏi khi không có sẽ ghi log lỗi vô ích.
	var summaryStatus *services.AISummaryStatus
	if savedSummary != nil {
		var row models.MeetingAISummary
		h.service.GetDB().Where("meeting_id = ?", meeting.ID).First(&row)
		transcriptText := strings.TrimSpace(transcript.Text)
		if transcriptText == "" {
			transcriptText = htmlToPlainText(transcript.RichText)
		}
		// Hash rỗng = biên bản cũ trước khi có kiểm chứng ⇒ KHÔNG kết luận là "cũ" (không đủ dữ liệu).
		hashStale := row.TranscriptHash != "" && row.TranscriptHash != services.TranscriptHash(transcriptText)
		summaryStatus = h.summaryMetaFor(meeting.ID, row.Model, "saved", hashStale).Status
	}

	docxBytes, err := buildMeetingDocx(meeting, transcript, savedSummary, summaryStatus)
	if err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, "Không tạo được file Word")
	}

	filename := meetingDocxFilename(meeting)
	c.Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", fmt.Sprintf("Bien_ban_%d.docx", meeting.ID), url.PathEscape(filename)))

	return c.Send(docxBytes)
}

func buildMeetingDocx(meeting *models.Meeting, transcript models.Transcript, summary *services.MeetingAISummary, status *services.AISummaryStatus) ([]byte, error) {
	var buffer bytes.Buffer
	zipWriter := zip.NewWriter(&buffer)

	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
	<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
	<Default Extension="xml" ContentType="application/xml"/>
	<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
	<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
</Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
	<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`,
		"word/styles.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
	<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:rPr><w:b/><w:sz w:val="36"/></w:rPr></w:style>
	<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:rPr><w:b/><w:sz w:val="28"/></w:rPr></w:style>
</w:styles>`,
		"word/document.xml": buildMeetingDocumentXML(meeting, transcript, summary, status),
	}

	for name, content := range files {
		writer, err := zipWriter.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			return nil, err
		}
	}
	if err := zipWriter.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// summaryVerified — biên bản đã được người đọc đối chiếu hay chưa. Thiếu trạng thái (bản ghi cũ
// trước khi có kiểm chứng) nghĩa là CHƯA: không suy đoán theo hướng có lợi.
func summaryVerified(status *services.AISummaryStatus) bool {
	return status != nil && status.ReviewStatus == services.ReviewStatusVerified
}

func buildMeetingDocumentXML(meeting *models.Meeting, transcript models.Transcript, summary *services.MeetingAISummary, status *services.AISummaryStatus) string {
	transcriptText := strings.TrimSpace(transcript.Text)
	if transcriptText == "" {
		transcriptText = htmlToPlainText(transcript.RichText)
	}
	if transcriptText == "" {
		transcriptText = "Chưa có nội dung văn bản."
	}

	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	body.WriteString(docxParagraph("Biên bản cuộc họp", "Title", true))
	body.WriteString(docxParagraph("Tên cuộc họp: "+meeting.Title, "", false))
	body.WriteString(docxParagraph("Thời gian: "+vnTime(meeting.StartTime).Format("15:04, 02/01/2006"), "", false))
	body.WriteString(docxParagraph("Trạng thái: "+meeting.Status, "", false))
	body.WriteString(docxParagraph("Ngày xuất: "+time.Now().In(vnLoc).Format("02/01/2006"), "", false))
	if summary != nil {
		// Xuất xứ đặt TRƯỚC nội dung tóm tắt: người đọc bản in cần biết mình đang cầm bản nháp
		// hay bản đã đối chiếu TRƯỚC khi đọc nội dung, không phải sau.
		if status != nil && (status.SummaryRevision > 0 || status.CurrentRevision > 0) {
			body.WriteString(docxParagraph(fmt.Sprintf("Biên bản đọc bản ghi phiên bản #%d · bản ghi hiện tại #%d",
				status.SummaryRevision, status.CurrentRevision), "", false))
		}
		if summaryVerified(status) {
			body.WriteString(docxParagraph("Trạng thái kiểm: đã kiểm.", "", false))
		} else {
			body.WriteString(docxParagraph("Trạng thái kiểm: CHƯA kiểm chứng — nội dung tóm tắt do AI tạo và chưa có người đối chiếu với bản ghi.", "", false))
		}
		if status != nil && status.Stale {
			body.WriteString(docxParagraph("Bản ghi đã thay đổi sau khi biên bản được tạo: nội dung dưới đây có thể không khớp với bản ghi hiện tại.", "", false))
		}
		if status != nil && status.RejectedCitations > 0 {
			body.WriteString(docxParagraph(fmt.Sprintf("Có %d trích dẫn không tìm thấy trong bản ghi nên đã bị loại bỏ.", status.RejectedCitations), "", false))
		}
		body.WriteString(docxParagraph("Tóm tắt", "Heading1", true))
		if strings.TrimSpace(summary.Overview) != "" {
			body.WriteString(docxParagraph(summary.Overview, "", false))
		}
		body.WriteString(docxBulletSection("Ý chính", summary.KeyPoints))
		body.WriteString(docxBulletSection("Quyết định", summary.Decisions))
		body.WriteString(docxBulletSection("Việc cần làm", summary.ActionItems))
	}
	body.WriteString(docxParagraph("Nội dung chi tiết", "Heading1", true))
	for _, paragraph := range splitDocxParagraphs(transcriptText) {
		body.WriteString(docxParagraph(paragraph, "", false))
	}
	body.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr></w:body></w:document>`)
	return body.String()
}

func docxBulletSection(title string, items []string) string {
	if len(items) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString(docxParagraph(title, "Heading1", true))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		builder.WriteString(docxParagraph("- "+item, "", false))
	}
	return builder.String()
}

func docxParagraph(text string, style string, bold bool) string {
	var props strings.Builder
	if style != "" {
		props.WriteString(`<w:pPr><w:pStyle w:val="`)
		props.WriteString(htmlpkg.EscapeString(style))
		props.WriteString(`"/></w:pPr>`)
	}
	runProps := ""
	if bold {
		runProps = "<w:rPr><w:b/></w:rPr>"
	}
	return fmt.Sprintf("<w:p>%s<w:r>%s<w:t xml:space=\"preserve\">%s</w:t></w:r></w:p>", props.String(), runProps, htmlpkg.EscapeString(text))
}

func splitDocxParagraphs(text string) []string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	paragraphs := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			paragraphs = append(paragraphs, line)
		}
	}
	if len(paragraphs) == 0 {
		return []string{text}
	}
	return paragraphs
}

func sourceAudioFilename(meeting *models.Meeting, originalName string) string {
	ext := strings.ToLower(filepath.Ext(originalName))
	if ext == "" {
		ext = ".webm"
	}
	return fmt.Sprintf("Audio_%s%s", meetingFilenameStem(meeting), ext)
}

func meetingDocxFilename(meeting *models.Meeting) string {
	return fmt.Sprintf("Bien_ban_%s.docx", meetingFilenameStem(meeting))
}

func meetingFilenameStem(meeting *models.Meeting) string {
	title := safeFilenamePart(meeting.Title, 80)
	if title == "" {
		title = fmt.Sprintf("cuoc_hop_%d", meeting.ID)
	}
	when := meeting.StartTime
	if when.IsZero() {
		when = meeting.CreatedAt
	}
	if when.IsZero() {
		when = time.Now()
	}
	return fmt.Sprintf("%s_%s", vnTime(when).Format("20060102_1504"), title)
}

func safeFilenamePart(value string, maxRunes int) string {
	value = strings.TrimSpace(filepath.Base(value))
	if value == "." || value == string(filepath.Separator) {
		value = ""
	}
	replacer := strings.NewReplacer(
		"<", " ", ">", " ", ":", " ", `"`, " ", "/", " ", `\`, " ",
		"|", " ", "?", " ", "*", " ", "\r", " ", "\n", " ", "\t", " ",
	)
	value = replacer.Replace(value)
	value = strings.Join(strings.Fields(value), "_")
	value = strings.Trim(value, "._- ")
	if maxRunes > 0 {
		runes := []rune(value)
		if len(runes) > maxRunes {
			value = string(runes[:maxRunes])
			value = strings.Trim(value, "._- ")
		}
	}
	return value
}

func htmlToPlainText(value string) string {
	value = sanitizeTranscriptHTML(value)
	replacements := []struct {
		old string
		new string
	}{
		{"</p>", "\n"}, {"</div>", "\n"}, {"<br>", "\n"}, {"<br/>", "\n"}, {"<br />", "\n"},
	}
	for _, replacement := range replacements {
		value = strings.ReplaceAll(value, replacement.old, replacement.new)
	}
	tagRe := regexp.MustCompile(`<[^>]+>`)
	value = tagRe.ReplaceAllString(value, "")
	value = htmlpkg.UnescapeString(value)
	return strings.TrimSpace(value)
}

// aiTranscript — bản transcript đưa cho AI (W08): mỗi đoạn một dòng, số trong []
// là CHỈ SỐ ĐOẠN, để citations trỏ đúng đoạn và mốc thời gian khi bấm vào.
func (h *MeetingHandler) aiTranscript(meeting *models.Meeting, transcript models.Transcript) string {
	if meeting == nil {
		return ""
	}
	if h.service == nil {
		return transcript.Text
	}
	return h.service.AITranscriptWithSegmentIndex(meeting.ID, transcript.Text, transcript.Segments)
}

func (h *MeetingHandler) GetSummary(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("<div class='err-msg-mono'>Không tìm thấy cuộc họp.</div>")
	}

	var transcript models.Transcript
	if err := h.service.GetDB().Where("meeting_id = ?", id).First(&transcript).Error; err != nil || strings.TrimSpace(transcript.Text) == "" {
		return c.SendString(`
			<div class="flex-col gap-05">
				<p class="txt-muted fs-xs">Chưa có transcript để tạo tóm tắt.</p>
				<p class="fs-xs txt-dim">Khi xử lý realtime hoặc file hoàn tất, khu vực này sẽ dùng nội dung thật thay vì dữ liệu mẫu.</p>
			</div>
		`)
	}
	_ = h.service.EnsureReadableTranscriptText(&transcript)

	// Hạn 240 giây: cuộc họp DÀI được chia thành nhiều phần, mỗi phần một lời gọi AI (xem
	// ai_summary_mapreduce.go), nên tổng thời gian lớn hơn hẳn một lời gọi. Để 70 giây như
	// trước thì cuộc họp dài bị cắt ngang giữa lúc đang tóm tắt.
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	aiError, aiGuidance := "", ""
	userID := currentUserID(c)
	templateID, _ := strconv.Atoi(c.Query("template_id"))
	// Việc nền đang tóm tắt: hiện khung chờ và tự hỏi lại, KHÔNG gọi AI lần nữa.
	if c.Query("refresh") != "1" && isAutoSummaryPending(meeting.ID) {
		return c.SendString(`<div class="ai-pending" role="status" aria-live="polite"
			hx-get="/api/meetings/` + strconv.Itoa(id) + `/summary" hx-trigger="every 3s" hx-target="this" hx-swap="outerHTML">
			<span class="sr-only">Đang tóm tắt…</span>
			<span class="ai-pending-line ai-pending-90"></span>
			<span class="ai-pending-line ai-pending-100"></span>
			<span class="ai-pending-line ai-pending-70"></span>
			<span class="ai-pending-line ai-pending-85"></span>
		</div>`)
	}
	if c.Query("refresh") != "1" {
		if savedSummary, savedMeta, err := h.service.GetSavedAISummary(meeting.ID); err == nil {
			stale := savedMeta.TranscriptHash != services.TranscriptHash(transcript.Text)
			return c.SendString(stagePendingHiddenOOB + h.renderAISummary(savedSummary, id, userID,
				h.summaryMetaFor(meeting.ID, savedMeta.Model, "saved", stale), 0))
		}
	}
	summarize := func(ctx context.Context) (*services.MeetingAISummary, error) {
		if templateID > 0 {
			return h.aiService.SummarizeMeetingWithTemplate(ctx, userID, uint(templateID), meeting.Title, h.aiTranscript(meeting, transcript))
		}
		return h.aiService.SummarizeMeeting(ctx, userID, meeting.Title, h.aiTranscript(meeting, transcript))
	}
	if summary, err := summarize(ctx); err == nil {
		modelName := h.aiService.ModelName(userID)
		if _, saveErr := h.service.SaveAISummary(meeting.ID, userID, modelName, transcript.Text, summary); saveErr != nil {
			log.Printf("AI summary auto-save failed for meeting %d: %v", meeting.ID, saveErr)
			return c.SendString(h.renderAISummary(summary, id, userID,
				h.summaryMetaFor(meeting.ID, modelName, "draft", false), templateID))
		}
		return c.SendString(h.renderAISummary(summary, id, userID,
			h.summaryMetaFor(meeting.ID, modelName, "saved", false), templateID))
	} else {
		aiError = err.Error()
		// W06: tầng dịch vụ đã phân loại lỗi AI (mã máy đọc được + hướng dẫn xử lý).
		// Banner phải cho người vận hành thấy hai thứ đó để tra log theo mã, thay vì
		// chỉ một câu lỗi thô không nói được phải làm gì.
		aiGuidance = aiFailureGuidanceHTML(err)
		log.Printf("AI summary failed for meeting %d: %v", meeting.ID, err)
	}

	cleanText := strings.Join(strings.Fields(transcript.Text), " ")
	runes := []rune(cleanText)
	excerpt := cleanText
	if len(runes) > 420 {
		excerpt = string(runes[:420]) + "..."
	}

	html := fmt.Sprintf(summaryErrorHTML,
		aiGuidance, htmlpkg.EscapeString(aiError), htmlpkg.EscapeString(excerpt), id)

	// HTMX KHÔNG hoán đổi nội dung khi mã lỗi 4xx/5xx ⇒ trả 502 kèm banner thì banner KHÔNG bao
	// giờ tới mắt người dùng: vùng #summary-content đứng yên như bị treo, và mã lỗi/hướng dẫn
	// (thứ duy nhất nói được phải sửa gì) bị nuốt. Lượt gọi từ giao diện (HX-Request) trả 200
	// kèm banner; phía máy đọc (script kiểm, giám sát) vẫn nhận 502 như trước.
	if c.Get("HX-Request") != "" {
		return c.SendString(html)
	}
	return c.Status(fiber.StatusBadGateway).SendString(html)
}

// aiFailureGuidanceHTML — dòng "mã lỗi + hướng dẫn" cho banner lỗi AI trên màn hình cuộc họp.
//
// W06 (phần còn lại): lỗi AI đã được phân loại ở tầng dịch vụ thành mã máy đọc được kèm hướng
// dẫn xử lý cho người vận hành; banner phải hiện hai thứ đó (mã để tra log/correlation) chứ
// không chỉ một câu lỗi thô. Lỗi KHÔNG thuộc ma trận AI (lỗi mạng của tầng khác...) trả chuỗi
// rỗng — banner giữ nguyên như trước, không thêm dòng trống vô nghĩa.
func aiFailureGuidanceHTML(err error) string {
	var failure *services.AIFailure
	if !errors.As(err, &failure) {
		return ""
	}
	code := strings.TrimSpace(failure.Code())
	hint := strings.TrimSpace(failure.Hint())
	if code == "" && hint == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<div class="text-xs text-dim" style="margin-top:0.35rem">`)
	if code != "" {
		b.WriteString(`Mã lỗi: <span class="font-mono">` + htmlpkg.EscapeString(code) + `</span>`)
	}
	if hint != "" {
		if code != "" {
			b.WriteString(" — ")
		}
		b.WriteString(htmlpkg.EscapeString(hint))
	}
	b.WriteString(`</div>`)
	return b.String()
}

func (h *MeetingHandler) SaveAISummary(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForEdit(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("<div class='err-msg-mono'>Không tìm thấy cuộc họp.</div>")
	}

	var transcript models.Transcript
	if err := h.service.GetDB().Where("meeting_id = ?", id).First(&transcript).Error; err != nil || strings.TrimSpace(transcript.Text) == "" {
		return c.SendString(`<p class="txt-dim fs-xs">Chưa có transcript để lưu tóm tắt.</p>`)
	}

	// Cùng lý do như GetSummary: cuộc họp dài chia nhiều phần, mỗi phần một lời gọi AI.
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()

	userID := currentUserID(c)
	templateID, _ := strconv.Atoi(c.Query("template_id"))
	var summary *services.MeetingAISummary
	if templateID > 0 {
		summary, err = h.aiService.SummarizeMeetingWithTemplate(ctx, userID, uint(templateID), meeting.Title, h.aiTranscript(meeting, transcript))
	} else {
		summary, err = h.aiService.SummarizeMeeting(ctx, userID, meeting.Title, h.aiTranscript(meeting, transcript))
	}
	if err != nil {
		log.Printf("AI summary save failed for meeting %d: %v", meeting.ID, err)
		banner := fmt.Sprintf(`
<div class="alert-box">
<i aria-hidden='true' class="fas fa-triangle-exclamation mr-025"></i>
				Chưa lưu được bản tóm tắt vì AI provider lỗi.
				<div class="evidence-meta">%s</div>
			</div>
		`, htmlpkg.EscapeString(err.Error()))
		// Cùng lý do như GetSummary: HTMX không hoán đổi khi mã lỗi, nên lượt bấm từ giao diện
		// phải nhận 200 kèm banner; phía máy đọc vẫn nhận 502.
		if c.Get("HX-Request") != "" {
			return c.SendString(banner)
		}
		return c.Status(fiber.StatusBadGateway).SendString(banner)
	}

	modelName := h.aiService.ModelName(userID)
	if _, err := h.service.SaveAISummary(meeting.ID, userID, modelName, transcript.Text, summary); err != nil {
		banner := fmt.Sprintf(`
<div class="alert-error">
				Không ghi được bản tóm tắt vào cơ sở dữ liệu: %s
			</div>
		`, htmlpkg.EscapeString(err.Error()))
		if c.Get("HX-Request") != "" {
			return c.SendString(banner)
		}
		return c.Status(fiber.StatusInternalServerError).SendString(banner)
	}

	return c.SendString(h.renderAISummary(summary, id, userID,
		h.summaryMetaFor(meeting.ID, modelName, "saved", false), templateID))
}

// MarkAISummaryReviewed — đánh dấu / bỏ đánh dấu "đã kiểm" cho biên bản đã lưu.
//
// Một nút tự đánh dấu của người đọc, KHÔNG phải chuỗi phê duyệt nhiều cấp. Nhưng nó không được
// phép nói dối: bản ghi đã đổi sau khi biên bản được tạo thì phải tạo lại biên bản trước — nếu
// không, "đã kiểm" là xác nhận một nội dung không còn tồn tại.
func (h *MeetingHandler) MarkAISummaryReviewed(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForEdit(c, uint(id))
	if err != nil {
		// Thiếu quyền sửa và không tồn tại trả CÙNG 404 (W12) — không tiết lộ cuộc họp có tồn tại.
		return c.Status(fiber.StatusNotFound).SendString("<div class='err-msg-mono'>Không tìm thấy cuộc họp.</div>")
	}

	verified := strings.EqualFold(strings.TrimSpace(c.FormValue("verified")), "true")
	if _, err := h.service.MarkAISummaryReviewed(meeting.ID, verified); err != nil {
		if errors.Is(err, services.ErrSummaryStale) {
			// HTTP 200 kèm thẻ báo lỗi: HTMX không hoán đổi nội dung khi gặp mã lỗi.
			return c.SendString(`<div class="warning-box"><i aria-hidden='true' class="fas fa-triangle-exclamation gap-icon"></i> Bản ghi đã thay đổi sau khi biên bản được tạo. Hãy gọi lại AI và lưu bản mới trước khi đánh dấu đã kiểm.</div>`)
		}
		log.Printf("Không đổi được trạng thái kiểm của biên bản %d: %v", meeting.ID, err)
		return c.SendString(`<div class="warning-box">Chưa có biên bản đã lưu để đánh dấu. Hãy tạo và lưu biên bản trước.</div>`)
	}

	summary, meta, err := h.service.GetSavedAISummary(meeting.ID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("<div class='err-msg-mono'>Không tìm thấy biên bản.</div>")
	}
	var transcript models.Transcript
	stale := false
	if err := h.service.GetDB().Where("meeting_id = ?", meeting.ID).First(&transcript).Error; err == nil {
		stale = meta.TranscriptHash != services.TranscriptHash(transcript.Text)
	}
	return c.SendString(h.renderAISummary(summary, id, currentUserID(c),
		h.summaryMetaFor(meeting.ID, meta.Model, "saved", stale), 0))
}

func (h *MeetingHandler) UpdateAISummary(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForEdit(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("<div class='err-msg-mono'>Không tìm thấy cuộc họp.</div>")
	}

	var transcript models.Transcript
	if err := h.service.GetDB().Where("meeting_id = ?", id).First(&transcript).Error; err != nil {
		return c.SendString(`<p class="txt-dim fs-xs">Chưa có transcript để lưu tóm tắt.</p>`)
	}

	overview := strings.TrimSpace(c.FormValue("overview"))
	keyPoints := splitSummaryLines(c.FormValue("key_points"))
	decisions := splitSummaryLines(c.FormValue("decisions"))
	actionItems := splitSummaryLines(c.FormValue("action_items"))
	modelName := "manual"
	if saved, meta, err := h.service.GetSavedAISummary(meeting.ID); err == nil {
		if overview == "" {
			overview = saved.Overview
		}
		if model := strings.TrimSpace(meta.Model); model != "" {
			modelName = model + " + chỉnh sửa"
		}
	}
	if overview == "" {
		overview = "Chưa có nội dung tóm tắt."
	}

	summary := &services.MeetingAISummary{
		Overview:    overview,
		KeyPoints:   keyPoints,
		Decisions:   decisions,
		ActionItems: actionItems,
	}
	if _, err := h.service.SaveAISummary(meeting.ID, currentUserID(c), modelName, transcript.Text, summary); err != nil {
		return c.SendString(fmt.Sprintf(`<div class="warning-box">Không lưu được tóm tắt: %s</div>`, htmlpkg.EscapeString(err.Error())))
	}
	return c.SendString(h.renderAISummary(summary, id, currentUserID(c),
		h.summaryMetaFor(meeting.ID, modelName, "saved", false), 0))
}

func (h *MeetingHandler) renderTemplateSelect(userID uint, meetingID int, selectedTpl int) string {
	templates := h.aiService.ListTemplates(userID)
	if len(templates) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString(`<label class="card-label block mb-1">Mẫu biên bản</label>`)
	builder.WriteString(fmt.Sprintf(`<select class="input" onchange="htmx.ajax('GET', '/api/meetings/%d/summary?refresh=1&template_id=' + this.value, {target:'#summary-content'})">`, meetingID))
	builder.WriteString(`<option value="0">Mặc định</option>`)
	for _, tpl := range templates {
		sel := ""
		if int(tpl.ID) == selectedTpl {
			sel = " selected"
		}
		builder.WriteString(fmt.Sprintf(`<option value="%d"%s>%s</option>`, tpl.ID, sel, htmlpkg.EscapeString(tpl.Name)))
	}
	builder.WriteString(`</select>`)
	return builder.String()
}

func (h *MeetingHandler) renderAISummary(summary *services.MeetingAISummary, meetingID int, userID uint, meta summaryMeta, selectedTpl int) string {
	overview := summary.Overview
	if strings.TrimSpace(overview) == "" {
		overview = "AI không trả về phần tổng quan rõ ràng."
	}
	sourceText := "Bản nháp từ AI provider / " + meta.Model
	if meta.State == "saved" {
		sourceText = "Bản tóm tắt đã lưu / " + meta.Model
	}
	staleHTML := ""
	if meta.HashStale {
		staleHTML = `<div class="stale-badge"><i aria-hidden='true' class="fas fa-triangle-exclamation gap-icon"></i> Transcript đã thay đổi sau lần lưu tóm tắt. Nên gọi lại AI và lưu bản mới.</div>`
	}
	// W08: biên bản phải nói rõ nó đọc bản ghi ở phiên bản nào và đã được kiểm hay chưa —
	// người đọc cần phân biệt "bản nháp mới sinh" với "bản đã đối chiếu".
	staleHTML += renderSummaryRevision(meta.Status, meetingID)
	citationsHTML := renderSummaryCitations(summary.Citations, meta.Status)
	saveURL := fmt.Sprintf("/api/meetings/%d/summary", meetingID)
	if selectedTpl > 0 {
		saveURL = fmt.Sprintf("/api/meetings/%d/summary?template_id=%d", meetingID, selectedTpl)
	}
	saveButton := fmt.Sprintf(`<button hx-post="%s" hx-target="#summary-content" hx-indicator="#summary-spinner" class="btn-text btn-text-success"><i aria-hidden='true' class="fas fa-floppy-disk"></i> LƯU BẢN TÓM TẮT</button>`, saveURL)
	if meta.State == "saved" && !meta.HashStale {
		saveButton = `<span class="label-sm text-success"><i aria-hidden='true' class="fas fa-check gap-icon"></i> Đã lưu</span>`
	}
	templateSelect := h.renderTemplateSelect(userID, meetingID, selectedTpl)
	editForm := fmt.Sprintf(`
		<form hx-put="/api/meetings/%d/summary" hx-target="#summary-content" hx-indicator="#summary-spinner" class="card mt-4 p-4">
			<p class="label label-sm mb-3">Chỉnh sửa tóm tắt</p>
			<label class="card-label block mb-1">Tổng quan</label>
			<textarea name="overview" rows="4" class="input">%s</textarea>
			<div class="flex-col gap-3 mt-3">
				<div>
					<label class="card-label block mb-1">Ý chính, mỗi dòng một ý</label>
					<textarea name="key_points" rows="6" class="input">%s</textarea>
				</div>
				<div>
					<label class="card-label block mb-1">Quyết định</label>
					<textarea name="decisions" rows="6" class="input">%s</textarea>
				</div>
				<div>
					<label class="card-label block mb-1">Việc cần làm</label>
					<textarea name="action_items" rows="6" class="input">%s</textarea>
				</div>
			</div>
			<div class="flex gap-3 mt-3 justify-end">
				<a href="/api/meetings/%d/export" data-protected-href="/api/meetings/%d/export" target="_blank" class="btn btn-ghost btn-sm"><i aria-hidden='true' class="fas fa-file-word mr-025"></i> Xuất báo cáo</a>
				<button type="submit" class="btn btn-primary btn-sm"><i aria-hidden='true' class="fas fa-floppy-disk mr-025"></i> Lưu chỉnh sửa</button>
			</div>
		</form>
		<script>if (window.enoteAttachProtectedLinks) window.enoteAttachProtectedLinks();</script>`,
		meetingID,
		htmlpkg.EscapeString(overview),
		htmlpkg.EscapeString(strings.Join(summary.KeyPoints, "\n")),
		htmlpkg.EscapeString(strings.Join(summary.Decisions, "\n")),
		htmlpkg.EscapeString(strings.Join(summary.ActionItems, "\n")),
		meetingID,
		meetingID)

	html := fmt.Sprintf(aiSummaryHTML,
		staleHTML+templateSelect,
		htmlpkg.EscapeString(overview),
		renderSummaryList(summary.KeyPoints, "Chưa có ý chính rõ ràng."),
		renderSummaryList(summary.Decisions, "Chưa thấy quyết định rõ ràng."),
		renderSummaryList(summary.ActionItems, "Chưa thấy việc cần làm rõ ràng."),
		htmlpkg.EscapeString(sourceText),
		saveButton,
		citationsHTML,
		meetingID,
		editForm)

	return html
}

// summaryMeta — thông tin đi kèm biên bản để giao diện nói được ba thứ người đọc cần biết:
// biên bản đọc bản ghi ở phiên bản nào, nội dung bản ghi đã đổi chưa, và còn bao nhiêu trích
// dẫn không đối chiếu được với bản ghi (tức là phần biên bản đang không có căn cứ).
type summaryMeta struct {
	Model     string
	State     string // draft | saved
	HashStale bool
	Status    *services.AISummaryStatus
}

// summaryMetaFor — gom thông tin phiên bản/kiểm chứng từ CÙNG một dịch vụ mà lúc lưu đã dùng,
// để giao diện không tự đoán (và không lệch với dữ liệu đã lưu).
func (h *MeetingHandler) summaryMetaFor(meetingID uint, modelName, state string, hashStale bool) summaryMeta {
	meta := summaryMeta{Model: modelName, State: state, HashStale: hashStale}
	status, err := services.NewTranscriptRevisionService(h.service.GetDB()).AISummaryStatus(meetingID)
	if err != nil {
		log.Printf("Không đọc được trạng thái biên bản của cuộc họp %d: %v", meetingID, err)
		return meta
	}
	meta.Status = status
	return meta
}

// formatClock — mốc thời gian dạng mm:ss (hoặc h:mm:ss) để người đọc đối chiếu với audio.
func formatClock(seconds float64) string {
	if seconds < 0 || math.IsNaN(seconds) {
		seconds = 0
	}
	total := int(seconds)
	hours := total / 3600
	minutes := (total % 3600) / 60
	secs := total % 60
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, secs)
	}
	return fmt.Sprintf("%02d:%02d", minutes, secs)
}

// renderSummaryCitations — khối trích dẫn của biên bản (W08).
//
// Vì sao phải có: biên bản do AI viết chỉ đáng tin khi người đọc bấm được tới chỗ bản ghi nói
// điều đó. Mỗi trích dẫn vì vậy mang chỉ số đoạn + mốc thời gian, bấm vào là nhảy tới đoạn và
// phát audio từ mốc đó. Trích dẫn KHÔNG đối chiếu được với bản ghi (còn giữ khi không có
// transcript để so) được đánh dấu "cần xem lại" chứ không im lặng coi như đúng.
func renderSummaryCitations(cites []services.SummaryCitation, status *services.AISummaryStatus) string {
	var builder strings.Builder
	builder.WriteString(`<div class="summary-section citation-section">`)
	builder.WriteString(`<p class="summary-section-label">Trích dẫn từ bản ghi</p>`)

	if len(cites) == 0 {
		builder.WriteString(`<p class="segment-empty">Biên bản không kèm trích dẫn nào đối chiếu được với bản ghi.</p>`)
	} else {
		builder.WriteString(`<p class="citation-hint">Bấm một trích dẫn để nhảy tới đúng đoạn của bản ghi và phát từ mốc thời gian đó.</p>`)
		builder.WriteString(`<ul class="citation-list">`)
		for _, cite := range cites {
			label := ""
			if cite.SegmentIndex >= 0 {
				label = fmt.Sprintf("Đoạn %d", cite.SegmentIndex+1)
			}
			if strings.TrimSpace(cite.Speaker) != "" {
				label += " · " + cite.Speaker
			}
			if cite.Start > 0 {
				label += " · " + formatClock(cite.Start)
				if cite.End > cite.Start {
					label += "–" + formatClock(cite.End)
				}
			}
			flags := ""
			if !cite.Verified {
				if cite.MatchScore > 0 {
					// Gần khớp: câu trích CÓ trong bản ghi nhưng lệch chữ (thường do nhận dạng sai).
					// Nói rõ tỉ lệ để người đọc biết mức độ lệch thay vì chỉ thấy "sai".
					percent := int(cite.MatchScore*100 + 0.5)
					flags += fmt.Sprintf(`<span class="tag tag-warn text-xs" title="Câu trích có trong bản ghi nhưng lệch chữ (có thể do nhận dạng sai). Tỉ lệ khớp %d%%. Hãy nghe lại đoạn để xác nhận.">cần xem lại · gần khớp %d%%</span>`, percent, percent)
				} else {
					flags += `<span class="tag tag-warn text-xs">cần xem lại</span>`
				}
			}
			if cite.Corrected && cite.Verified {
				flags += `<span class="tag tag-warn text-xs">số đoạn đã được chỉnh</span>`
			}

			jump := ""
			if cite.SegmentIndex >= 0 {
				jump = fmt.Sprintf(`<button type="button" class="citation-jump" onclick="enoteJumpToSegment(%d, %.3f)" title="Tới đoạn %d trong bản ghi"><i aria-hidden='true' class="fas fa-crosshairs"></i> %s</button>`,
					cite.SegmentIndex, math.Max(0, cite.Start), cite.SegmentIndex+1,
					htmlpkg.EscapeString(formatClock(math.Max(0, cite.Start))))
			} else {
				jump = `<span class="citation-jump citation-jump-off" title="Không xác định được đoạn trong bản ghi"><i aria-hidden='true' class="fas fa-question"></i> ?</span>`
			}

			builder.WriteString(fmt.Sprintf(`
				<li class="citation-item">
					%s
					<div class="citation-body">
						<p class="citation-claim">%s</p>
						<blockquote class="citation-quote">%s</blockquote>
						<p class="citation-meta">%s %s</p>
					</div>
				</li>`,
				jump,
				htmlpkg.EscapeString(cite.Claim),
				htmlpkg.EscapeString(cite.Quote),
				htmlpkg.EscapeString(strings.TrimSpace(label)), flags))
		}
		builder.WriteString(`</ul>`)
	}

	// Số liệu kiểm chứng: người đọc phải biết biên bản đã mất bao nhiêu căn cứ.
	if status != nil && (status.RejectedCitations > 0 || status.UnverifiedQuotes > 0) {
		parts := make([]string, 0, 2)
		if status.RejectedCitations > 0 {
			parts = append(parts, fmt.Sprintf("%d trích dẫn không tìm thấy trong bản ghi nên đã bị bỏ", status.RejectedCitations))
		}
		if status.UnverifiedQuotes > 0 {
			parts = append(parts, fmt.Sprintf("%d câu trích chưa đối chiếu được", status.UnverifiedQuotes))
		}
		builder.WriteString(fmt.Sprintf(`<p class="citation-flag"><i aria-hidden='true' class="fas fa-triangle-exclamation"></i> %s — cần xem lại phần nội dung tương ứng.</p>`,
			htmlpkg.EscapeString(strings.Join(parts, "; "))))
	}
	builder.WriteString(`</div>`)
	return builder.String()
}

// renderSummaryRevision — một dòng cho biết biên bản đang ứng với phiên bản bản ghi nào, kèm nút
// tự đánh dấu "đã kiểm" (một nút, không phải chuỗi phê duyệt).
func renderSummaryRevision(status *services.AISummaryStatus, meetingID int) string {
	if status == nil {
		return ""
	}
	parts := make([]string, 0, 3)
	if status.SummaryRevision > 0 {
		parts = append(parts, fmt.Sprintf("biên bản đọc bản ghi phiên bản #%d", status.SummaryRevision))
	}
	if status.CurrentRevision > 0 {
		parts = append(parts, fmt.Sprintf("bản ghi hiện tại #%d", status.CurrentRevision))
	}
	if len(parts) == 0 && strings.TrimSpace(status.ReviewStatus) == "" {
		return ""
	}
	flags := ""
	if status.Stale {
		flags = ` <span class="tag tag-warn text-xs">biên bản cũ hơn bản ghi</span>`
	}
	state := `<span class="tag tag-muted text-xs">bản nháp</span>`
	switch status.ReviewStatus {
	case services.ReviewStatusVerified:
		state = `<span class="tag tag-primary text-xs">đã kiểm</span>`
	case services.ReviewStatusUnverified:
		state = `<span class="tag tag-warn text-xs">chưa kiểm</span>`
	case services.ReviewStatusLegacy:
		// Dữ liệu có trước khi có khái niệm duyệt: nói thẳng là dữ liệu cũ, KHÔNG
		// được để người đọc hiểu nhầm là đã kiểm.
		state = `<span class="tag tag-muted text-xs">biên bản cũ (trước khi có kiểm chứng)</span>`
	}
	// Bản ghi cũ không có số phiên bản: vẫn phải hiện trạng thái kiểm chứng, vì "không
	// hiện gì" sẽ bị đọc thành "không có gì phải lo".
	line := strings.TrimSpace(strings.Join(parts, " · "))
	// Nút tự đánh dấu: một nút, đổi nhãn theo trạng thái hiện tại, gửi giá trị ĐÍCH DANH
	// (không dựa vào trạng thái máy chủ đoán được) để bấm hai lần liên tiếp là idempotent.
	toggle := ""
	if meetingID > 0 {
		nextVerified := "true"
		label := "Đánh dấu đã kiểm"
		if status.ReviewStatus == services.ReviewStatusVerified {
			nextVerified = "false"
			label = "Bỏ đánh dấu đã kiểm"
		}
		toggle = fmt.Sprintf(` <button type="button" class="btn-text" hx-post="/api/meetings/%d/summary/review" hx-vals='{"verified": "%s"}' hx-target="#summary-content" hx-indicator="#summary-spinner"><i aria-hidden='true' class="fas fa-check-double"></i> %s</button>`,
			meetingID, nextVerified, label)
	}
	// W08 — lịch sử phiên bản: chỉ hiện khi đã có phiên bản (cuộc họp mới chưa ghi
	// phiên bản nào thì nút này chỉ dẫn tới chỗ trống).
	history := ""
	if meetingID > 0 && status.CurrentRevision > 0 {
		history = fmt.Sprintf(` <button type="button" class="btn-text" hx-get="/api/meetings/%d/revisions" hx-target="#revision-history" hx-swap="innerHTML" hx-indicator="#summary-spinner"><i aria-hidden='true' class="fas fa-clock-rotate-left"></i> Lịch sử phiên bản</button><div id="revision-history"></div>`, meetingID)
	}
	if line == "" {
		return fmt.Sprintf(`<p class="summary-revision">%s%s%s%s</p>`, state, flags, toggle, history)
	}
	return fmt.Sprintf(`<p class="summary-revision">%s · %s%s%s%s</p>`, htmlpkg.EscapeString(line), state, flags, toggle, history)
}

func splitSummaryLines(value string) []string {
	lines := strings.Split(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	items := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimLeft(line, "-•*0123456789. "))
		if line != "" {
			items = append(items, line)
		}
	}
	return items
}

func renderSummaryList(items []string, emptyText string) string {
	if len(items) == 0 {
		return fmt.Sprintf(`<p class="segment-empty">%s</p>`, htmlpkg.EscapeString(emptyText))
	}
	var builder strings.Builder
	builder.WriteString(`<ul class="segment-list">`)
	for _, item := range items {
		builder.WriteString(fmt.Sprintf(`<li><i aria-hidden='true' class="fas fa-caret-right"></i><span>%s</span></li>`, htmlpkg.EscapeString(item)))
	}
	builder.WriteString(`</ul>`)
	return builder.String()
}

func (h *MeetingHandler) GetActionItems(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString(`<div class="pad-2 err-msg-mono">Không tìm thấy cuộc họp.</div>`)
	}

	var transcript models.Transcript
	if err := h.service.GetDB().Where("meeting_id = ?", id).First(&transcript).Error; err != nil || strings.TrimSpace(transcript.Text) == "" {
		return c.SendString(`
<div class="empty-state">
<i aria-hidden='true' class="fas fa-inbox empty-state-icon"></i>
<p class="fw-700 txt-text fs-xs">Chưa có transcript để trích xuất action items.</p>
<p class="txt-dim fs-0625 mt-025">Khi realtime hoặc xử lý file hoàn tất, tab này sẽ dùng transcript thật.</p>
			</div>
		`)
	}
	_ = h.service.EnsureReadableTranscriptText(&transcript)

	if c.Query("refresh") != "1" {
		if savedSummary, savedMeta, err := h.service.GetSavedAISummary(meeting.ID); err == nil {
			modelName := savedMeta.Model
			if strings.TrimSpace(modelName) == "" {
				modelName = "saved"
			}
			tracked, _ := h.service.GetActionItems(meeting.ID, currentUserID(c), currentOrgID(c), currentRole(c))
			return c.SendString(h.renderActionItems(savedSummary, id, modelName, tracked,
				h.actionItemAssigneeNames(tracked), h.actionItemCandidates(currentOrgID(c))))
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()

	userID := currentUserID(c)
	summary, err := h.aiService.SummarizeMeeting(ctx, userID, meeting.Title, h.aiTranscript(meeting, transcript))
	if err != nil {
		log.Printf("AI action items failed for meeting %d: %v", meeting.ID, err)
		return c.SendString(fmt.Sprintf(`
			<div class="ai-card-wrap">
				<div class="ai-error-card">
					<i aria-hidden='true' class="fas fa-triangle-exclamation gap-icon"></i>
					Chưa gọi được AI provider để trích xuất việc cần làm.
					<div class="ai-error-detail">%s</div>
				</div>
				<div class="ai-empty-state">
					<i aria-hidden='true' class="fas fa-inbox ai-empty-icon"></i>
					<p class="ai-empty-title">Chưa có action items được trích xuất.</p>
					<p class="ai-empty-sub">Không dùng dữ liệu mẫu.</p>
				</div>
			</div>
		`, htmlpkg.EscapeString(err.Error())))
	}

	modelName := h.aiService.ModelName(userID)
	if _, err := h.service.SaveAISummary(meeting.ID, userID, modelName, transcript.Text, summary); err != nil {
		log.Printf("AI action items auto-save failed for meeting %d: %v", meeting.ID, err)
	}
	tracked, _ := h.service.GetActionItems(meeting.ID, userID, currentOrgID(c), currentRole(c))
	return c.SendString(h.renderActionItems(summary, id, modelName, tracked,
		h.actionItemAssigneeNames(tracked), h.actionItemCandidates(currentOrgID(c))))
}

func (h *MeetingHandler) ToggleActionItem(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	var req struct {
		Done bool `json:"done"`
	}
	if err := h.parseBody(c, &req); err != nil {
		return err
	}
	if err := h.service.ToggleActionItemDone(uint(id), currentUserID(c), currentOrgID(c), currentRole(c), req.Done); err != nil {
		return h.errorResponse(c, fiber.StatusNotFound, err.Error())
	}
	var item models.ActionItem
	_ = h.service.GetDB().First(&item, id).Error
	done := req.Done
	if item.ID != 0 {
		done = item.Done
	}
	return c.JSON(fiber.Map{"status": "ok", "done": done})
}

// UpdateActionItem — PUT /api/action-items/:id: gán người phụ trách (user thật) và
// đặt hạn có kiểu.
//
// Hợp đồng thời gian: client gửi GIỜ TƯỜNG kèm múi giờ IANA, ví dụ
// due_at="2026-09-30T17:00:00+07:00" + due_timezone="Asia/Ho_Chi_Minh"; hệ thống lưu
// theo UTC và giữ múi giờ để hiển thị lại đúng như đã nhập. due_unknown=true nghĩa là
// người dùng xác nhận "chưa xác định" — khác với chưa ai đụng tới.
func (h *MeetingHandler) UpdateActionItem(c *fiber.Ctx) error {
	id, err := strconv.Atoi(c.Params("id"))
	if err != nil || id <= 0 {
		return h.errorResponse(c, fiber.StatusBadRequest, "Action item không hợp lệ")
	}
	var req struct {
		AssigneeID    *uint  `json:"assignee_id"`
		ClearAssignee bool   `json:"clear_assignee"`
		DueAt         string `json:"due_at"`
		DueTimezone   string `json:"due_timezone"`
		DueUnknown    bool   `json:"due_unknown"`
	}
	if err := h.parseBody(c, &req); err != nil {
		return err
	}

	patch := services.ActionItemPatch{
		AssigneeID:    req.AssigneeID,
		ClearAssignee: req.ClearAssignee,
		DueTimezone:   req.DueTimezone,
		DueUnknown:    req.DueUnknown,
	}
	if strings.TrimSpace(req.DueAt) != "" {
		trimmed := strings.TrimSpace(req.DueAt)
		timezone := strings.TrimSpace(req.DueTimezone)
		var loc *time.Location
		if timezone != "" {
			parsed, errLoc := time.LoadLocation(timezone)
			if errLoc != nil {
				return h.errorResponse(c, fiber.StatusBadRequest, "due_timezone không hợp lệ")
			}
			loc = parsed
		}

		if due, err := time.Parse(time.RFC3339, trimmed); err == nil {
			// Thời điểm tuyệt đối: quy về múi giờ đích trước khi chuyển xuống service,
			// vì service diễn giải theo THÀNH PHẦN giờ (giờ treo tường) + due_timezone.
			// Không quy trước thì "2026-09-30T03:00:00Z" + Asia/Ho_Chi_Minh sẽ bị hiểu
			// thành 03:00 giờ Việt Nam.
			if loc != nil {
				converted := due.In(loc)
				patch.DueAt = &converted
			} else {
				patch.DueAt = &due
			}
		} else {
			// Ô nhập hạn của trình duyệt (datetime-local) gửi GIỜ TREO TƯỜNG, không kèm
			// offset — trình duyệt không tự quy đổi được một múi giờ IANA bất kỳ. Nhận
			// dạng "2006-01-02T15:04[:05]"; thành phần giờ đi nguyên xuống service kèm
			// due_timezone (bắt buộc, để không đoán múi giờ thay người dùng).
			var wall time.Time
			var errWall error
			for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05"} {
				if wall, errWall = time.Parse(layout, trimmed); errWall == nil {
					break
				}
			}
			if errWall != nil {
				return h.errorResponse(c, fiber.StatusBadRequest, "due_at phải theo RFC3339 (2026-09-30T17:00:00+07:00) hoặc giờ địa phương kèm due_timezone (2026-09-30T17:00)")
			}
			if timezone == "" {
				return h.errorResponse(c, fiber.StatusBadRequest, "due_at dạng giờ địa phương phải kèm due_timezone")
			}
			patch.DueAt = &wall
		}
	}

	item, err := h.service.UpdateActionItemFields(uint(id), currentUserID(c), currentOrgID(c), currentRole(c), patch)
	if err != nil {
		if errors.Is(err, services.ErrActionItemBadTimezone) || errors.Is(err, services.ErrActionItemAssigneeOutsideOrg) {
			return h.errorResponse(c, fiber.StatusBadRequest, err.Error())
		}
		return h.errorResponse(c, fiber.StatusNotFound, "Action item không tồn tại")
	}
	return c.JSON(fiber.Map{"status": "ok", "item": item})
}

func (h *MeetingHandler) renderActionItems(summary *services.MeetingAISummary, meetingID int, modelName string, tracked []models.ActionItem, names map[uint]string, candidates []models.User) string {
	var builder strings.Builder
	byText := map[string]models.ActionItem{}
	for _, t := range tracked {
		byText[t.Text] = t
	}
	// Vùng này là đích của nút "GỌI LẠI AI" và của việc tải lại sau khi lưu hạn/người
	// phụ trách. Trước đây không phần tử nào mang id này nên nút gọi lại AI không có đích.
	builder.WriteString(`<div id="action-items-content">`)
	if len(summary.ActionItems) == 0 {
		builder.WriteString(`
			<div class="ai-empty-state">
				<i aria-hidden='true' class="fas fa-check-circle ai-empty-success"></i>
				<p class="ai-empty-title">AI không tìm thấy action item rõ ràng.</p>
				<p class="ai-empty-sub">Nguồn: AI provider, không dùng dữ liệu mẫu.</p>
			</div>
		`)
	} else {
		for _, item := range summary.ActionItems {
			parsed := services.ParseActionItemText(item)
			checkbox := ""
			doneClass := ""
			typed := ""
			if t, ok := byText[parsed.Task]; ok {
				checked := ""
				if t.Done {
					checked = " checked"
					doneClass = " action-done"
				}
				checkbox = fmt.Sprintf(`<input type="checkbox" class="action-check" aria-label="Đánh dấu việc đã hoàn thành" data-action-id="%d"%s onchange="enoteToggleActionItem(this)">`, t.ID, checked)
				// W12 (giao diện): phần có kiểu — người phụ trách là tài khoản thật, hạn có
				// múi giờ, kèm nguồn để người dùng biết máy hay người đặt.
				typed = renderActionItemTyped(t, meetingID, names, candidates)
			}
			builder.WriteString(fmt.Sprintf(`
				<div class="action-row%s">
					<div class="action-cell-check">%s</div>
					<div class="action-cell-task">%s%s%s</div>
					<div class="action-cell">%s</div>
					<div class="action-cell">%s</div>
					<div class="action-cell-source">%s</div>
				</div>
			`,
				doneClass,
				checkbox,
				htmlpkg.EscapeString(parsed.Task),
				renderActionEvidence(parsed.Evidence),
				typed,
				htmlpkg.EscapeString(parsed.Assignee),
				htmlpkg.EscapeString(parsed.Due),
				htmlpkg.EscapeString(parsed.Source)))
		}
	}

	if len(summary.Decisions) > 0 {
		builder.WriteString(`<div class="decision-section"><p class="decision-title">Quyết định liên quan</p><ul class="decision-list">`)
		for _, decision := range summary.Decisions {
			builder.WriteString(fmt.Sprintf(`<li class="decision-item"><i aria-hidden='true' class="fas fa-caret-right decision-icon"></i><span>%s</span></li>`, htmlpkg.EscapeString(decision)))
		}
		builder.WriteString(`</ul></div>`)
	}

	builder.WriteString(fmt.Sprintf(`
		<div class="action-footer">
			<span class="action-source-label">Nguồn: AI provider / %s</span>
			<button hx-get="/api/meetings/%d/action-items?refresh=1" hx-target="#action-items-content" hx-indicator="#action-items-spinner" class="action-refresh-btn">
				<i aria-hidden='true' class="fas fa-sync-alt"></i> Gọi lại AI
			</button>
		</div>
	`, htmlpkg.EscapeString(modelName), meetingID))

	builder.WriteString(`</div>`)
	return builder.String()
}

// actionItemSourceLabel — nhãn nguồn cho người đọc: ai | human | legacy | unknown.
func actionItemSourceLabel(source string) string {
	switch source {
	case "human":
		return "do người đặt"
	case "ai":
		return "do AI trích xuất"
	case "legacy":
		return "dữ liệu cũ"
	default:
		return "chưa rõ nguồn"
	}
}

// actionItemDueDisplay — hạn để hiển thị, và giá trị cho ô nhập datetime-local.
// Hạn lưu ở UTC; hiển thị theo múi giờ đã ghi cùng hạn (nếu thiếu thì theo múi giờ máy chủ).
func actionItemDueDisplay(item models.ActionItem) (hienThi string, giaTriO string) {
	if item.DueAt == nil {
		return "", ""
	}
	loc := vnLoc
	if strings.TrimSpace(item.DueTimezone) != "" {
		if parsed, err := time.LoadLocation(item.DueTimezone); err == nil {
			loc = parsed
		}
	}
	local := item.DueAt.In(loc)
	return fmt.Sprintf("%s (%s)", local.Format("02/01/2006 15:04"), loc.String()), local.Format("2006-01-02T15:04")
}

// actionItemTimezones — các múi giờ cho ô chọn; luôn có múi giờ đang dùng của việc.
func actionItemTimezones(current string) []string {
	zones := []string{"Asia/Ho_Chi_Minh", "UTC", "Asia/Bangkok", "Asia/Tokyo"}
	found := false
	for _, z := range zones {
		if z == current {
			found = true
		}
	}
	if !found && strings.TrimSpace(current) != "" {
		zones = append([]string{current}, zones...)
	}
	return zones
}

// renderActionItemTyped — khối thông tin có kiểu của một việc: người phụ trách (tài khoản
// thật) + hạn có múi giờ + nguồn, và biểu mẫu để đặt lại. Dùng <details> của trình duyệt
// nên không cần thêm JavaScript để mở/đóng.
func renderActionItemTyped(t models.ActionItem, meetingID int, names map[uint]string, candidates []models.User) string {
	var b strings.Builder

	assignee := `<span class="txt-dim">chưa gán tài khoản</span>`
	if t.AssigneeID != nil {
		label := fmt.Sprintf("#%d", *t.AssigneeID)
		if name, ok := names[*t.AssigneeID]; ok && name != "" {
			label = name
		}
		assignee = fmt.Sprintf(`<b>%s</b>`, htmlpkg.EscapeString(label))
	}

	due := `<span class="txt-dim">chưa có hạn</span>`
	if t.DueAt != nil {
		shown, _ := actionItemDueDisplay(t)
		due = htmlpkg.EscapeString(shown)
	} else if strings.TrimSpace(t.DueLegacy) != "" {
		// Dữ liệu cũ: chỉ hiển thị nguyên văn, KHÔNG diễn giải thành ngày (W12).
		due = fmt.Sprintf(`<span class="txt-dim">dữ liệu cũ: %s</span>`, htmlpkg.EscapeString(t.DueLegacy))
	}

	fmt.Fprintf(&b, `
		<div class="action-typed">
			<div class="action-typed-line"><span class="action-typed-label">Người phụ trách:</span> %s
				<span class="tag tag-sm">%s</span></div>
			<div class="action-typed-line"><span class="action-typed-label">Hạn:</span> %s
				<span class="tag tag-sm">%s</span></div>
			<details class="action-edit">
				<summary class="action-edit-summary">Đặt người phụ trách / hạn</summary>
				<div class="action-edit-form" data-meeting-id="%d" data-action-id="%d">
					<label class="action-edit-field">Người phụ trách
						<select class="input" data-field="assignee">
							<option value="">— Không gán tài khoản —</option>`,
		assignee, actionItemSourceLabel(t.AssigneeSource), due, actionItemSourceLabel(t.DueSource), meetingID, t.ID)

	for _, u := range candidates {
		selected := ""
		if t.AssigneeID != nil && *t.AssigneeID == u.ID {
			selected = " selected"
		}
		fmt.Fprintf(&b, `<option value="%d"%s>%s</option>`, u.ID, selected, htmlpkg.EscapeString(u.Username))
	}

	dueValue := ""
	if t.DueAt != nil {
		_, dueValue = actionItemDueDisplay(t)
	}
	currentZone := t.DueTimezone
	if strings.TrimSpace(currentZone) == "" {
		currentZone = "Asia/Ho_Chi_Minh"
	}

	fmt.Fprintf(&b, `
						</select>
					</label>
					<label class="action-edit-field">Hạn
						<input type="datetime-local" class="input" data-field="due" value="%s">
					</label>
					<label class="action-edit-field">Múi giờ
						<select class="input" data-field="tz">`, htmlpkg.EscapeString(dueValue))
	for _, zone := range actionItemTimezones(currentZone) {
		selected := ""
		if zone == currentZone {
			selected = " selected"
		}
		fmt.Fprintf(&b, `<option value="%s"%s>%s</option>`, htmlpkg.EscapeString(zone), selected, htmlpkg.EscapeString(zone))
	}
	b.WriteString(`
						</select>
					</label>
					<div class="action-edit-actions">
						<button type="button" class="btn btn-sm" onclick="enoteSaveActionItem(this)">Lưu</button>
						<button type="button" class="btn btn-sm btn-ghost" onclick="enoteClearActionItemDue(this)">Chưa xác định hạn</button>
						<button type="button" class="btn btn-sm btn-ghost" onclick="enoteClearActionItemAssignee(this)">Bỏ người phụ trách</button>
					</div>
				</div>
			</details>
		</div>`)
	return b.String()
}

// actionItemAssigneeNames — tên hiển thị của những người đang được giao việc (một truy vấn).
func (h *MeetingHandler) actionItemAssigneeNames(tracked []models.ActionItem) map[uint]string {
	ids := make([]uint, 0, len(tracked))
	for _, t := range tracked {
		if t.AssigneeID != nil {
			ids = append(ids, *t.AssigneeID)
		}
	}
	names := map[uint]string{}
	if len(ids) == 0 {
		return names
	}
	var users []models.User
	if err := h.service.GetDB().Model(&models.User{}).Where("id IN ?", ids).Find(&users).Error; err != nil {
		return names
	}
	for _, u := range users {
		names[u.ID] = u.Username
	}
	return names
}

// actionItemCandidates — người có thể được giao việc: cùng tổ chức với người gọi (đúng
// ràng buộc của W12p2, nên danh sách chọn không mời gán người ngoài tổ chức).
func (h *MeetingHandler) actionItemCandidates(orgID uint) []models.User {
	var users []models.User
	query := h.service.GetDB().Model(&models.User{}).Order("username ASC")
	if orgID != 0 {
		query = query.Where("org_id = ?", orgID)
	}
	if err := query.Find(&users).Error; err != nil {
		return nil
	}
	return users
}

func renderActionEvidence(evidence string) string {
	if strings.TrimSpace(evidence) == "" {
		return ""
	}
	return fmt.Sprintf(`<div class="evidence-src">Căn cứ: %s</div>`, htmlpkg.EscapeString(evidence))
}

func (h *MeetingHandler) UpdateSpeaker(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForEdit(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("<div class='err-msg'>Không tìm thấy cuộc họp.</div>")
	}
	label := c.FormValue("label")
	name := c.FormValue("name")

	if err := h.upsertMeetingSpeakerName(uint(id), label, name); err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}
	if _, err := h.service.RenameSpeakerAcrossMeeting(meeting.ID, currentUserID(c), currentOrgID(c), currentRole(c), label, name); err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}
	if err := h.service.RefreshTranscriptSpeakerNames(meeting.ID); err != nil {
		log.Printf("Refresh transcript speaker names failed for meeting %d: %v", meeting.ID, err)
	}
	h.tryAutoEnrollRenamedSpeaker(c, meeting.ID, label, name)

	return h.GetSpeakerList(c)
}

func (h *MeetingHandler) tryAutoEnrollRenamedSpeaker(c *fiber.Ctx, meetingID uint, label, name string) {
	label = strings.TrimSpace(label)
	name = strings.TrimSpace(name)
	if label == "" || name == "" || name == label {
		return
	}
	var transcript models.Transcript
	if err := h.service.GetDB().Where("meeting_id = ?", meetingID).First(&transcript).Error; err != nil {
		return
	}
	vector, ok := speakerEmbeddingFromJSON(transcript.Speakers, label)
	if !ok {
		return
	}
	if _, _, err := h.speakerMemory.Enroll(currentOrgID(c), currentUserID(c), meetingID, name, label, vector); err != nil {
		log.Printf("Auto-enroll speaker failed for meeting %d label %s: %v", meetingID, label, err)
	}
}

func (h *MeetingHandler) GetSpeakerList(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	html, err := h.renderSpeakerList(c, uint(id), "")
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("<div class='err-msg'>Không tìm thấy cuộc họp.</div>")
	}
	return c.SendString(html)
}

// GetTurns — danh sách lượt phát biểu (manual speaker turn mode), trả JSON.
func (h *MeetingHandler) GetTurns(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Không tìm thấy cuộc họp."})
	}
	turns, err := h.service.GetTurns(meeting.ID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(turns)
}

// GetAttendees — roster JSON UTF-8 cho recorder. startMeeting qua HX-Trigger
// header bị giới hạn ISO-8859-1 nên tên Việt hỏng; frontend fetch endpoint này.
func (h *MeetingHandler) GetAttendees(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForCurrentUser(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Không tìm thấy cuộc họp."})
	}
	attendees, err := h.service.GetAttendees(meeting.ID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(attendees)
}

func (h *MeetingHandler) EnrollSpeaker(c *fiber.Ctx) error {
	id, _ := strconv.Atoi(c.Params("id"))
	meeting, err := h.getMeetingForEdit(c, uint(id))
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("<div class='err-msg'>Không tìm thấy cuộc họp.</div>")
	}

	label := strings.TrimSpace(c.FormValue("label"))
	name := strings.TrimSpace(c.FormValue("name"))
	if name == "" {
		name = label
	}
	if label == "" {
		html, _ := h.renderSpeakerList(c, meeting.ID, "Thiếu nhãn speaker để lưu vào memory.")
		return c.SendString(html)
	}

	if err := h.upsertMeetingSpeakerName(meeting.ID, label, name); err != nil {
		return h.errorResponse(c, fiber.StatusInternalServerError, err.Error())
	}

	var transcript models.Transcript
	if err := h.service.GetDB().Where("meeting_id = ?", meeting.ID).First(&transcript).Error; err != nil {
		html, _ := h.renderSpeakerList(c, meeting.ID, "Chưa có transcript để lưu speaker memory.")
		return c.SendString(html)
	}

	vector, ok := speakerEmbeddingFromJSON(transcript.Speakers, label)
	if !ok {
		html, _ := h.renderSpeakerList(c, meeting.ID, "Người nói này chưa có mẫu giọng từ pyannote, nên chưa thể lưu để nhận diện về sau.")
		return c.SendString(html)
	}

	profile, createdProfile, err := h.speakerMemory.Enroll(currentOrgID(c), currentUserID(c), meeting.ID, name, label, vector)
	if err != nil {
		html, _ := h.renderSpeakerList(c, meeting.ID, "Không lưu được speaker memory: "+err.Error())
		return c.SendString(html)
	}

	action := "Đã thêm mẫu giọng mới"
	if createdProfile {
		action = "Đã tạo hồ sơ người nói"
	}
	html, _ := h.renderSpeakerList(c, meeting.ID, fmt.Sprintf("%s: %s.", action, profile.DisplayName))
	return c.SendString(html)
}

func (h *MeetingHandler) upsertMeetingSpeakerName(meetingID uint, label, name string) error {
	label = strings.TrimSpace(label)
	name = strings.TrimSpace(name)
	if label == "" {
		return nil
	}
	if name == "" {
		name = label
	}
	var speaker models.Speaker
	result := h.service.GetDB().Where("meeting_id = ? AND label = ?", meetingID, label).First(&speaker)
	if result.Error != nil {
		speaker = models.Speaker{
			MeetingID: meetingID,
			Label:     label,
			Name:      name,
		}
		return h.service.GetDB().Create(&speaker).Error
	}
	speaker.Name = name
	return h.service.GetDB().Save(&speaker).Error
}

func (h *MeetingHandler) renderSpeakerList(c *fiber.Ctx, meetingID uint, notice string) (string, error) {
	id := int(meetingID)
	if _, err := h.getMeetingForCurrentUser(c, uint(id)); err != nil {
		return "", err
	}

	var savedSpeakers []models.Speaker
	h.service.GetDB().Where("meeting_id = ?", id).Find(&savedSpeakers)

	speakerMap := make(map[string]string)
	for _, s := range savedSpeakers {
		speakerMap[s.Label] = s.Name
	}

	var transcript models.Transcript
	if err := h.service.GetDB().Where("meeting_id = ?", id).First(&transcript).Error; err != nil {
		return "<div class='empty-speaker-msg'>Chưa có dữ liệu người nói</div>", nil
	}

	var segments []models.Segment
	if err := json.Unmarshal([]byte(transcript.Segments), &segments); err != nil {
		log.Printf("Giải mã segments hỏng (meeting=%d): %v", id, err)
	}
	embeddingsByLabel := speakerEmbeddingsMap(transcript.Speakers)

	// "Có mẫu giọng" = đã lưu vào hồ sơ giọng mẫu (SpeakerEmbedding), KHÔNG phải
	// vector tạm từ pyannote trên transcript (hầu như luôn có → badge luôn xanh).
	enrolledByLabel := map[string]bool{}
	var enrolledRows []models.SpeakerEmbedding
	if err := h.service.GetDB().Select("source_label").
		Where("source_meeting_id = ?", id).
		Find(&enrolledRows).Error; err == nil {
		for _, row := range enrolledRows {
			if label := strings.TrimSpace(row.SourceLabel); label != "" {
				enrolledByLabel[label] = true
			}
		}
	}
	profileNames := map[string]bool{}
	if orgID := currentOrgID(c); orgID > 0 {
		var profiles []models.SpeakerProfile
		if err := h.service.GetDB().Select("display_name").
			Where("org_id = ?", orgID).
			Find(&profiles).Error; err == nil {
			for _, p := range profiles {
				if n := strings.TrimSpace(p.DisplayName); n != "" {
					profileNames[strings.ToLower(n)] = true
				}
			}
		}
	}

	seenSpeakers := make(map[string]bool)
	var labels []string
	for _, seg := range segments {
		if !seenSpeakers[seg.Speaker] {
			seenSpeakers[seg.Speaker] = true
			labels = append(labels, seg.Speaker)
		}
	}

	if len(labels) == 0 {
		// Không có nhãn nào trong bản ghi ⇒ nói thẳng là chưa có dữ liệu người nói, thay vì
		// bày hai người nói không tồn tại.
		return "<div class='empty-speaker-msg'>Chưa có dữ liệu người nói</div>", nil
	}

	var html string
	if strings.TrimSpace(notice) != "" {
		html += fmt.Sprintf(`<div class="notice-box">%s</div>`, htmlpkg.EscapeString(notice))
	}
	for _, label := range labels {
		name := speakerMap[label]
		// Dữ liệu cũ có khi lưu name = chính label ("SPEAKER_00"): coi như chưa đặt tên.
		named := strings.TrimSpace(name) != "" && strings.TrimSpace(name) != strings.TrimSpace(label)
		if !named {
			name = speakerDisplayName(label)
		}
		hasEmbedding := len(embeddingsByLabel[label]) > 0
		hasSavedSample := enrolledByLabel[label] || (named && profileNames[strings.ToLower(strings.TrimSpace(name))])
		memoryText := "Chưa có mẫu giọng"
		memoryClass := "text-warning"
		enrollButton := `<button disabled title="Chưa có mẫu giọng từ pyannote để lưu nhận diện" class="btn-enroll disabled"><i aria-hidden='true' class="fas fa-fingerprint fingerprint-icon"></i></button>`
		if hasSavedSample {
			memoryText = "Có mẫu giọng"
			memoryClass = "text-success"
			if hasEmbedding && !enrolledByLabel[label] {
				// Đã khớp hồ sơ theo tên nhưng chưa lưu vector từ cuộc họp này — vẫn cho enroll.
				enrollButton = fmt.Sprintf(`<button hx-post="/api/meetings/%d/speakers/enroll" hx-target="#speaker-list" hx-vals='%s' title="Bổ sung mẫu từ cuộc họp này" class="btn-enroll"><i aria-hidden='true' class="fas fa-fingerprint fingerprint-icon"></i></button>`,
					id,
					htmlpkg.EscapeString(speakerEnrollValues(label, name)))
			} else {
				enrollButton = `<button disabled title="Đã có mẫu giọng trong hồ sơ" class="btn-enroll disabled"><i aria-hidden='true' class="fas fa-check fingerprint-icon"></i></button>`
			}
		} else if hasEmbedding {
			memoryText = "Chưa lưu mẫu"
			memoryClass = "text-warning"
			enrollButton = fmt.Sprintf(`<button hx-post="/api/meetings/%d/speakers/enroll" hx-target="#speaker-list" hx-vals='%s' title="Lưu giọng nói để tự nhận diện về sau" class="btn-enroll"><i aria-hidden='true' class="fas fa-fingerprint fingerprint-icon"></i></button>`,
				id,
				htmlpkg.EscapeString(speakerEnrollValues(label, name)))
		}

		// Mã máy chỉ hiện khi đã có tên thật để đối chiếu; chưa đặt tên thì hiện "Người nói N".
		// Mã máy KHÔNG hiện trên dòng hiển thị: thư ký không đối chiếu gì với "SPEAKER_00".
		// Nó chỉ còn trong modal đổi tên (nơi phép ánh xạ thật sự có nghĩa).
		monoLabel := ""

		html += fmt.Sprintf(`
			<div class="flex-between-pad"
                 @click="highlightSpeaker('%s')">
				<div class="flex-center gap-075">
					<div class="speaker-avatar">
						%s
					</div>
					<div>
						%s
						<p class="text-primary-sm">%s</p>
						<p class="text-mono-uppercase %s">%s</p>
					</div>
				</div>
				<div class="speaker-actions"
                     onmouseenter="this.style.opacity='1'" onmouseleave="this.style.opacity='0'">
					%s
					<button aria-label='Sửa' @click.stop="editingSpeaker = '%s'; newName = '%s'; showRenameModal = true" class="btn-ghost-sm-icon">
						<i aria-hidden='true' class="fas fa-edit edit-icon"></i>
					</button>
				</div>
			</div>`,
			label,
			label[len(label)-1:], monoLabel, name,
			memoryClass, memoryText,
			enrollButton, label, name)
	}

	return html, nil
}

// summaryStageBadge — nhãn trạng thái tóm tắt tự động trên chặng 3.
// Ba trạng thái, không trạng thái nào im lặng:
//   đang chạy  → "Đang tóm tắt…" (sống bằng isAutoSummaryPending của máy chủ, nên F5 vẫn thấy)
//   vừa lỗi    → câu tĩnh + nút tạo thủ công (không treo lời hứa, không giả vờ đang chạy)
//   còn lại    → ẩn
func (h *MeetingHandler) summaryStageBadge(meetingID uint) string {
	if isAutoSummaryPending(meetingID) {
		return `<span id="summary-pending-badge" class="stage-pending">Đang tóm tắt…</span>`
	}
	if failedAt, retryDue := autoSummaryFailure(meetingID); !failedAt.IsZero() {
		if retryDue {
			// Lần mở kế tiếp sau 90 giây: thử lại một lần, im lặng.
			h.enqueueAutoSummary(meetingID, 0)
		}
		return fmt.Sprintf(`<span id="summary-pending-badge" class="stage-pending stage-pending-failed">Tóm tắt tự động chưa chạy được — <button type="button" class="attention-more-link" hx-get="/api/meetings/%d/summary?refresh=1" hx-target="#summary-content">bấm để tạo</button></span>`, meetingID)
	}
	return `<span id="summary-pending-badge" class="stage-pending hidden">Đang tóm tắt…</span>`
}

// stagePendingHiddenOOB — tắt nhãn "Đang tóm tắt…" trên chặng 3 khi việc nền xong.
const stagePendingHiddenOOB = `<span id="summary-pending-badge" class="stage-pending hidden" hx-swap-oob="true">Đang tóm tắt…</span>`

// stripSpeakerPrefix — bỏ tiền tố "SPEAKER_00:" đã bị ASR ghi kèm vào nội dung đoạn.
// Tên người nói đã có hàng nhãn riêng phía trên đoạn, nên để tiền tố trong câu là
// bắt mắt đọc lại mã máy ở từng đoạn. Chỉ cắt ở ĐẦU câu, không đụng phần còn lại.
var speakerPrefixRe = regexp.MustCompile(`^\s*(?:SPEAKER_[0-9A-Za-z_]+|Người nói \d+)\s*[:：]\s*`)

func stripSpeakerPrefix(text string) string {
	return speakerPrefixRe.ReplaceAllString(text, "")
}

// speakerDisplayName — "SPEAKER_00" là mã máy, không phải tên người.
// Chưa đặt tên thì hiện "Người nói 1"; đã đặt tên (speakerMap) thì dùng tên đó.
func speakerDisplayName(label string) string {
	trimmed := strings.TrimSpace(label)
	if idx := strings.LastIndex(trimmed, "_"); idx >= 0 && idx < len(trimmed)-1 {
		if n, err := strconv.Atoi(trimmed[idx+1:]); err == nil {
			return fmt.Sprintf("Người nói %d", n+1)
		}
	}
	return trimmed
}

func speakerEnrollValues(label, name string) string {
	payload := map[string]string{"label": label, "name": name}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func speakerEmbeddingsMap(speakersJSON string) map[string][]float64 {
	out := make(map[string][]float64)
	var speakers []map[string]interface{}
	if err := json.Unmarshal([]byte(speakersJSON), &speakers); err != nil {
		return out
	}
	for _, speaker := range speakers {
		label, _ := speaker["speaker"].(string)
		if label == "" {
			label, _ = speaker["id"].(string)
		}
		if label == "" {
			continue
		}
		if vector, ok := coerceFloatVector(speaker["embedding"]); ok {
			out[label] = vector
		}
	}
	return out
}

func speakerEmbeddingFromJSON(speakersJSON, label string) ([]float64, bool) {
	vector := speakerEmbeddingsMap(speakersJSON)[label]
	return vector, len(vector) > 0
}

func coerceFloatVector(raw interface{}) ([]float64, bool) {
	values, ok := raw.([]interface{})
	if !ok || len(values) == 0 {
		return nil, false
	}
	vector := make([]float64, 0, len(values))
	for _, value := range values {
		switch typed := value.(type) {
		case float64:
			vector = append(vector, typed)
		case float32:
			vector = append(vector, float64(typed))
		case int:
			vector = append(vector, float64(typed))
		case json.Number:
			parsed, err := typed.Float64()
			if err != nil {
				return nil, false
			}
			vector = append(vector, parsed)
		default:
			return nil, false
		}
	}
	return vector, true
}

// maxSegmentEndSec returns the latest end timestamp across merged segments,
// i.e. the real audio duration in seconds.
func maxSegmentEndSec(segments []map[string]interface{}) float64 {
	var maxEnd float64
	for _, seg := range segments {
		if end, ok := seg["end"].(float64); ok && end > maxEnd {
			maxEnd = end
		}
	}
	return maxEnd
}

// clockToSeconds parses "H:MM:SS" (Python str(timedelta)) into seconds.
// Returns 0 for empty or malformed input.
func clockToSeconds(s string) float64 {
	if s == "" {
		return 0
	}
	parts := strings.Split(s, ":")
	var h, m float64
	sec := 0.0
	switch len(parts) {
	case 3:
		h, _ = strconv.ParseFloat(parts[0], 64)
		m, _ = strconv.ParseFloat(parts[1], 64)
		sec, _ = strconv.ParseFloat(parts[2], 64)
	case 2:
		m, _ = strconv.ParseFloat(parts[0], 64)
		sec, _ = strconv.ParseFloat(parts[1], 64)
	default:
		sec, _ = strconv.ParseFloat(s, 64)
	}
	return h*3600 + m*60 + sec
}

// speakerSpan is a single diarization span. Kept in a flat slice (not a
// label-keyed map) so every span survives matching by time overlap.
// minSplitPieceSec — mảnh ngắn hơn mức này bị gộp vào mảnh trước (tránh mảnh một từ).
const minSplitPieceSec = 0.3

func runeIsSpace(r rune) bool { return strings.ContainsRune(" \t\n\r\u00a0", r) }

// wordAlignedCuts trả về chỉ số cắt trong `text` (theo RUNE) cho từng mốc thời gian, đã lùi về
// RANH GIỚI TỪ. Mọi mảnh dùng CHUNG một dãy chỉ số này nên ghép lại đúng bằng văn bản gốc: không mất
// chữ, không lặp chữ, không cắt giữa từ. (Đối chiếu bản Python `_word_aligned_cuts`.)
func wordAlignedCuts(text string, segStart, segEnd float64, cuts []float64) []int {
	r := []rune(text)
	n := len(r)
	idx := []int{0}
	total := segEnd - segStart
	for _, c := range cuts {
		var i int
		if total <= 0 {
			i = n
		} else {
			frac := (c - segStart) / total
			if frac < 0 {
				frac = 0
			} else if frac > 1 {
				frac = 1
			}
			i = int(math.Round(frac * float64(n)))
		}
		if i < 0 {
			i = 0
		} else if i > n {
			i = n
		}
		// lùi về ranh giới từ gần nhất phía trước
		for i > 0 && i < n && !runeIsSpace(r[i]) && !runeIsSpace(r[i-1]) {
			i--
		}
		if i < idx[len(idx)-1] {
			i = idx[len(idx)-1]
		}
		idx = append(idx, i)
	}
	idx = append(idx, n)
	return idx
}

// splitChunkTextBySpeakerTurns chia một khung phiên âm thành MỘT mục cho mỗi lượt nói chồng lấn nó.
//
// Bản cũ ép cả khung về một người nói (người chồng lấn nhiều nhất) ⇒ mọi chữ trong khung bị gán cho
// người đó, dù bên trong khung có đổi người nói. Ở đây chữ chỉ bị CHIA, không bị đổi: mọi từ vẫn còn
// đúng một lần. Trả về nil khi khung không có ranh giới người nói bên trong (giữ nguyên hành vi cũ).
func splitChunkTextBySpeakerTurns(text string, segStart, segEnd float64, spans []speakerSpan) []map[string]interface{} {
	if segEnd <= segStart || len(spans) == 0 || strings.TrimSpace(text) == "" {
		return nil
	}
	type piece struct {
		start, end float64
		speaker    string
	}

	var cuts []float64
	for _, sp := range spans {
		for _, c := range []float64{sp.start, sp.end} {
			if c > segStart+overlapEpsilonSec && c < segEnd-overlapEpsilonSec {
				cuts = append(cuts, c)
			}
		}
	}
	if len(cuts) == 0 {
		return nil
	}
	sort.Float64s(cuts)
	uniq := []float64{cuts[0]}
	for _, c := range cuts[1:] {
		if c-uniq[len(uniq)-1] > overlapEpsilonSec {
			uniq = append(uniq, c)
		}
	}
	bounds := append([]float64{segStart}, append(uniq, segEnd)...)

	pieces := make([]piece, 0, len(bounds))
	for i := 0; i+1 < len(bounds); i++ {
		a, b := bounds[i], bounds[i+1]
		if b-a < overlapEpsilonSec {
			continue
		}
		spk := bestOverlapSpeaker(a, b, spans)
		if spk == "" {
			spk = nearestSpeaker(a, b, spans)
		}
		if spk == "" {
			continue
		}
		if len(pieces) > 0 && pieces[len(pieces)-1].speaker == spk {
			pieces[len(pieces)-1].end = b
			continue
		}
		pieces = append(pieces, piece{start: a, end: b, speaker: spk})
	}

	// gộp mảnh vụn vào mảnh trước
	gop := make([]piece, 0, len(pieces))
	for _, pc := range pieces {
		if len(gop) > 0 && pc.end-pc.start < minSplitPieceSec {
			gop[len(gop)-1].end = pc.end
			continue
		}
		gop = append(gop, pc)
	}
	if len(gop) < 2 {
		return nil
	}

	mocs := make([]float64, 0, len(gop)-1)
	for i := 1; i < len(gop); i++ {
		mocs = append(mocs, gop[i].start)
	}
	idx := wordAlignedCuts(text, segStart, segEnd, mocs)
	runes := []rune(text)
	out := make([]map[string]interface{}, 0, len(gop))
	for i, pc := range gop {
		phan := strings.TrimSpace(string(runes[idx[i]:idx[i+1]]))
		if phan == "" {
			continue
		}
		out = append(out, map[string]interface{}{
			"text":    phan,
			"start":   pc.start,
			"end":     pc.end,
			"speaker": pc.speaker,
		})
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

type speakerSpan struct {
	speaker string
	start   float64
	end     float64
}

// mergeSegmentsWithSpeakers assigns each ASR segment the speaker whose span
// overlaps it most; spans with no overlap fall back to the nearest one.
// Synthetic labels are only used when diarization produced no spans at all.
func mergeSegmentsWithSpeakers(segments []interface{}, speakers []interface{}) []map[string]interface{} {
	if len(segments) == 0 {
		return []map[string]interface{}{}
	}

	spans := make([]speakerSpan, 0, len(speakers))
	for _, s := range speakers {
		sp, ok := s.(map[string]interface{})
		if !ok {
			continue
		}
		speaker, ok := sp["speaker"].(string)
		if !ok || speaker == "" {
			continue
		}
		spStart, startOk := sp["start"].(float64)
		spEnd, endOk := sp["end"].(float64)
		if !startOk || !endOk {
			continue
		}
		spans = append(spans, speakerSpan{speaker: speaker, start: spStart, end: spEnd})
	}

	merged := make([]map[string]interface{}, 0, len(segments))

	for _, seg := range segments {
		segMap, ok := seg.(map[string]interface{})
		if !ok {
			continue
		}

		start, startOk := segMap["start"].(float64)
		end, endOk := segMap["end"].(float64)
		if !startOk || !endOk {
			continue
		}

		// Khung có ĐỔI người nói bên trong ⇒ chia chữ theo lượt nói (cắt ở ranh giới từ).
		// Chữ không bị đổi, chỉ được chia; mọi từ vẫn còn đúng một lần.
		if len(spans) > 0 {
			if textPhan, ok := segMap["text"].(string); ok {
				if pieces := splitChunkTextBySpeakerTurns(textPhan, start, end, spans); len(pieces) > 0 {
					merged = append(merged, pieces...)
					continue
				}
			}
		}

		// Không có dữ liệu tách giọng ⇒ nhãn RỖNG (chưa xác định người nói). Bản cũ bịa
		// "SPEAKER_1", "SPEAKER_2", … cho từng đoạn — biên bản hiện ra như thể đã nhận ra
		// người nói. Không mời người đọc tin vào thứ chưa hề đo.
		assignedSpeaker := ""
		if len(spans) > 0 {
			assignedSpeaker = bestOverlapSpeaker(start, end, spans)
			if assignedSpeaker == "" {
				assignedSpeaker = nearestSpeaker(start, end, spans)
			}
		}

		merged = append(merged, map[string]interface{}{
			"text":    segMap["text"],
			"start":   start,
			"end":     end,
			"speaker": assignedSpeaker,
		})
	}

	return merged
}

// overlapEpsilonSec is the tolerance under which two overlap candidates are
// treated as a tie. Sub-second float noise from diarization must not decide a
// speaker assignment on its own.
const overlapEpsilonSec = 0.05

// bestOverlapSpeaker picks the speaker whose span overlaps the segment most.
// Candidates within overlapEpsilonSec of the best are treated as a tie and
// resolved by boundary proximity to the segment midpoint (geometric, not list
// order); a fully symmetric tie falls back to the first span for determinism.
// This stops speaker labels from flickering when a segment straddles a
// speaker boundary.
func bestOverlapSpeaker(segStart, segEnd float64, spans []speakerSpan) string {
	bestSpeaker := ""
	bestOverlap := 0.0
	segMid := (segStart + segEnd) / 2.0
	var nearTies []speakerSpan

	for _, sp := range spans {
		overlap := spanOverlap(segStart, segEnd, sp.start, sp.end)
		if overlap <= 0 {
			continue
		}
		if overlap > bestOverlap+overlapEpsilonSec {
			bestOverlap = overlap
			bestSpeaker = sp.speaker
			nearTies = nearTies[:0]
			nearTies = append(nearTies, sp)
		} else if overlap > bestOverlap-overlapEpsilonSec {
			nearTies = append(nearTies, sp)
		}
	}

	if len(nearTies) > 1 {
		bestGap := -1.0
		best := ""
		for _, sp := range nearTies {
			gap := boundaryProximity(segMid, sp.start, sp.end)
			if bestGap < 0 || gap < bestGap {
				bestGap = gap
				best = sp.speaker
			}
		}
		return best
	}
	return bestSpeaker
}

// boundaryProximity returns the distance from mid to the nearest boundary of
// the span. Smaller means the segment's midpoint sits closer to this speaker's
// turn boundary, which is the geometrically stronger claim when overlaps are
// nearly equal.
func boundaryProximity(mid, spStart, spEnd float64) float64 {
	dStart := mid - spStart
	if dStart < 0 {
		dStart = -dStart
	}
	dEnd := mid - spEnd
	if dEnd < 0 {
		dEnd = -dEnd
	}
	if dStart < dEnd {
		return dStart
	}
	return dEnd
}

func spanOverlap(aStart, aEnd, bStart, bEnd float64) float64 {
	start := aStart
	if bStart > start {
		start = bStart
	}
	end := aEnd
	if bEnd < end {
		end = bEnd
	}
	if end <= start {
		return 0
	}
	return end - start
}

func nearestSpeaker(segStart, segEnd float64, spans []speakerSpan) string {
	bestSpeaker := ""
	bestDist := -1.0
	for _, sp := range spans {
		// Span CHỨA đoạn là câu trả lời đúng. Bản cũ bỏ qua trường hợp này (`continue`) nên
		// đoạn nằm gọn trong lượt của một người vẫn không được gán cho người đó.
		if sp.start <= segStart && segEnd <= sp.end {
			return sp.speaker
		}
		var dist float64
		if segEnd < sp.start {
			dist = sp.start - segEnd
		} else {
			dist = segStart - sp.end
		}
		if bestDist < 0 || dist < bestDist {
			bestDist = dist
			bestSpeaker = sp.speaker
		}
	}
	return bestSpeaker
}

// saveSpeakers persists speaker list to database
func (h *MeetingHandler) saveSpeakers(meetingID uint, speakers []interface{}) {
	if speakers == nil {
		return
	}

	orgID := h.orgIDForMeeting(meetingID)
	seen := make(map[string]bool)
	for _, s := range speakers {
		if sp, ok := s.(map[string]interface{}); ok {
			speaker, ok := sp["speaker"].(string)
			if !ok || speaker == "" {
				speaker, ok = sp["id"].(string)
			}
			if !ok || speaker == "" {
				continue
			}
			if !seen[speaker] {
				seen[speaker] = true
				name := speaker
				if orgID > 0 {
					if vector, ok := coerceFloatVector(sp["embedding"]); ok {
						if match, err := h.speakerMemory.FindSimilar(orgID, vector, services.DefaultSpeakerSimilarityThreshold); err == nil && match != nil {
							name = match.Profile.DisplayName
						}
					}
				}
				var existing models.Speaker
				result := h.service.GetDB().Where("meeting_id = ? AND label = ?", meetingID, speaker).First(&existing)
				if result.Error != nil {
					h.service.GetDB().Create(&models.Speaker{
						MeetingID: meetingID,
						Label:     speaker,
						Name:      name,
					})
				}
			}
		}
	}
}

func (h *MeetingHandler) orgIDForMeeting(meetingID uint) uint {
	var meeting models.Meeting
	if err := h.service.GetDB().First(&meeting, meetingID).Error; err != nil {
		return 0
	}
	var user models.User
	if err := h.service.GetDB().First(&user, meeting.UserID).Error; err != nil {
		return 0
	}
	return user.OrgID
}

// ═══════════════════ W10 — khối "cần xử lý" trên trang chủ ═══════════════════
//
// Vì sao là mảnh HTML riêng: trang chủ nạp qua HTMX, và khối này phải có ba trạng thái rõ ràng
// (có việc / rỗng / lỗi kèm nút thử lại) giống các khối khác — trạng thái lỗi trả HTTP 200 kèm
// thẻ báo lỗi vì HTMX không hoán đổi nội dung khi gặp mã lỗi.

// GetAttentionPanel — GET /api/meetings/attention
func (h *MeetingHandler) GetAttentionPanel(c *fiber.Ctx) error {
	userID, orgID, role := currentUserID(c), currentOrgID(c), currentRole(c)

	meetings, errMeetings := h.service.ListMeetingsNeedingAttention(userID, orgID, role, services.AttentionMeetingLimit)
	items, errItems := h.service.ListActionItemsDueSoon(userID, orgID, role, services.AttentionDueWithinDays, services.AttentionDueLimit)
	pendingInfo, errPending := h.service.ListActionItemsNeedingInfo(userID, orgID, role, services.AttentionPendingInfoLimit)
	if errMeetings != nil || errItems != nil || errPending != nil {
		return c.SendString(attentionErrorCard())
	}

	body := ""
	if len(meetings) > 0 {
		body += renderAttentionMeetings(meetings)
	}
	if len(items) > 0 {
		body += renderAttentionDueItems(items)
	}
	if len(pendingInfo) > 0 {
		limit := 3
		expanded := false
		if c.Query("full") == "1" {
			limit = 0 // 0 = không cắt, hiện toàn bộ hàng đợi
			expanded = true
		}
		body += renderAttentionPendingInfo(pendingInfo, limit, expanded)
	}
	if body == "" {
		return c.SendString(attentionEmptyCard())
	}

	// aria-live: khối này nạp sau khi trang hiện ra, nên vùng sống giúp trình đọc màn hình
	// đọc nội dung mới thay vì để người dùng tự dò.
	return c.SendString(`<div aria-live="polite">` + body + `</div>`)
}

func renderAttentionMeetings(meetings []models.Meeting) string {
	var rows strings.Builder
	for _, m := range meetings {
		statusClass, statusText := meetingStatusTag(m.Status)
		rows.WriteString(fmt.Sprintf(`
			<button hx-get="/api/meetings/%d/detail" hx-target="#main-area" class="attention-row">
				<span class="attention-row-main">%s</span>
				<span class="%s text-xs">%s</span>
				<span class="text-xs text-dim">%s</span>
			</button>`,
			m.ID, htmlpkg.EscapeString(m.Title), statusClass, statusText,
			vnTime(m.StartTime).Format("02/01/2006 15:04")))
	}
	return fmt.Sprintf(`
		<div class="card mb-2">
			<div class="card-header">
				<span class="card-title"><i class="fas fa-triangle-exclamation text-warning mr-15" aria-hidden="true"></i>Cần xử lý</span>
			</div>
			%s
		</div>`, rows.String())
}

func renderAttentionDueItems(items []services.DueActionItem) string {
	var rows strings.Builder
	for _, item := range items {
		// Hạn hiện theo vùng người dùng đã đặt cho việc đó; thiếu vùng thì dùng UTC và nói rõ.
		// Giờ hiển thị theo vùng của người dùng, KHÔNG in tên vùng IANA ra mặt người
		// ("Asia/Ho_Chi_Minh" là chuỗi máy). Thiếu vùng thì mới nói rõ là UTC.
		dueText := item.DueAt.Format("02/01/2006 15:04")
		if location, err := time.LoadLocation(item.DueTimezone); err == nil && strings.TrimSpace(item.DueTimezone) != "" {
			dueText = item.DueAt.In(location).Format("02/01/2006 15:04")
		} else {
			dueText += " UTC"
		}
		when := fmt.Sprintf("Còn %d ngày", item.DaysLeft)
		whenClass := "tag tag-warning"
		if item.Overdue {
			// Ngày quá hạn hiển thị theo giá trị tuyệt đối: "Quá hạn 2 ngày" dễ hiểu hơn "-2".
			days := -item.DaysLeft
			if days < 1 {
				days = 1
			}
			when = fmt.Sprintf("Quá hạn %d ngày", days)
			whenClass = "tag tag-error"
		}
		// Ngữ pháp meta: "hạn … · họp “<tên cuộc họp>” · phụ trách …".
		// Cả hai token đều là DỮ LIỆU người (tên cuộc họp, tên người), nên việc phải làm
		// không phải xoá mà là gọi tên: trước đây in trần "30/09/2026 17:00 · 7 · test"
		// khiến dữ liệu thật đọc như rác. Trống thì nói trống — "chưa rõ người phụ trách".
		assignee := `<span class="text-xs text-dim">&nbsp;·&nbsp;chưa rõ người phụ trách</span>`
		if strings.TrimSpace(item.Assignee) != "" {
			assignee = `<span class="text-xs text-dim">&nbsp;·&nbsp;phụ trách: ` + htmlpkg.EscapeString(item.Assignee) + `</span>`
		}
		rows.WriteString(fmt.Sprintf(`
			<button hx-get="/api/meetings/%d/detail" hx-target="#main-area" class="attention-row">
				<span class="attention-row-main">%s</span>
				<span class="%s text-xs">%s</span>
				<span class="text-xs text-dim">hạn %s&nbsp;·&nbsp;họp “%s”</span>%s
			</button>`,
			item.MeetingID, htmlpkg.EscapeString(item.Text), whenClass, when,
			htmlpkg.EscapeString(dueText), htmlpkg.EscapeString(item.MeetingTitle), assignee))
	}
	return fmt.Sprintf(`
		<div class="card mb-2">
			<div class="card-header">
				<span class="card-title"><i class="fas fa-clock text-primary mr-15" aria-hidden="true"></i>Việc sắp tới hạn</span>
				<span class="text-dim" style="font-size:0.75rem">trong %d ngày tới, kể cả việc đã quá hạn</span>
			</div>
			%s
		</div>`, services.AttentionDueWithinDays, rows.String())
}

// renderAttentionPendingInfo — việc chưa rõ người phụ trách/hạn: nhóm cần người xác nhận.
// Hiện rõ đang thiếu gì (chưa rõ người / chưa rõ hạn) để người dùng biết phải bổ sung gì.
func renderAttentionPendingInfo(items []services.PendingInfoActionItem, limit int, expanded bool) string {
	// Đây là hàng đợi phân loại, không phải chuông báo: hiện 3 dòng đầu rồi nói còn
	// bao nhiêu. Bày cả chục dòng mỗi ngày thì "cần xử lý" mất nghĩa.
	visiblePending := limit
	total := len(items)
	if visiblePending > 0 && total > visiblePending {
		items = items[:visiblePending]
	}
	var rows strings.Builder
	for _, it := range items {
		missing := make([]string, 0, 2)
		if it.NeedAssignee {
			missing = append(missing, `<span class="text-xs text-dim">chưa rõ người</span>`)
		}
		if it.NeedDue {
			missing = append(missing, `<span class="text-xs text-dim">chưa rõ hạn</span>`)
		}
		rows.WriteString(fmt.Sprintf(`
			<button hx-get="/api/meetings/%d/detail" hx-target="#main-area" class="attention-row">
				<span class="attention-row-main">%s</span>
				%s
				<span class="text-xs text-dim">%s</span>
			</button>`,
			it.MeetingID, htmlpkg.EscapeString(limitRunesForPanel(it.Text, 80)),
			strings.Join(missing, " "), htmlpkg.EscapeString(limitRunesForPanel(it.MeetingTitle, 40))))
	}
	// Cửa mở được thì phải đóng được: mở đủ thì nút đổi thành "Thu lại" và gọi
	// cùng đường hx-get không tham số (về mặc định 3 dòng).
	if expanded && total > 3 {
		rows.WriteString(`
			<div class="attention-more">
				<button type="button" class="attention-more-link"
					hx-get="/api/meetings/attention" hx-target="#attention-area">Thu lại</button>
			</div>`)
	} else if visiblePending > 0 && total > visiblePending {
		rows.WriteString(fmt.Sprintf(`
			<div class="attention-more">
				<button type="button" class="attention-more-link"
					hx-get="/api/meetings/attention?full=1" hx-target="#attention-area">
					Còn %d việc chưa rõ người hoặc hạn
				</button>
			</div>`, total-visiblePending))
	}
	return fmt.Sprintf(`
		<div class="card mb-2">
			<div class="card-header">
				<span class="card-title"><i class="fas fa-circle-question text-dim mr-15" aria-hidden="true"></i>Việc chưa rõ người/hạn</span>
			</div>
			%s
		</div>`, rows.String())
}

// limitRunesForPanel — cắt gọn văn bản dài cho dòng trong khối trang chủ (giữ nguyên dấu tiếng Việt).
func limitRunesForPanel(s string, max int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "…"
}

func attentionEmptyCard() string {
	return `<div class="card" aria-live="polite">
		<div class="card-header">
			<span class="card-title"><i class="fas fa-circle-check text-success mr-15" aria-hidden="true"></i>Không có gì cần xử lý</span>
		</div>
		<p class="empty-message text-sm m-0">Không có cuộc họp nào đang chờ xử lý hay việc nào sắp tới hạn.</p>
	</div>`
}

func attentionErrorCard() string {
	return `<div class="card" aria-live="polite">
		<div class="card-header">
			<span class="card-title"><i class="fas fa-triangle-exclamation text-error mr-15" aria-hidden="true"></i>Không tải được việc cần xử lý</span>
		</div>
		<div class="error-message text-sm mb-2">Có lỗi khi tải danh sách việc. Dữ liệu cuộc họp của bạn không bị ảnh hưởng.</div>
		<button hx-get="/api/meetings/attention" hx-target="#attention-area" class="btn btn-ghost text-xs">
			<i class="fas fa-rotate" aria-hidden="true"></i> Thử lại
		</button>
	</div>`
}

// meetingStatusTag — nhãn trạng thái dùng CHUNG cho bảng cuộc họp và khối "cần xử lý", để
// người dùng thấy cùng một cách gọi ở mọi nơi.
func meetingStatusTag(status string) (string, string) {
	switch status {
	case "completed":
		return "tag tag-primary", "Hoàn thành"
	case "processing", "upgrading":
		return "tag text-warning", "Đang xử lý"
	case "failed":
		return "tag text-error", "Lỗi"
	default:
		// Trạng thái rỗng cũng là "chờ xử lý" (dữ liệu cũ chưa có trạng thái).
		return "tag text-dim", "Chờ xử lý"
	}
}
