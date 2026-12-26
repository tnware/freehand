package inference

import (
	"encoding/json"
	"net/http"
	"strings"
)

func rejectsStreamingParameter(status int, body []byte) bool {
	switch status {
	case http.StatusBadRequest, http.StatusMethodNotAllowed, http.StatusUnsupportedMediaType,
		http.StatusUnprocessableEntity, http.StatusNotImplemented:
	default:
		return false
	}
	var payload any
	if json.Unmarshal(body, &payload) != nil {
		return false
	}
	normalized := strings.ToLower(string(body))
	if !strings.Contains(normalized, "stream") {
		return false
	}
	for _, evidence := range []string{
		"not supported", "unsupported", "not implemented", "unknown parameter",
		"unrecognized", "unexpected", "extra_forbidden", "not permitted",
	} {
		if strings.Contains(normalized, evidence) {
			return true
		}
	}
	return false
}

func looksLikeBufferedTranscriptionSSE(text string) bool {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "data:") {
		return false
	}
	line, _, _ := strings.Cut(trimmed, "\n")
	data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	var event struct {
		Object string  `json:"object"`
		Type   string  `json:"type"`
		Delta  *string `json:"delta"`
		Text   *string `json:"text"`
	}
	return json.Unmarshal([]byte(data), &event) == nil && (event.Type != "" || event.Delta != nil || event.Text != nil || event.Object == "transcription.chunk")
}
