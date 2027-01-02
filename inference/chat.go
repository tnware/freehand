package inference

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"go.tnw.sh/freehand/modelprofile"
)

const maxChatRequest = 2 << 20

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func chatMessages(input ChatRequest) ([]chatMessage, error) {
	if len(input.Messages) == 0 {
		return []chatMessage{
			{Role: "system", Content: input.SystemPrompt},
			{Role: "user", Content: input.UserPrompt},
		}, nil
	}
	messages := make([]chatMessage, 0, len(input.Messages)+1)
	if input.SystemPrompt != "" && input.Messages[0].Role != "system" {
		messages = append(messages, chatMessage{Role: "system", Content: input.SystemPrompt})
	}
	for _, m := range input.Messages {
		switch m.Role {
		case "system", "user", "assistant":
		default:
			return nil, &Error{Kind: KindInvalidSettings, Message: "chat message role must be system, user, or assistant"}
		}
		if strings.TrimSpace(m.Content) == "" {
			return nil, &Error{Kind: KindInvalidSettings, Message: "chat message content is required"}
		}
		messages = append(messages, chatMessage(m))
	}
	return messages, nil
}

// exceedsChatRequest reports whether messages cannot fit in maxChatRequest. It
// counts a lower bound of their encoded size, since JSON never shortens a
// string, so that oversized input fails before it is copied for encoding.
func exceedsChatRequest(messages []chatMessage) bool {
	total := 0
	for _, m := range messages {
		total += len(`{"role":"","content":""}`) + len(m.Role) + len(m.Content)
		if total > maxChatRequest {
			return true
		}
	}
	return false
}

// ChatCompletion sends a system prompt and a user prompt, or the conversation
// in [ChatRequest.Messages], in one non-streaming request. It limits the
// encoded request to 2 MiB and the response to 1 MiB. If the server reports a
// "length" finish reason, it returns an [Error] of kind
// [KindIncompleteResponse] and withholds the partial reply.
func (c *Client) ChatCompletion(ctx context.Context, input ChatRequest) (ChatCompletionResult, error) {
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		return ChatCompletionResult{}, err
	}
	model, key := input.Model, selected.APIKey
	contract, err := modelprofile.PrepareCleanup(input.ModelProfile, input.CompatibilityProfile, input.Options)
	if err != nil {
		return ChatCompletionResult{}, &Error{Kind: KindInvalidSettings, Message: err.Error()}
	}
	if err := requireModel(contract, model, "chat"); err != nil {
		return ChatCompletionResult{}, err
	}
	messages, err := chatMessages(input)
	if err != nil {
		return ChatCompletionResult{}, err
	}
	tooLarge := &Error{Kind: KindRequestTooLarge, Message: "post-processing request exceeds 2 MiB"}
	if exceedsChatRequest(messages) {
		return ChatCompletionResult{}, tooLarge
	}
	request := struct {
		Model           string        `json:"model"`
		Messages        []chatMessage `json:"messages"`
		Temperature     float64       `json:"temperature"`
		Stream          bool          `json:"stream"`
		MaxTokens       int           `json:"max_tokens,omitempty"`
		ReasoningEffort string        `json:"reasoning_effort,omitempty"`
	}{
		Model:       model,
		Messages:    messages,
		Temperature: 0,
		Stream:      false,
	}
	// The optional common output limit uses max_tokens. The qualified llama.cpp
	// reasoning override uses reasoning_effort=none, never reasoning_format=none.
	if input.Options.LimitOutputTokens {
		request.MaxTokens = input.Options.MaxOutputTokens
	}
	if input.Options.DisableReasoning {
		request.ReasoningEffort = "none"
	}
	body, err := json.Marshal(request)
	if err != nil {
		return ChatCompletionResult{}, err
	}
	if len(body) > maxChatRequest {
		clear(body)
		return ChatCompletionResult{}, tooLarge
	}
	payload := newRequestPayload(body)
	defer payload.release()
	req, err := selected.postPayload(ctx, contract.Path, payload, "application/json", "application/json")
	if err != nil {
		return ChatCompletionResult{}, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return ChatCompletionResult{}, requestFailure(err, ctx, "post-processing request")
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return ChatCompletionResult{}, responseFailure(err, ctx, "post-processing request", "post-processing response could not be read")
	}
	if len(responseBody) > maxResponse {
		return ChatCompletionResult{}, &Error{Kind: KindResponseTooLarge, Message: "post-processing response exceeds 1 MiB"}
	}
	defer zeroBytes(responseBody)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ChatCompletionResult{}, &Error{Kind: KindHTTP, Status: resp.StatusCode, Message: "post-processing request failed"}
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content *string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		ID                string          `json:"id"`
		RequestID         string          `json:"request_id"`
		Model             string          `json:"model"`
		Provider          string          `json:"provider"`
		Created           json.RawMessage `json:"created"`
		ServiceTier       string          `json:"service_tier"`
		SystemFingerprint string          `json:"system_fingerprint"`
		Usage             json.RawMessage `json:"usage"`
		Timings           json.RawMessage `json:"timings"`
	}
	if err := json.Unmarshal(responseBody, &out); err != nil || len(out.Choices) == 0 || out.Choices[0].Message.Content == nil {
		return ChatCompletionResult{}, &Error{Kind: KindMalformedResponse, Message: "expected a chat completion message"}
	}
	text := strings.TrimSpace(*out.Choices[0].Message.Content)
	if key != "" && strings.Contains(text, key) {
		return ChatCompletionResult{}, &Error{Kind: KindCredentialReflection, Message: "post-processing response rejected"}
	}
	metadata := metadataFromHeaders(resp.Header, key)
	if requestID := safePeerString(out.RequestID, key); requestID != "" {
		metadata.RequestID = requestID
	}
	metadata.ResponseID = safePeerString(out.ID, key)
	metadata.EffectiveModel = safePeerString(out.Model, key)
	metadata.Provider = safePeerString(out.Provider, key)
	metadata.FinishReason = safePeerString(out.Choices[0].FinishReason, key)
	metadata.ServiceTier = safePeerString(out.ServiceTier, key)
	metadata.SystemFingerprint = safePeerString(out.SystemFingerprint, key)
	metadata.CreatedAtUnix = optionalInt(out.Created)
	metadata.RequestCount = 1
	applyUsageMetadata(&metadata, out.Usage, key)
	applyPerformanceMetadata(&metadata, out.Timings)
	result := ChatCompletionResult{Metadata: sanitizeResponseMetadata(metadata, key)}
	// Interpret protocol control fields before metadata redaction: a credential
	// can coincide with "length", but must not turn a truncated result into a
	// successful cleanup. Keep safe diagnostics without exposing partial text.
	if out.Choices[0].FinishReason == "length" {
		return result, &Error{Kind: KindIncompleteResponse, Message: "post-processing reached the server output limit"}
	}
	result.Text = text
	return result, nil
}
