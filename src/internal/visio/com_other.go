//go:build !windows

package visio

// Convert is unavailable on non-Windows platforms because Visio COM is Windows-only.
func Convert(_ ConvertOptions) (*ConvertResult, error) {
	return nil, ErrUnsupportedPlatform
}

// Inspect is unavailable on non-Windows platforms because Visio COM is Windows-only.
func Inspect(_ string, _ bool) (*DocInfo, error) {
	return nil, ErrUnsupportedPlatform
}

// LaunchVersion is unavailable on non-Windows platforms.
func LaunchVersion() (string, error) {
	return "", ErrUnsupportedPlatform
}
