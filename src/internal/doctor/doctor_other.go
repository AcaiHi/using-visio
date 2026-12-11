//go:build !windows

package doctor

import (
	"fmt"
	"runtime"
)

// Run executes cross-platform diagnostics and reports graceful degradation on non-Windows OSes.
func Run(opts Options) Report {
	return Report{
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Quick:   opts.Quick,
		Ready:   false,
		Summary: "Visio COM automation is unavailable on non-Windows OSes; offline `visio-cli sanitize-svg` works natively here.",
		Checks: []CheckItem{
			{
				Name:     "Platform",
				Status:   StatusMissing,
				Required: true,
				Detail:   fmt.Sprintf("running on %s/%s; Microsoft Visio COM requires Windows", runtime.GOOS, runtime.GOARCH),
			},
			{
				Name:     "Offline SVG Sanitizer",
				Status:   StatusOK,
				Required: false,
				Detail:   "`visio-cli sanitize-svg` is pure Go and ready on this platform",
			},
		},
	}
}
