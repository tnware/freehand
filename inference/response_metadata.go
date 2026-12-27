package inference

import "go.tnw.sh/freehand/diarization"

const (
	maxMetadataString = 512
	maxUsageValue     = int64(1_000_000_000_000)
	maxMetricValue    = 1_000_000_000_000.0
	maxLanguages      = 8
)

// Usage contains optional usage values reported by an inference endpoint.
// A nil metric is unavailable. The client never infers usage from audio
// duration, transcript length, or another metric.
type Usage struct {
	// Type is the server's name for the kind of usage, such as "tokens".
	Type string
	// InputTokens is the total number of input tokens.
	InputTokens *int64
	// OutputTokens is the total number of output tokens.
	OutputTokens *int64
	// TotalTokens is the total the server reported.
	TotalTokens *int64
	// AudioInputTokens is the input tokens that came from audio.
	AudioInputTokens *int64
	// TextInputTokens is the input tokens that came from text.
	TextInputTokens *int64
	// CachedInputTokens is the input tokens read from a cache.
	CachedInputTokens *int64
	// CacheWriteTokens is the input tokens written to a cache.
	CacheWriteTokens *int64
	// ReasoningOutputTokens is the output tokens spent on reasoning.
	ReasoningOutputTokens *int64
	// AudioSeconds is the audio length the server counted.
	AudioSeconds *float64
	// ReportedCost is the cost in whatever unit the server uses.
	ReportedCost *float64
	// UpstreamCost is the part a routing server says it paid its provider.
	UpstreamCost *float64
}

// Reported returns true if a usage type or any metric is present, including zero.
func (u Usage) Reported() bool {
	return u.Type != "" || u.InputTokens != nil || u.OutputTokens != nil ||
		u.TotalTokens != nil || u.AudioInputTokens != nil || u.TextInputTokens != nil ||
		u.CachedInputTokens != nil || u.CacheWriteTokens != nil ||
		u.ReasoningOutputTokens != nil || u.AudioSeconds != nil ||
		u.ReportedCost != nil || u.UpstreamCost != nil
}

// Performance contains optional, endpoint-specific processing metrics. These
// are returned by servers such as llama.cpp but are not part of the portable
// OpenAI response contract.
type Performance struct {
	// PromptTokens is the number of input tokens processed.
	PromptTokens *int64
	// PromptMilliseconds is the time spent on input tokens.
	PromptMilliseconds *float64
	// PromptMillisecondsPerToken is the average time for one input token.
	PromptMillisecondsPerToken *float64
	// PromptTokensPerSecond is the input speed.
	PromptTokensPerSecond *float64
	// GeneratedTokens is the number of output tokens.
	GeneratedTokens *int64
	// GenerationMilliseconds is the time spent on output tokens.
	GenerationMilliseconds *float64
	// GenerationMillisecondsPerToken is the average time for one output token.
	GenerationMillisecondsPerToken *float64
	// GenerationTokensPerSecond is the output speed.
	GenerationTokensPerSecond *float64
	// CachedPromptTokens is the number of input tokens reused from a cache.
	CachedPromptTokens *int64
}

// Reported returns true if any performance metric is present, including zero.
func (p Performance) Reported() bool {
	return p.PromptTokens != nil || p.PromptMilliseconds != nil ||
		p.PromptMillisecondsPerToken != nil || p.PromptTokensPerSecond != nil ||
		p.GeneratedTokens != nil || p.GenerationMilliseconds != nil ||
		p.GenerationMillisecondsPerToken != nil || p.GenerationTokensPerSecond != nil ||
		p.CachedPromptTokens != nil
}

// ResponseMetadata contains optional server details for one or more requests.
// Compare the usage, cost, and performance report counts with RequestCount
// to see how many requests contributed to each category.
type ResponseMetadata struct {
	// RequestID is the request identifier from the response headers.
	RequestID string
	// ResponseID is the identifier in the response body.
	ResponseID string
	// EffectiveModel is the model the server says it used.
	EffectiveModel string
	// Provider is the upstream provider a routing server says it used.
	Provider string
	// FinishReason is why the model stopped, such as "stop".
	FinishReason string
	// ServiceTier is the service level the server says it used.
	ServiceTier string
	// SystemFingerprint identifies the server's configuration.
	SystemFingerprint string
	// CreatedAtUnix is the server's creation time in Unix seconds.
	CreatedAtUnix *int64
	// DetectedLanguages is the languages the server reported.
	DetectedLanguages []string
	// ServerAudioSeconds is the audio length the server reported.
	ServerAudioSeconds *float64
	// Usage is the reported token, audio, and cost figures.
	Usage Usage
	// Performance is the reported processing times.
	Performance Performance
	// RequestCount is how many requests these details cover.
	RequestCount int
	// UsageReportCount is how many of them reported usage.
	UsageReportCount int
	// CostReportCount is how many of them reported a cost.
	CostReportCount int
	// PerformanceReportCount is how many of them reported processing times.
	PerformanceReportCount int
}

// Reported returns true if any metadata is available beyond the request
// and report counts.
func (m ResponseMetadata) Reported() bool {
	return m.RequestID != "" || m.ResponseID != "" || m.EffectiveModel != "" ||
		m.Provider != "" || m.FinishReason != "" || m.ServiceTier != "" ||
		m.SystemFingerprint != "" || m.CreatedAtUnix != nil ||
		len(m.DetectedLanguages) > 0 || m.ServerAudioSeconds != nil ||
		m.Usage.Reported() || m.Performance.Reported()
}

// TranscriptionResult pairs transcript text with optional server metadata.
// A failed [Client.TranscribeFile] call may return partial text for recovery.
// Only a nil error establishes that the transcript is complete.
type TranscriptionResult struct {
	// Diarization holds speaker turns when requested and available.
	// It is nil for plain text, including when the server omits labels
	// or its words cannot be matched to Text.
	Diarization *diarization.Result
	// Text is the transcript.
	Text string
	// Metadata is what the server reported about the request.
	Metadata ResponseMetadata
}

// ChatCompletionResult contains the first reply and optional server metadata.
// If the server reports an output length limit, the result retains metadata
// and omits the incomplete reply.
type ChatCompletionResult struct {
	// Text is the reply. It is empty when the call returns an error.
	Text string
	// Metadata is what the server reported about the request.
	Metadata ResponseMetadata
}
