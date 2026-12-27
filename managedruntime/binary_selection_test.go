package managedruntime

import (
	"slices"
	"testing"
)

func TestBinarySelectionCUDAWarmup(t *testing.T) {
	if !llamaProvider.descriptor().Supported {
		t.Skip("Windows x64 recipe")
	}
	for _, backend := range hostBackends(LlamaCPP) {
		args, err := llamaProvider.arguments([]string{"s1-mini"}, t.TempDir(), 1234, backend)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(args, "--no-warmup") != (backend == "cpu") {
			t.Fatalf("%s args=%v", backend, args)
		}
	}
}

func TestBinarySelectionHostAndMetadata(t *testing.T) {
	for _, provider := range []ProviderID{LlamaCPP, WhisperCPP} {
		for _, tc := range []struct {
			name, os, arch, vendor, metadata, want string
			ordinal                                int
			known, supported                       bool
		}{
			{"qualified", "windows", "amd64", "nvidia", "551.78, 5.0", "cuda", 0, true, true},
			{"old driver", "windows", "amd64", "nvidia", "551.77, 8.6", "cpu", 0, true, true},
			{"unknown", "windows", "amd64", "", "", "cpu", 0, false, true},
			{"malformed", "windows", "amd64", "nvidia", "NaN, 8.6", "cpu", 0, true, true},
			{"multiple GPUs", "windows", "amd64", "nvidia", "551.78, 8.6\n551.78, 8.6", "cpu", 0, true, true},
			{"old GPU", "windows", "amd64", "nvidia", "551.78, 3.5", "cpu", 0, true, true},
			{"wrong vendor", "windows", "amd64", "amd", "610.62, 12.0", "cpu", 0, true, true},
			{"wrong ordinal", "windows", "amd64", "nvidia", "610.62, 12.0", "cpu", 1, true, true},
			{"windows arm", "windows", "arm64", "nvidia", "610.62, 12.0", "", 0, true, false},
		} {
			t.Run(string(provider)+tc.name, func(t *testing.T) {
				got, err := selectBinaryOptions(provider, binaryHost{os: tc.os, arch: tc.arch, gpu: gpuMetadata{vendor: tc.vendor, ordinal: tc.ordinal, output: tc.metadata, known: tc.known}})
				if err != nil || got.RecommendedBackend != tc.want || got.Supported != tc.supported || got.Reason == "" {
					t.Fatalf("options=%+v err=%v", got, err)
				}
				if got.Options[1].Available != (tc.want == "cuda") {
					t.Fatalf("CUDA admission disagrees: %+v", got)
				}
			})
		}
	}
	const gigabyte = 1 << 30
	for _, tc := range []struct {
		name     string
		provider ProviderID
		graphics []graphicsAdapter
		nvidia   string
		want     string
		vulkan   bool
	}{
		{"dedicated AMD or Intel", LlamaCPP, []graphicsAdapter{{vulkan: true, memory: 8 * gigabyte}}, "", "vulkan", true},
		{"dedicated for NeMo", NeMoSpeechCPP, []graphicsAdapter{{vulkan: true, memory: 8 * gigabyte}}, "", "vulkan", true},
		{"4 GB as Windows reports it", LlamaCPP, []graphicsAdapter{{vulkan: true, memory: 0xFFF00000}}, "", "vulkan", true},
		{"integrated and dedicated", LlamaCPP, []graphicsAdapter{{vulkan: true, memory: gigabyte / 8}, {vulkan: true, memory: 8 * gigabyte}}, "", "vulkan", true},
		{"integrated only", LlamaCPP, []graphicsAdapter{{vulkan: true, memory: gigabyte / 8}}, "", "cpu", true},
		{"no Vulkan driver", LlamaCPP, []graphicsAdapter{{memory: 8 * gigabyte}}, "", "cpu", false},
		{"no graphics", LlamaCPP, nil, "", "cpu", false},
		{"NVIDIA prefers CUDA", LlamaCPP, []graphicsAdapter{{vulkan: true, memory: 8 * gigabyte}}, "610.62, 12.0", "cuda", true},
		{"NVIDIA too old for CUDA", NeMoSpeechCPP, []graphicsAdapter{{vulkan: true, memory: 8 * gigabyte}}, "560.0, 12.0", "vulkan", true},
		{"no Vulkan build", WhisperCPP, []graphicsAdapter{{vulkan: true, memory: 8 * gigabyte}}, "", "cpu", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := binaryHost{os: "windows", arch: "amd64", graphics: tc.graphics, gpu: gpuMetadata{vendor: "nvidia", output: tc.nvidia, known: tc.nvidia != ""}}
			got, err := selectBinaryOptions(tc.provider, host)
			if err != nil || got.RecommendedBackend != tc.want {
				t.Fatalf("options=%+v err=%v", got, err)
			}
			if vulkan := slices.ContainsFunc(got.Options, func(o BinaryOption) bool { return o.Backend == "vulkan" && o.Available }); vulkan != tc.vulkan {
				t.Fatalf("Vulkan available=%t: %+v", vulkan, got)
			}
		})
	}
	for _, tc := range []struct {
		provider   ProviderID
		arch, want string
		supported  bool
	}{
		{LlamaCPP, "arm64", "metal", true},
		{LlamaCPP, "amd64", "cpu", true},
		{WhisperCPP, "arm64", "", false},
		{WhisperCPP, "amd64", "", false},
	} {
		got, err := selectBinaryOptions(tc.provider, binaryHost{os: "darwin", arch: tc.arch, osVersion: macOSVersion("13.3")})
		if err != nil || got.Supported != tc.supported || got.RecommendedBackend != tc.want || got.Options[1].Backend != "metal" {
			t.Fatalf("macOS recipe admission: %+v %v", got, err)
		}
	}
	for _, version := range []string{"", "unknown", "13.0", "13.2.1"} {
		got, err := selectBinaryOptions(LlamaCPP, binaryHost{os: "darwin", arch: "arm64", osVersion: macOSVersion(version)})
		if err != nil || got.Supported || got.RecommendedBackend != "" || got.Options[1].Available {
			t.Fatalf("unsupported macOS version admitted: %+v %v", got, err)
		}
	}
	if _, err := selectBinaryOptions(ProviderID("../llama"), binaryHost{}); err == nil {
		t.Fatal("unknown provider accepted")
	}
}
