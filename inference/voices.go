package inference

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
)

// MaxDiscoveredVoices limits the number of distinct voices returned per lookup.
const MaxDiscoveredVoices = 500

// VoiceScope identifies which inventory supplied the voices.
type VoiceScope string

const (
	// VoiceScopeModel identifies voices advertised for one model.
	VoiceScopeModel VoiceScope = "model"
	// VoiceScopeServer identifies server-wide voices that may vary by model.
	VoiceScopeServer VoiceScope = "server"
)

// Voice describes an advertised speaker. Use ID in [SpeechRequest.Voice].
// Name defaults to ID and Language may be empty.
type Voice struct {
	// ID is the value to send in a speech request.
	ID string `json:"id"`
	// Name is the display name.
	Name string `json:"name"`
	// Language is the language the server lists for the voice, or empty.
	Language string `json:"language"`
}

// VoicesResult reports voice discovery for one backend. An empty ErrorKind
// indicates success. Otherwise it is [KindUnsupported], [KindModelNotListed],
// or one of the values in [MetadataResult]. Truncated means additional voices
// exceeded the limit.
//
// Languages contains supported locales advertised by a NeMo speech model.
type VoicesResult struct {
	// Languages is the languages a NeMo speech model lists.
	Languages []string `json:"languages,omitempty"`
	// Voices is the distinct voices, up to [MaxDiscoveredVoices].
	Voices []Voice `json:"voices"`
	// Scope says whether the voices belong to the model or the server.
	Scope VoiceScope `json:"scope"`
	// ErrorKind is the failure category, or empty on success.
	ErrorKind string `json:"errorKind"`
	// HTTPStatus is the last response status, or zero without a response.
	HTTPStatus int `json:"httpStatus"`
	// LatencyMilliseconds is how long the lookup took.
	LatencyMilliseconds int64 `json:"latencyMilliseconds"`
	// Truncated is true when the server listed more voices than the limit.
	Truncated bool `json:"truncated"`
}

// ListVoices reads voice metadata without loading or invoking a model.
// Speaches can fall back to a server-wide list when model metadata is
// unavailable. NeMo returns only model-specific voices. A backend without
// voice discovery returns [KindUnsupported] in [VoicesResult.ErrorKind].
func (c *Client) ListVoices(ctx context.Context, input VoicesRequest) (result VoicesResult) {
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		result.ErrorKind = KindInvalidSettings
		return
	}
	backend, base, key, model := input.CompatibilityProfile, selected.BaseURL, selected.APIKey, input.Model
	start := time.Now()
	defer func() { result.LatencyMilliseconds = time.Since(start).Milliseconds() }()
	contract, err := compatibility.Resolve(backend, compatibility.Speech)
	if err != nil || !contract.Capabilities.VoiceDiscovery {
		result.ErrorKind = KindUnsupported
		return
	}
	get := func(route string) ([]byte, bool) {
		target, err := endpoint(base, route)
		if err != nil {
			result.ErrorKind = KindInvalidURL
			return nil, false
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			result.ErrorKind = KindInvalidURL
			return nil, false
		}
		req.Header.Set("Accept", "application/json")
		selected.applyHeaders(req)
		resp, err := c.http.Do(req)
		if err != nil {
			result.ErrorKind = metadataNetworkErrorKind(err)
			return nil, false
		}
		defer resp.Body.Close()
		result.HTTPStatus = resp.StatusCode
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
		if err != nil {
			result.ErrorKind = metadataBodyErrorKind(err)
			return nil, false
		}
		if len(body) > maxResponse {
			result.ErrorKind = KindResponseTooLarge
			return nil, false
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			result.ErrorKind = KindHTTP
			return nil, false
		}
		return body, true
	}
	var voices []json.RawMessage
	if backend == compatibility.NeMoSpeechV1 || backend == compatibility.Speaches && model != "" {
		body, ok := get("models")
		if !ok && result.HTTPStatus != 404 && result.HTTPStatus != 405 {
			return
		}
		if ok {
			var catalog struct {
				Data []struct {
					ID         string            `json:"id"`
					Capability string            `json:"capability"`
					Languages  []string          `json:"languages"`
					Voices     []json.RawMessage `json:"voices"`
				} `json:"data"`
			}
			if json.Unmarshal(body, &catalog) != nil || catalog.Data == nil {
				result.ErrorKind = KindResponse
				return
			}
			for _, m := range catalog.Data {
				if backend == compatibility.NeMoSpeechV1 && m.Capability != "speech" {
					continue
				}
				if (m.ID == model || backend == compatibility.NeMoSpeechV1 && model == "") && m.Voices != nil {
					voices = m.Voices
					if backend == compatibility.NeMoSpeechV1 {
						seenLanguages := map[string]bool{}
						for _, language := range m.Languages {
							if language != "" && modelprofile.MagpieLanguage(language) && safePeerString(language, key) != "" && !seenLanguages[language] {
								seenLanguages[language] = true
								result.Languages = append(result.Languages, language)
							}
						}
					}
					result.Scope = VoiceScopeModel
					break
				}
			}
		}
	}
	// NeMo has no /audio/voices endpoint. Never merge another capability or
	// fall back to an unrelated server-wide inventory for the selected model.
	if backend == compatibility.NeMoSpeechV1 && voices == nil {
		if result.ErrorKind == "" {
			result.ErrorKind = KindModelNotListed
		}
		return
	}
	if voices == nil {
		result.ErrorKind = ""
		body, ok := get("audio/voices")
		if !ok {
			return
		}
		var list struct {
			Voices []json.RawMessage `json:"voices"`
		}
		if json.Unmarshal(body, &list) != nil || list.Voices == nil {
			result.ErrorKind = KindResponse
			return
		}
		voices = list.Voices
		result.Scope = VoiceScopeServer
	}
	seen := map[string]bool{}
	for _, raw := range voices {
		var v Voice
		if len(raw) > 0 && raw[0] == '"' {
			if (backend != compatibility.KokoroFastAPI && backend != compatibility.VLLMOmni && backend != compatibility.NeMoSpeechV1) || json.Unmarshal(raw, &v.ID) != nil {
				result.ErrorKind = KindResponse
				result.Voices = nil
				return
			}
		} else if json.Unmarshal(raw, &v) != nil {
			result.ErrorKind = KindResponse
			result.Voices = nil
			return
		}
		if !validVoiceID(v.ID, key) || seen[v.ID] {
			continue
		}
		if len(result.Voices) >= MaxDiscoveredVoices {
			result.Truncated = true
			continue
		}
		seen[v.ID] = true
		v.Name = safePeerString(v.Name, key)
		if v.Name == "" {
			v.Name = v.ID
		}
		v.Language = safePeerString(v.Language, key)
		result.Voices = append(result.Voices, v)
	}
	return
}
func validVoiceID(id, key string) bool {
	if id == "" || len(id) > 200 || !utf8.ValidString(id) || strings.TrimSpace(id) != id || (key != "" && strings.Contains(id, key)) {
		return false
	}
	for _, r := range id {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
