package inference

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestChatCompletionMessages(t *testing.T) {
	var got []ChatMessage
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Messages []map[string]string `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		got = nil
		for _, m := range body.Messages {
			got = append(got, ChatMessage{Role: m["role"], Content: m["content"]})
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"reply"},"finish_reason":"stop"}]}`)
	}))
	defer server.Close()
	client := New()
	defer client.CloseIdleConnections()
	request := ChatRequest{Endpoint: Endpoint{BaseURL: server.URL, AllowInsecureHTTP: true}, Model: "chosen"}

	system, other := ChatMessage{"system", "instruction"}, ChatMessage{"system", "own instruction"}
	question, answer, followUp := ChatMessage{"user", "question"}, ChatMessage{"assistant", "answer"}, ChatMessage{"user", " follow up\n"}
	oversized := strings.Repeat("x", maxChatRequest+1)
	half := strings.Repeat("x", maxChatRequest/2)
	for _, tc := range []struct {
		name         string
		system, user string
		messages     []ChatMessage
		want         []ChatMessage
	}{
		{"prompts only", "instruction", "question", nil, []ChatMessage{system, question}},
		{"empty prompts", "", "", []ChatMessage{}, []ChatMessage{{Role: "system"}, {Role: "user"}}},
		{"conversation", "", "", []ChatMessage{question, answer, followUp}, []ChatMessage{question, answer, followUp}},
		{"system prompt added", "instruction", "unused", []ChatMessage{question}, []ChatMessage{system, question}},
		{"own system message", "instruction", "", []ChatMessage{other, question}, []ChatMessage{other, question}},
		{"oversized unsent prompts", oversized, oversized, []ChatMessage{other, question}, []ChatMessage{other, question}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := request
			input.SystemPrompt, input.UserPrompt, input.Messages = tc.system, tc.user, tc.messages
			result, err := client.ChatCompletion(t.Context(), input)
			if err != nil || result.Text != "reply" || !slices.Equal(got, tc.want) {
				t.Fatalf("sent %+v, want %+v: %v", got, tc.want, err)
			}
		})
	}

	calls = 0
	for _, tc := range []struct {
		name     string
		messages []ChatMessage
		kind     string
	}{
		{"unknown role", []ChatMessage{{"tool", "private"}}, KindInvalidSettings},
		{"missing role", []ChatMessage{{"", "private"}}, KindInvalidSettings},
		{"empty content", []ChatMessage{{"user", ""}}, KindInvalidSettings},
		{"blank content", []ChatMessage{{"assistant", " \n"}}, KindInvalidSettings},
		{"oversized message", []ChatMessage{{"user", oversized}}, KindRequestTooLarge},
		{"oversized conversation", []ChatMessage{{"assistant", half}, {"user", half}}, KindRequestTooLarge},
		{"oversized once encoded", []ChatMessage{{"user", strings.Repeat("\n", maxChatRequest/2) + "x"}}, KindRequestTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := request
			input.Messages = append([]ChatMessage{question}, tc.messages...)
			_, err := client.ChatCompletion(t.Context(), input)
			if failure, ok := errors.AsType[*Error](err); !ok || failure.Kind != tc.kind || strings.Contains(err.Error(), "private") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("sent %d invalid requests", calls)
	}
}
