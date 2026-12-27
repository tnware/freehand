package inference

import (
	"context"
	"net/url"
	"strings"
	"time"

	"go.tnw.sh/freehand/compatibility"
)

// ModelMetadata contains bounded advertised facts, never inferred model behavior.
type ModelMetadata struct {
	// ID is the name to use in requests.
	ID string `json:"id"`
	// Capability is the task the server lists for the model, or empty.
	Capability string `json:"capability"`
	// Device is the hardware the server says it runs on, or empty.
	Device string `json:"device"`
}

// TestProfileMetadata checks metadata for the selected backend. For NeMo,
// Role filters ModelIDs and ModelPresence while Models retains the full
// bounded inventory. Entries with no advertised capability remain eligible.
// The realtime role selects every transcription model, because NeMo does not
// list which of them accept live audio.
// After a successful NeMo inventory check at a /v1 base, the client also
// tries the sibling /health route for a version. Failure of this optional
// probe leaves the inventory usable.
func (c *Client) TestProfileMetadata(ctx context.Context, input ProfileMetadataRequest) MetadataResult {
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		return MetadataResult{ErrorKind: KindInvalidSettings, ModelPresence: "unavailable"}
	}
	input.Endpoint = selected
	backend, role, base, health, model := input.CompatibilityProfile, input.Role, input.Endpoint.BaseURL, input.HealthPath, input.Model
	started := time.Now()
	result := c.TestMetadata(ctx, MetadataRequest{Endpoint: input.Endpoint, HealthPath: health, Model: model})
	if backend != compatibility.NeMoSpeechV1 {
		result.Models = nil
		result.ServerVersion = ""
		return result
	}
	if result.ErrorKind != "" {
		return result
	}
	if health == "" {
		// NeMo lists live and completed recognition as one capability.
		capability := string(role)
		if role == compatibility.Realtime {
			capability = string(compatibility.Transcription)
		}
		result.ModelIDs = nil
		result.ModelPresence = "not-listed"
		for _, item := range result.Models {
			if capability != "" && item.Capability != "" && item.Capability != capability {
				continue
			}
			result.ModelIDs = append(result.ModelIDs, item.ID)
			if item.ID == model {
				result.ModelPresence = "listed"
			}
		}
		// NeMo publishes its version at /health beside /v1. Preserve an
		// explicitly configured reverse-proxy prefix and never change origin.
		if u, err := url.Parse(base); err == nil && strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/v1") {
			u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/v1")
			u.RawPath = ""
			probe, cancel := context.WithTimeout(ctx, 2*time.Second)
			healthEndpoint := input.Endpoint
			healthEndpoint.BaseURL = u.String()
			version := c.TestMetadata(probe, MetadataRequest{Endpoint: healthEndpoint, HealthPath: "/health"})
			cancel()
			if version.ErrorKind == "" {
				result.ServerVersion = version.ServerVersion
			}
		}
	}
	result.LatencyMilliseconds = time.Since(started).Milliseconds()
	return result
}

func advertisedCapability(value string) string {
	switch value {
	case "transcription", "speech", "diarization", "translation", "speech-translation", "speech-to-speech":
		return value
	case "":
		return ""
	default:
		return "unknown"
	}
}
