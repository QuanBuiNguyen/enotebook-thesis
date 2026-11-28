package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// W06 (phần còn lại) — bước sửa lỗi ASR phải đi qua đường CÓ KIỂM TRA ĐẦU RA.
//
// Trước đây `correctChunk` tự gọi HTTP rồi đọc mềm: đầu ra rác cũng được coi như
// "không có dòng nào cần sửa", lỗi provider trả về dưới dạng chuỗi HTTP thô (không
// có mã máy đọc được), và năng lực đã khai báo của provider bị bỏ qua. Các ca dưới
// đây chốt ba hành vi mới: đúng MỘT lượt sửa, lỗi có mã phân loại, và tôn trọng
// khai báo năng lực.

func correctionLines() []splitLine {
	return []splitLine{
		{speaker: "A", body: "chung toi hop ban ve ke hoach"},
		{speaker: "B", body: "dong y voi de suat"},
	}
}

const validCorrections = `{"corrections":[{"index":1,"corrected":"Đồng ý với đề xuất"}],"confidence":"high"}`

// Hợp lệ ngay ⇒ đúng 1 request, và KHÔNG gửi response_format khi provider chưa khai báo.
func TestCorrectChunk_HopLeNgay_DungMotRequest(t *testing.T) {
	stub := newStubAIProvider(t, func(_ int, w http.ResponseWriter, _ string) {
		replyChatJSON(w, validCorrections)
	})

	corrs, conf, err := aiServiceFor(stub).correctChunk(
		context.Background(), providerFor(stub), 0, correctionLines(), nil)
	if err != nil {
		t.Fatalf("correctChunk: %v", err)
	}
	if stub.calls() != 1 {
		t.Fatalf("phải gọi đúng 1 lần, nhận %d", stub.calls())
	}
	if len(corrs) != 1 || corrs[0].Index != 1 || corrs[0].Corrected != "Đồng ý với đề xuất" {
		t.Fatalf("corrections sai: %+v", corrs)
	}
	if conf != "high" {
		t.Fatalf("mức tin cậy phải là high, nhận %q", conf)
	}
	if strings.Contains(stub.body(0), "response_format") {
		t.Fatal("provider chưa khai báo năng lực ⇒ KHÔNG được gửi response_format")
	}
}

// Đầu ra rác rồi hợp lệ ⇒ đúng 2 request, và lượt 2 phải được gửi KÈM lỗi cụ thể
// để model biết sai ở đâu (không phải "thử lại mù").
func TestCorrectChunk_DungMotLuotSua(t *testing.T) {
	stub := newStubAIProvider(t, func(call int, w http.ResponseWriter, _ string) {
		if call == 0 {
			replyChatJSON(w, "Xin chào, tôi không trả về JSON nào cả.")
			return
		}
		replyChatJSON(w, validCorrections)
	})

	corrs, conf, err := aiServiceFor(stub).correctChunk(
		context.Background(), providerFor(stub), 0, correctionLines(), nil)
	if err != nil {
		t.Fatalf("lượt sửa phải cứu được, nhận lỗi: %v", err)
	}
	if stub.calls() != 2 {
		t.Fatalf("phải gọi đúng 2 lần (1 lượt sửa), nhận %d", stub.calls())
	}
	if len(corrs) != 1 {
		t.Fatalf("lượt sửa phải trả về corrections, nhận %+v", corrs)
	}
	if !strings.Contains(stub.body(1), "KHÔNG hợp lệ") {
		t.Fatal("lượt sửa phải gửi kèm mô tả lỗi cụ thể trong prompt")
	}
	if conf == "" {
		t.Fatal("phải có mức tin cậy")
	}
}

// Rác cả hai lượt ⇒ DỪNG và trả lỗi có mã phân loại (không thử vô hạn, không im lặng
// coi như "không có dòng nào cần sửa" — đó là nói dối người dùng rằng đã sửa xong).
func TestCorrectChunk_RacCaHaiLuot_TraLoiCoMa(t *testing.T) {
	stub := newStubAIProvider(t, func(_ int, w http.ResponseWriter, _ string) {
		replyChatJSON(w, "không có json")
	})

	_, _, err := aiServiceFor(stub).correctChunk(
		context.Background(), providerFor(stub), 0, correctionLines(), nil)
	if err == nil {
		t.Fatal("đầu ra không dùng được cả hai lượt ⇒ phải trả lỗi")
	}
	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("lỗi phải được phân loại thành *AIFailure, nhận %T: %v", err, err)
	}
	if failure.Kind != FailureOutputMalformed && failure.Kind != FailureOutputInvalid {
		t.Fatalf("loại lỗi phải là lỗi đầu ra, nhận %q", failure.Kind)
	}
	if failure.Code() == "" || failure.Hint() == "" {
		t.Fatalf("lỗi đầu ra phải có mã và hướng dẫn, nhận mã=%q hướng dẫn=%q", failure.Code(), failure.Hint())
	}
	if failure.Action != ActionFailFast {
		t.Fatalf("hết lượt sửa ⇒ hành vi phải là DỪNG NGAY, nhận %q", failure.Action)
	}
	if stub.calls() != 2 {
		t.Fatalf("chỉ được gọi 2 lần (1 lượt sửa), nhận %d", stub.calls())
	}
}

