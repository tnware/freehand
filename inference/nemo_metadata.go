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
	ID         string `json:"id"`
	Capability string `json:"capability"`
	Device     string `json:"device"`
}

// TestProfileMetadata narrows NeMo's mixed inventory to this task. An absent
// capability remains unknown; metadata never enables an unqualified profile.
// An empty role preserves the complete saved-connection catalog for all its tasks.
func (c *Client) TestProfileMetadata(ctx context.Context, input ProfileMetadataRequest) MetadataResult {
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		return MetadataResult{ErrorKind: "invalid_settings", ModelPresence: "unavailable"}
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
		result.ModelIDs = nil
		result.ModelPresence = "not-listed"
		for _, item := range result.Models {
			if role != "" && item.Capability != "" && item.Capability != string(role) {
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
