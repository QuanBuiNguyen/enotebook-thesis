package services

import "testing"

func TestParseAIProviderTestResponseJSON(t *testing.T) {
	body := []byte(`{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`)
	message, err := parseAIProviderTestResponse(body)
	if err != nil {
		t.Fatalf("parse JSON response: %v", err)
	}
	if message != "OK" {
		t.Fatalf("message = %q, want OK", message)
	}
}

func TestParseAIProviderTestResponseSSE(t *testing.T) {
	body := []byte("data: {\"choices\":[{\"delta\":{\"content\":\"O\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"K\"}}]}\n\ndata: [DONE]\n")
	message, err := parseAIProviderTestResponse(body)
	if err != nil {
		t.Fatalf("parse SSE response: %v", err)
	}
	if message != "OK" {
		t.Fatalf("message = %q, want OK", message)
	}
}
