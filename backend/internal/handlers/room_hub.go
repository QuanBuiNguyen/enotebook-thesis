package handlers

import (
	"context"
	"encoding/json"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"cohere-stt-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/websocket/v2"
)

// RoomHub — room per meeting cho chế độ multi-client: host (owner của
// meeting) giữ mic + điều khiển chuyển mic, viewer chỉ nhận broadcast
// transcript/speaker/summary realtime. Host không đăng ký vào room —
// nó là kết nối /ws/transcribe sẵn có; room chỉ chứa viewer nên tự dọn
// khi viewer cuối rời đi.
type RoomHub struct {
	mu    sync.Mutex
	rooms map[uint]*roomState
}

type roomClient struct {
	userID uint
	send   chan []byte
}

type roomState struct {
	meetingID uint
	mu        sync.Mutex
	clients   map[*roomClient]struct{}
	hub       *RoomHub
}

func NewRoomHub() *RoomHub {
	return &RoomHub{rooms: make(map[uint]*roomState)}
}

func (h *RoomHub) room(meetingID uint) *roomState {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, ok := h.rooms[meetingID]
	if !ok {
		r = &roomState{meetingID: meetingID, clients: make(map[*roomClient]struct{}), hub: h}
		h.rooms[meetingID] = r
	}
	return r
}

// join đăng ký viewer mới vào room.
func (h *RoomHub) join(meetingID uint, userID uint) *roomClient {
	r := h.room(meetingID)
	c := &roomClient{userID: userID, send: make(chan []byte, 64)}
	r.mu.Lock()
	r.clients[c] = struct{}{}
	r.mu.Unlock()
	return c
}

// leave gỡ viewer khỏi room; room trống thì xóa khỏi hub để không rò rỉ.
func (r *roomState) leave(c *roomClient) {
	r.mu.Lock()
	if _, ok := r.clients[c]; !ok {
		r.mu.Unlock()
		return
	}
	delete(r.clients, c)
	close(c.send) // writer goroutine của viewer thoát khi channel đóng
	empty := len(r.clients) == 0
	r.mu.Unlock()

	if empty {
		r.hub.mu.Lock()
		if cur, ok := r.hub.rooms[r.meetingID]; ok && cur == r {
			delete(r.hub.rooms, r.meetingID)
		}
		r.hub.mu.Unlock()
	}
}

// broadcastToViewers gửi msg cho mọi viewer của meeting. Viewer chậm
// (buffer đầy) bị kick thay vì chặn luồng audio của host.
func (h *RoomHub) broadcastToViewers(meetingID uint, msg []byte) {
	h.mu.Lock()
	r := h.rooms[meetingID]
	h.mu.Unlock()
	if r == nil {
		return
	}

	r.mu.Lock()
	var slow []*roomClient
	for c := range r.clients {
		select {
		case c.send <- msg:
		default:
			slow = append(slow, c)
		}
	}
	r.mu.Unlock()
	for _, c := range slow {
		r.leave(c)
	}
}

// viewerCount — số viewer hiện tại của meeting (0 nếu room chưa tồn tại).
func (h *RoomHub) viewerCount(meetingID uint) int {
	h.mu.Lock()
	r := h.rooms[meetingID]
	h.mu.Unlock()
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.clients)
}

// lineLike — cấu trúc tối thiểu của một transcript line để test được
// applyVoiceprintAttribution mà không phụ thuộc anonymous struct trong
// handler.
type lineLike struct {
	Text    string `json:"text"`
	Speaker string `json:"speaker"`
	Beg     string `json:"beg"`
	End     string `json:"end"`
}

// applyVoiceprintAttribution — thay SPEAKER_x bằng tên thật từ voiceprint
// match. resolve trả "" = không match → giữ nguyên label. Trả về true nếu
// có ít nhất 1 line bị đổi (caller cần re-marshal message).
func applyVoiceprintAttribution(lines []lineLike, speakers []interface{}, resolve func(label string, vector []float64) string) bool {
	if len(lines) == 0 || len(speakers) == 0 || resolve == nil {
		return false
	}
	embeddings := speakerEmbeddingsMap(mustJSON(speakers))
	if len(embeddings) == 0 {
		return false
	}
	changed := false
	for i := range lines {
		vec, ok := embeddings[lines[i].Speaker]
		if !ok {
			continue
		}
		if name := resolve(lines[i].Speaker, vec); name != "" {
			lines[i].Speaker = name
			changed = true
		}
	}
	return changed
}

func mustJSON(v interface{}) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(raw)
}

// buildPseudoTurns — cắt segments thành turns khi speaker đổi. Tệp không có
// "turn" thật (không có lần bấm chuyển mic) nên ranh giới = điểm đổi speaker
// theo diarization/voiceprint. Segment rỗng bị bỏ qua, không tạo turn rác.
func buildPseudoTurns(segments []map[string]interface{}) []struct {
	Speaker string
	Text    string
	Started float64
} {
	var turns []struct {
		Speaker string
		Text    string
		Started float64
	}
	for _, seg := range segments {
		speaker, _ := seg["speaker"].(string)
		text, _ := seg["text"].(string)
		start, _ := seg["start"].(float64)
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if len(turns) > 0 && turns[len(turns)-1].Speaker == speaker {
			turns[len(turns)-1].Text += " " + text
			continue
		}
		turns = append(turns, struct {
			Speaker string
			Text    string
			Started float64
		}{Speaker: speaker, Text: text, Started: start})
	}
	return turns
}

