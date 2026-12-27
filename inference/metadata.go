package inference

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	// MaxDiscoveredModels limits the number of distinct models returned per probe.
	MaxDiscoveredModels = 200
	// MaxDiscoveredModelIDBytes limits the length of each returned model ID.
	MaxDiscoveredModelIDBytes = 200
)

// MetadataResult describes a metadata probe. Reachable means the server sent
// an HTTP response. Check ErrorKind for failure even when Reachable is true.
// ModelPresence is "listed", "not-listed", or "unavailable". The returned
// inventory is limited to [MaxDiscoveredModels] distinct IDs.
//
// ErrorKind is empty on success. Otherwise it is [KindInvalidSettings],
// [KindInvalidURL], [KindTimeout], [KindCancelled], [KindDNS], [KindTLS],
// [KindNetwork], [KindHTTP], [KindResponse], or [KindResponseTooLarge]. Plain
// HTTP without [Endpoint.AllowInsecureHTTP] reports [KindInvalidSettings].
type MetadataResult struct {
	// Models is the listed models with any details the server gave.
	Models []ModelMetadata
	// ServerVersion is the version a NeMo server reported, if any.
	ServerVersion string
	// Reachable is true once the server sent an HTTP response.
	Reachable bool
	// Probe is "models" or "health".
	Probe string
	// RequestedURL is the address that was checked.
	RequestedURL string
	// HTTPStatus is the response status, or zero without a response.
	HTTPStatus int
	// LatencyMilliseconds is how long the check took.
	LatencyMilliseconds int64
	// ErrorKind is the failure category, or empty on success.
	ErrorKind string
	// ModelPresence says whether the requested model was listed.
	ModelPresence string
	// ModelIDs is the listed model names.
	ModelIDs []string
}

// MetadataTarget returns the probe kind and URL without contacting the server.
// An empty health path selects the models route. A leading slash keeps the
// base path, so /health on a /v1 base selects /v1/health.
func MetadataTarget(base, health string) (probe, requestedURL string, err error) {
	probe = "models"
	suffix := "models"
	if health != "" {
		probe = "health"
		suffix = strings.TrimPrefix(health, "/")
	}
	requestedURL, err = endpoint(base, suffix)
	return
}

// TestMetadata checks the model inventory or health route without invoking
// a model. A successful inventory lookup establishes only what the server
// advertises. A health check leaves ModelPresence set to "unavailable".
func (c *Client) TestMetadata(ctx context.Context, input MetadataRequest) (result MetadataResult) {
	result.ModelPresence = "unavailable"
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		result.ErrorKind = KindInvalidSettings
		return
	}
	base, health, key, model := selected.BaseURL, input.HealthPath, selected.APIKey, input.Model
	started := time.Now()
	defer func() { result.LatencyMilliseconds = time.Since(started).Milliseconds() }()
	result.ModelPresence = "unavailable"
	result.Probe, result.RequestedURL, _ = MetadataTarget(base, health)
	if result.RequestedURL == "" {
		result.ErrorKind = KindInvalidURL
		return result
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, result.RequestedURL, nil)
	if err != nil {
		result.ErrorKind = KindInvalidURL
		return result
	}
	selected.applyHeaders(req)
	resp, err := c.http.Do(req)
	if err != nil {
		result.ErrorKind = metadataNetworkErrorKind(err)
		return result
	}
	defer resp.Body.Close()
	result.Reachable = true
	result.HTTPStatus = resp.StatusCode
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		result.ErrorKind = metadataBodyErrorKind(err)
		return result
	}
	if len(body) > maxResponse {
		result.ErrorKind = KindResponseTooLarge
		return result
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		result.ErrorKind = KindHTTP
		return result
	}
	if health != "" {
		var status struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(body, &status) == nil && len(status.Version) <= 64 {
			result.ServerVersion = safePeerString(status.Version, key)
		}
		return result
	}
	var list struct {
		Data []struct {
			ID         string `json:"id"`
			Capability string `json:"capability"`
			Device     string `json:"device"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &list) != nil || list.Data == nil {
		result.ErrorKind = KindResponse
		return result
	}
	result.ModelPresence = "not-listed"
	seen := make(map[string]struct{}, min(len(list.Data), MaxDiscoveredModels))
	for _, value := range list.Data {
		// Do not publish reflected credentials as selectable model IDs.
		if safePeerString(value.ID, key) == "" {
			continue
		}
		if value.ID == model {
			result.ModelPresence = "listed"
		}
		if value.ID == "" || len(value.ID) > MaxDiscoveredModelIDBytes || len(result.ModelIDs) >= MaxDiscoveredModels {
			continue
		}
		if _, exists := seen[value.ID]; exists {
			continue
		}
		seen[value.ID] = struct{}{}
		result.ModelIDs = append(result.ModelIDs, value.ID)
		device := ""
		if len(value.Device) <= 64 {
			device = safePeerString(value.Device, key)
		}
		result.Models = append(result.Models, ModelMetadata{ID: value.ID, Capability: advertisedCapability(value.Capability), Device: device})
	}
	return result
}

// metadataBodyErrorKind covers a response that stopped after its headers.
func metadataBodyErrorKind(err error) string {
	if kind := metadataNetworkErrorKind(err); kind == KindCancelled || kind == KindTimeout {
		return kind
	}
	return KindResponse
}

func metadataNetworkErrorKind(err error) string {
	if errors.Is(err, context.Canceled) {
		return KindCancelled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return KindTimeout
	}
	var networkErr net.Error
	if errors.As(err, &networkErr) && networkErr.Timeout() {
		return KindTimeout
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return KindDNS
	}
	var verificationErr *tls.CertificateVerificationError
	var unknownAuthority x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	var invalidCert x509.CertificateInvalidError
	var recordHeader tls.RecordHeaderError
	if errors.As(err, &verificationErr) || errors.As(err, &unknownAuthority) || errors.As(err, &hostnameErr) || errors.As(err, &invalidCert) || errors.As(err, &recordHeader) {
		return KindTLS
	}
	return KindNetwork
}
