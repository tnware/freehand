package managedruntime

import (
	"errors"
	"slices"
)

// graphicsAdapter is what the operating system reports about one graphics card.
type graphicsAdapter struct {
	// vulkan means its driver installed Vulkan support.
	vulkan bool
	// memory is the dedicated memory in bytes.
	memory uint64
}

// A card with 4 GB reports slightly less. Integrated graphics usually reports
// far less, and may not be faster than the processor.
const vulkanRecommendedMemory = 3584 << 20

var errVulkanUnavailable = errors.New("No graphics driver with Vulkan support was found. Update the graphics driver or choose CPU.")

func vulkanAvailable(adapters []graphicsAdapter) bool {
	return slices.ContainsFunc(adapters, func(a graphicsAdapter) bool { return a.vulkan })
}

func vulkanRecommended(adapters []graphicsAdapter) bool {
	return slices.ContainsFunc(adapters, func(a graphicsAdapter) bool {
		return a.vulkan && a.memory >= vulkanRecommendedMemory
	})
}
