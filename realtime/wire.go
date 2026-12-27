package realtime

import (
	"context"
	"encoding/json"

	"github.com/coder/websocket"
)

type wireEvent struct {
	EventID    string   `json:"event_id"`
	Type       string   `json:"type"`
	Delta      string   `json:"delta"`
	Transcript *string  `json:"transcript"`
	Text       *string  `json:"text"`
	Language   string   `json:"language"`
	Languages  []string `json:"languages"`
	Session    struct {
		Model string `json:"model"`
	} `json:"session"`
}

func readEvent(ctx context.Context, conn *websocket.Conn) (wireEvent, error) {
	kind, message, err := conn.Read(ctx)
	if err != nil {
		return wireEvent{}, connectionFailure(ctx, err, "realtime connection ended before completion")
	}
	return decodeEvent(kind, message)
}

func decodeEvent(kind websocket.MessageType, message []byte) (wireEvent, error) {
	var event wireEvent
	if kind != websocket.MessageText || json.Unmarshal(message, &event) != nil {
		return event, &Error{Kind: KindMalformedResponse, Message: "invalid realtime response"}
	}
	return event, nil
}