// persistAndSummarizeFileTurns — lưu pseudo-turns của đường tệp vào DB rồi
// chạy batch AI per-turn + secretary pulse bất đồng bộ. Thuần additive:
// transcript chính đã lưu trước đó, fail ở đây chỉ thiếu summary.
func (h *MeetingHandler) persistAndSummarizeFileTurns(meetingID uint, userID, orgID uint, role string, segments []map[string]interface{}) {
	turns := buildPseudoTurns(segments)
	if len(turns) == 0 || h.aiService == nil {
		return
	}

	base := time.Now()
	type savedTurn struct {
		id      uint
		speaker string
		text    string
	}
	saved := make([]savedTurn, 0, len(turns))
	for i, t := range turns {
		rec := &models.TurnRecord{
			MeetingID:    meetingID,
			AttendeeName: t.Speaker,
			StartedAt:    base.Add(time.Duration(t.Started * float64(time.Second))),
			TextSnapshot: t.Text,
		}
		if err := h.service.GetDB().Create(rec).Error; err != nil {
			log.Printf("Save file turn failed meeting=%d idx=%d: %v", meetingID, i, err)
			continue
		}
		saved = append(saved, savedTurn{id: rec.ID, speaker: t.Speaker, text: t.Text})
	}
	if len(saved) == 0 {
		return
	}

	go func() {
		ids := make([]uint, 0, len(saved))
		for _, st := range saved {
			ids = append(ids, st.id)
		}
		if err := h.service.GetDB().Model(&models.TurnRecord{}).
			Where("id IN ?", ids).
			Update("ended_at", time.Now()).Error; err != nil {
			log.Printf("Close file turns meeting=%d: %v", meetingID, err)
		}
		for _, st := range saved {
			h.summarizeSingleFileTurn(meetingID, userID, orgID, role, st.id, st.speaker, st.text)
		}
		// Secretary pulse 1 lần cuối — phân tích toàn bộ summaries
		h.runSecretaryPulseForFile(meetingID, userID, orgID, role)
	}()
}

// summarizeSingleFileTurn — batch version của per-turn summary trong WS flow.
func (h *MeetingHandler) summarizeSingleFileTurn(meetingID uint, userID, orgID uint, role string, turnID uint, speaker, text string) {
	if strings.TrimSpace(text) == "" || len(strings.Fields(text)) < 12 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	meeting, err := h.service.GetMeetingByID(meetingID, userID, orgID, role)
	if err != nil {
		return
	}
	summary, err := h.aiService.SummarizeTurn(ctx, meeting.UserID, speaker, meeting.Title, text)
	if err != nil || summary == "" {
		if err != nil {
			log.Printf("File turn summary failed meeting=%d turn=%d: %v", meetingID, turnID, err)
		}
		return
	}
	if err := h.service.SetTurnSummary(turnID, summary); err != nil {
		return
	}
	msg, _ := json.Marshal(fiber.Map{
		"type":    "turn_summary",
		"turn_id": turnID,
		"speaker": speaker,
		"summary": summary,
	})
	h.roomHub.broadcastToViewers(meetingID, msg)
}

// runSecretaryPulseForFile — giống runSecretaryPulse nhưng không debounce
// thời gian (chạy đúng 1 lần sau khi toàn bộ turn summaries xong).
func (h *MeetingHandler) runSecretaryPulseForFile(meetingID uint, userID, orgID uint, role string) {
	if h.aiService == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	summaries, err := h.service.GetTurnSummaries(meetingID)
	if err != nil || len(summaries) < 3 {
		return
	}
	meeting, err := h.service.GetMeetingByID(meetingID, userID, orgID, role)
	if err != nil {
		return
	}
	insights, err := h.aiService.AnalyzeMeetingPulse(ctx, meeting.UserID, meeting.Title, strings.Join(summaries, "\n"))
	if err != nil {
		log.Printf("Secretary pulse (file) failed meeting=%d: %v", meetingID, err)
		return
	}
	for _, ins := range insights {
		savedInsight, err := h.service.SaveInsight(meetingID, ins.Kind, ins.Text)
		if err != nil {
			continue
		}
		msg, _ := json.Marshal(fiber.Map{"type": "secretary_insight", "kind": savedInsight.Kind, "text": savedInsight.Text})
		h.roomHub.broadcastToViewers(meetingID, msg)
	}
}

// WatchRoom — WS endpoint cho viewer: chỉ nhận broadcast, không gửi audio
// hay control message. Host là kết nối /ws/transcribe riêng, không vào room.
func (h *MeetingHandler) WatchRoom(c *websocket.Conn) {
	userID := websocketLocalUint(c, "user_id", 1)
	orgID := websocketLocalUint(c, "org_id", 1)
	role := "member"
	if rawRole, ok := c.Locals("role").(string); ok && rawRole != "" {
		role = rawRole
	}

	meetingIDUint, parseErr := strconv.ParseUint(c.Query("meeting_id", ""), 10, 32)
	meetingID := uint(meetingIDUint)
	if parseErr != nil || meetingID == 0 {
		c.WriteJSON(fiber.Map{"type": "error", "error": "meeting_id không hợp lệ"})
		return
	}
	if _, err := h.service.GetMeetingForScope(meetingID, userID, orgID, role); err != nil {
		c.WriteJSON(fiber.Map{"type": "error", "error": "Không có quyền xem cuộc họp này"})
		return
	}

	client := h.roomHub.join(meetingID, userID)
	defer h.roomHub.room(meetingID).leave(client)

	c.WriteJSON(fiber.Map{
		"type":       "room_joined",
		"meeting_id": meetingID,
	})
	log.Printf("Viewer user=%d joined meeting=%d", userID, meetingID)

	// Viewer chỉ đọc: range kết thúc khi bị kick (channel đóng bởi leave).
	for msg := range client.send {
		if err := c.WriteMessage(websocket.TextMessage, msg); err != nil {
			h.roomHub.room(meetingID).leave(client)
			return
		}
	}
}
