package managedruntime

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"testing"
)

func TestFailureMessagesSeparateCausesWithoutLeakingThem(t *testing.T) {
	generic := failureMessage("install", errors.New("private diagnostic"))
	seen := map[string]string{generic: "generic"}
	for name, tc := range map[string]struct {
		phase string
		cause error
	}{
		"damaged download":     {"download", ErrIntegrity},
		"damaged install":      {"start", ErrIntegrity},
		"refused download":     {"install", ErrDownload},
		"interrupted stream":   {"install", io.ErrUnexpectedEOF},
		"provider running":     {"start", errProviderRunning},
		"missing installation": {"start", ErrNotInstalled},
		"missing supervisor":   {"start", ErrSupervisorRequired},
		"cuda unavailable":     {"install", errCUDAUnavailable},
		"vulkan unavailable":   {"install", errVulkanUnavailable},
	} {
		message := failureMessage(tc.phase, fmt.Errorf("private diagnostic: %w", tc.cause))
		if other, ok := seen[message]; ok || strings.Contains(message, "private") {
			t.Errorf("%s: %q repeats %q or leaks its cause", name, message, other)
		}
		seen[message] = name
	}
	unreachable := &url.Error{Op: "Get", URL: "https://private.invalid/file", Err: errors.New("private diagnostic")}
	if got := failureMessage("download", unreachable); seen[got] != "interrupted stream" || strings.Contains(got, "private") {
		t.Errorf("unreachable server: %q", got)
	}
	// Only a download can blame the connection.
	if got := failureMessage("start", io.ErrUnexpectedEOF); got != generic {
		t.Errorf("start blamed the connection: %q", got)
	}
}
