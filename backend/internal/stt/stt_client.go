package stt

import (
	"context"
	"crypto/tls"
	"log"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

type STTClient struct {
	ServiceURL    string
	WSURL         string
	UseSecure     bool
	SkipTLSVerify bool
	DialTimeout   time.Duration
}

func NewSTTClient(serviceURL, wsURL string, useSecure bool) *STTClient {
	return &STTClient{
		ServiceURL:    serviceURL,
		WSURL:         wsURL,
		UseSecure:     useSecure,
		SkipTLSVerify: false,
		DialTimeout:   30 * time.Second,
	}
}

func (s *STTClient) ConnectToPythonSTT(ctx context.Context, token string) (*websocket.Conn, error) {
	wsURL := s.WSURL + "/asr"
	if token != "" {
		wsURL += "?token=" + token
	}
	log.Printf("Connecting to Python STT WebSocket at %s", wsURL)

	dialer := websocket.DefaultDialer
	dialer.HandshakeTimeout = s.DialTimeout

	if s.UseSecure {
		dialer.TLSClientConfig = &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: s.SkipTLSVerify,
		}
	}

	conn, _, err := dialer.DialContext(ctx, wsURL, http.Header{})
	if err != nil {
		return nil, err
	}

	return conn, nil
}
