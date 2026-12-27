package managedruntime

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The Vulkan loader finds drivers through the same entries. Reading them never
// starts a driver.
const displayAdapters = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`

func hostGraphics() []graphicsAdapter {
	class, err := registry.OpenKey(windows.HKEY_LOCAL_MACHINE, displayAdapters, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer class.Close()
	names, err := class.ReadSubKeyNames(64)
	if err != nil && len(names) == 0 {
		return nil
	}
	var adapters []graphicsAdapter
	for _, name := range names {
		if a, ok := readGraphicsAdapter(class, name); ok {
			adapters = append(adapters, a)
		}
	}
	return adapters
}

func readGraphicsAdapter(class registry.Key, name string) (graphicsAdapter, bool) {
	// Some subkeys, such as Properties, are not adapters and deny access.
	key, err := registry.OpenKey(class, name, registry.QUERY_VALUE)
	if err != nil {
		return graphicsAdapter{}, false
	}
	defer key.Close()
	if _, _, err := key.GetStringValue("MatchingDeviceId"); err != nil {
		return graphicsAdapter{}, false
	}
	var a graphicsAdapter
	a.memory, _, _ = key.GetIntegerValue("HardwareInformation.qwMemorySize")
	size, _, err := key.GetValue("VulkanDriverName", nil)
	a.vulkan = err == nil && size > 2
	return a, true
}
