package managedruntime

import (
	"strconv"
	"strings"
)

func macOSVersion(value string) uint32 {
	parts := strings.Split(value, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	var version uint32
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 8)
		if err != nil {
			return 0
		}
		version |= uint32(n) << (16 - 8*i)
	}
	return version
}

func supportsOSVersion(provider ProviderID, os string, version uint32) bool {
	// The pinned llama.cpp b10809 and NeMo v0.4.0 macOS binaries target Ventura
	// 13.3, independently of Freehand's macOS 13.0 application minimum.
	return os != "darwin" || (provider != LlamaCPP && provider != NeMoSpeechCPP) || version >= macOSVersion("13.3")
}