// Index nằm ngoài chunk là đầu ra SAI (model bịa index) ⇒ phải bị coi là không dùng
// được, không được im lặng bỏ qua rồi báo "đã sửa xong".
func TestCorrectChunk_IndexNgoaiChunk_LaLoiDauRa(t *testing.T) {
	stub := newStubAIProvider(t, func(_ int, w http.ResponseWriter, _ string) {
		replyChatJSON(w, `{"corrections":[{"index":99,"corrected":"bịa"}],"confidence":"high"}`)
	})

	_, _, err := aiServiceFor(stub).correctChunk(
		context.Background(), providerFor(stub), 0, correctionLines(), nil)
	if err == nil {
		t.Fatal("index ngoài chunk phải là lỗi đầu ra")
	}
	var failure *AIFailure
	if !errors.As(err, &failure) || failure.Kind != FailureOutputInvalid {
		t.Fatalf("phải là lỗi schema đầu ra, nhận %v", err)
	}
}

// Mảng rỗng là đầu ra HỢP LỆ (model nói không dòng nào có lỗi) ⇒ 1 request, không sửa lại.
func TestCorrectChunk_MangRong_LaHopLe(t *testing.T) {
	stub := newStubAIProvider(t, func(_ int, w http.ResponseWriter, _ string) {
		replyChatJSON(w, `{"corrections":[],"confidence":"low"}`)
	})

	corrs, conf, err := aiServiceFor(stub).correctChunk(
		context.Background(), providerFor(stub), 0, correctionLines(), nil)
	if err != nil {
		t.Fatalf("mảng rỗng phải được chấp nhận: %v", err)
	}
	if len(corrs) != 0 || conf != "low" || stub.calls() != 1 {
		t.Fatalf("mong 0 corrections/mức thấp/1 lần gọi, nhận %d/%q/%d", len(corrs), conf, stub.calls())
	}
}

// Provider CÓ khai báo JSON schema ⇒ payload phải kèm response_format đúng schema
// của bước sửa lỗi (năng lực khai báo được tôn trọng như mọi lời gọi AI khác).
func TestCorrectChunk_TonTrongKhaiBaoNangLuc(t *testing.T) {
	stub := newStubAIProvider(t, func(_ int, w http.ResponseWriter, _ string) {
		replyChatJSON(w, validCorrections)
	})
	provider := providerFor(stub)
	provider.SupportsJSONSchema = true

	if _, _, err := aiServiceFor(stub).correctChunk(
		context.Background(), provider, 0, correctionLines(), nil); err != nil {
		t.Fatalf("correctChunk: %v", err)
	}
	body := stub.body(0)
	if !strings.Contains(body, "response_format") || !strings.Contains(body, "json_schema") {
		t.Fatalf("provider khai báo json_schema ⇒ payload phải kèm response_format json_schema:\n%s", body)
	}
	var payload struct {
		ResponseFormat struct {
			JSONSchema struct {
				Name string `json:"name"`
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("payload không phải JSON hợp lệ: %v", err)
	}
	if payload.ResponseFormat.JSONSchema.Name != "asr_chunk_corrections" {
		t.Fatalf("tên schema phải là asr_chunk_corrections, nhận %q", payload.ResponseFormat.JSONSchema.Name)
	}
}

// Lỗi provider (401) đi qua ma trận lỗi: có mã, có hướng dẫn, KHÔNG lộ API key.
func TestCorrectChunk_LoiProvider_CoMaVaKhongLoKhoa(t *testing.T) {
	stub := newStubAIProvider(t, func(_ int, w http.ResponseWriter, _ string) {
		replyChatError(w, http.StatusUnauthorized, `{"error":{"message":"invalid api key"}}`)
	})
	provider := providerFor(stub)

	_, _, err := aiServiceFor(stub).correctChunk(
		context.Background(), provider, 0, correctionLines(), nil)
	if err == nil {
		t.Fatal("401 phải trả lỗi")
	}
	var failure *AIFailure
	if !errors.As(err, &failure) {
		t.Fatalf("phải là *AIFailure, nhận %T", err)
	}
	if failure.Code() == "" || failure.Hint() == "" {
		t.Fatalf("lỗi phải có mã và hướng dẫn, nhận mã=%q", failure.Code())
	}
	if strings.Contains(err.Error(), provider.APIKey) {
		t.Fatal("thông điệp lỗi KHÔNG được chứa API key")
	}
	if stub.calls() != 1 {
		t.Fatalf("401 là lỗi cấu hình: không thử lại, nhận %d lần gọi", stub.calls())
	}
}
