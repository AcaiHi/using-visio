// Package doctor runs environment readiness checks for using-visio, including
// COM registry inspection, default printer risk diagnostics, and graceful
// non-Windows degradation.
package doctor

import (
	"fmt"
	"regexp"
	"strings"
)

// Status describes the check outcome for a single diagnostic item.
type Status string

const (
	StatusOK      Status = "ok"
	StatusWarn    Status = "warn"
	StatusMissing Status = "missing"
	StatusInfo    Status = "info"
)

// CheckItem represents one diagnostic line in a doctor report.
type CheckItem struct {
	Name     string `json:"name"`
	Status   Status `json:"status"`
	Required bool   `json:"required"`
	Detail   string `json:"detail,omitempty"`
}

// Report aggregates all diagnostic checks for the current environment.
type Report struct {
	OS      string      `json:"os"`
	Arch    string      `json:"arch"`
	Quick   bool        `json:"quick"`
	Ready   bool        `json:"ready"`
	Summary string      `json:"summary"`
	Checks  []CheckItem `json:"checks"`
}

// Options configures a doctor run.
type Options struct {
	Quick bool // Skip live Visio COM startup test
}

var reNetPort = regexp.MustCompile(`(?i)^(?:wsd-|ip_|tcp_|lpr|http://|https://|ipp://|\\\\|\d{1,3}(?:\.\d{1,3}){3})`)

// PrinterRiskHint evaluates whether a Windows default printer is offline or backed
// by a network port that can cause Visio to hang or crash during layout/import.
func PrinterRiskHint(name, portName string, workOffline, isNetwork bool) string {
	trimmedName := strings.TrimSpace(name)
	trimmedPort := strings.TrimSpace(portName)
	if trimmedName == "" {
		return "no default printer configured; Visio layout may fail (set Microsoft Print to PDF as default)"
	}
	if workOffline {
		return fmt.Sprintf("%s (offline; can crash or stall Visio conversion — switch default printer to Microsoft Print to PDF)", trimmedName)
	}
	low := strings.ToLower(trimmedName)
	if isNetwork || strings.HasPrefix(trimmedName, `\\`) ||
		strings.Contains(low, "http://") || strings.Contains(low, "https://") || strings.Contains(low, "ipp://") {
		return fmt.Sprintf("%s (network printer; if offline it can crash or stall Visio — switch default printer to Microsoft Print to PDF)", trimmedName)
	}
	if trimmedPort != "" && reNetPort.MatchString(trimmedPort) {
		return fmt.Sprintf("%s (network port %s; if offline it can crash or stall Visio — switch default printer to Microsoft Print to PDF)", trimmedName, trimmedPort)
	}
	return ""
}

// FormatText renders a human-readable diagnostic table for terminal output.
func (r Report) FormatText() string {
	var b strings.Builder
	for _, c := range r.Checks {
		var tag string
		switch c.Status {
		case StatusOK:
			tag = "OK  "
		case StatusWarn:
			tag = "WARN"
		case StatusMissing:
			tag = "MISS"
		default:
			tag = "INFO"
		}
		if c.Detail != "" {
			fmt.Fprintf(&b, "[%s] %s: %s\n", tag, c.Name, c.Detail)
		} else {
			fmt.Fprintf(&b, "[%s] %s\n", tag, c.Name)
		}
	}
	b.WriteString(r.Summary)
	b.WriteByte('\n')
	return b.String()
}
