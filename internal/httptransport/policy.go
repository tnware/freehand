// Package httptransport owns the transport admission shared by completed and
// realtime inference. It does not select models or perform network operations.
package httptransport

import (
	"errors"
	"maps"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

// ParseEndpoint accepts a caller-selected HTTP deployment only when explicitly
// enabled. Configuration errors never contain the rejected URL or credential.
func ParseEndpoint(base string, allowHTTP bool) (*url.URL, error) {
	u, err := url.Parse(base)
	if len(base) > 2048 || err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("endpoint must be an HTTP or HTTPS URL without credentials, query, or fragment")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && allowHTTP) {
		return nil, errors.New("endpoint requires HTTPS unless insecure HTTP is explicitly enabled")
	}
	return u, nil
}

// Join preserves a reverse-proxy prefix, including the legacy base-relative
// health-path convention. Admission must precede this route construction.
func Join(base, route string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", errors.New("invalid endpoint")
	}
	u.Path = path.Join(strings.TrimSuffix(u.Path, "/"), route)
	u.RawPath = ""
	return u.String(), nil
}

// ValidateKey rejects a key that HTTP would change in transit. Header values
// lose surrounding spaces and tabs, and the search for a reflected credential
// needs the exact bytes that were sent.
func ValidateKey(key string) error {
	if len(key) > 4096 || !validHeaderValue(key) || strings.Trim(key, " \t") != key {
		return errors.New("credential is invalid")
	}
	return nil
}

var headerNameRE = regexp.MustCompile("^[!#$%&'*+\\-.^_`|~0-9A-Za-z]+$")

// Headers returns a request-owned copy. Authentication and protocol headers
// cannot be supplied through the custom-header escape hatch.
func Headers(headers map[string]string) (map[string]string, error) {
	if len(headers) > 32 {
		return nil, errors.New("at most 32 custom headers are allowed")
	}
	blocked := map[string]bool{
		"accept": true, "authorization": true, "host": true, "content-type": true,
		"content-length": true, "cookie": true, "connection": true, "keep-alive": true,
		"proxy-authenticate": true, "proxy-authorization": true, "te": true,
		"trailer": true, "transfer-encoding": true, "upgrade": true,
	}
	seen := make(map[string]bool, len(headers))
	total := 0
	for name, value := range headers {
		lower := strings.ToLower(http.CanonicalHeaderKey(name))
		total += len(name) + len(value)
		if len(name) > 256 || len(value) > 4096 || total > 16*1024 || !headerNameRE.MatchString(name) || blocked[lower] || seen[lower] || strings.HasPrefix(lower, "sec-websocket-") || strings.Contains(lower, "api-key") || strings.Contains(lower, "token") || strings.Contains(lower, "secret") || !validHeaderValue(value) {
			return nil, errors.New("custom header is invalid or reserved")
		}
		seen[lower] = true
	}
	return maps.Clone(headers), nil
}

func validHeaderValue(value string) bool {
	for i := range len(value) {
		b := value[i]
		if b != '\t' && (b < 0x20 || b == 0x7f) {
			return false
		}
	}
	return true
}

// SnapshotClient copies configuration but shares its concurrency-safe transport.
// Redirect denial is library policy even when the caller's client allows it.
func SnapshotClient(source *http.Client) *http.Client {
	var client http.Client
	if source != nil {
		client = *source
	} else {
		client.Transport = &http.Transport{Proxy: http.ProxyFromEnvironment, MaxIdleConns: 4, MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 10 * time.Second}
	}
	client.CheckRedirect = func(next *http.Request, _ []*http.Request) error {
		// For 307 and 308, net/http may have called GetBody before consulting
		// this policy. No transport will receive the denied request to close it.
		if next.Body != nil {
			next.Body.Close()
		}
		return http.ErrUseLastResponse
	}
	return &client
}
