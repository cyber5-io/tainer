//go:build !darwin

package doctor

// The macOS login item exists on macOS only; Linux has its own menu check.
const loginItemApplies = false

func macOSMajor() int { return 0 }
