// Package visio defines cross-platform types, path resolution, text formatting,
// and Windows Visio COM automation for borderless VSD/VSDX conversion and inspection.
package visio

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ErrUnsupportedPlatform is returned when Visio COM operations are invoked on non-Windows OSes.
var ErrUnsupportedPlatform = errors.New("Visio COM automation requires Windows with Microsoft Visio installed (use `visio-cli sanitize-svg` for cross-platform SVG preprocessing)")

// ConvertOptions controls SVG/VSD/VSDX to borderless VSD/VSDX conversion.
type ConvertOptions struct {
	InputPath  string
	OutputPath string
	Page       int  // 1-based foreground page index when input is .vsd/.vsdx (default 1)
	KeepGroup  bool // Keep top-level group created by Visio SVG import
	KeepRawSVG bool // Skip visioSafeSVG preprocessing before import
}

// ConvertResult summarizes a completed conversion.
type ConvertResult struct {
	InputPath        string   `json:"input_path"`
	OutputPath       string   `json:"output_path"`
	ShapeCount       int      `json:"shape_count"`
	PageWidthInches  float64  `json:"page_width_in"`
	PageHeightInches float64  `json:"page_height_in"`
	SanitizedSVG     bool     `json:"sanitized_svg"`
	RewrittenMarkers []string `json:"rewritten_markers,omitempty"`
	FixedPercentSize bool     `json:"fixed_percent_size,omitempty"`
	Warnings         []string `json:"warnings,omitempty"`
}

// ShapeInfo holds read-only metadata for a top-level shape on a Visio page.
type ShapeInfo struct {
	Name   string   `json:"name"`
	Text   string   `json:"text"`
	Layers []string `json:"layers"`
}

// PageInfo holds read-only metadata for a single Visio page.
type PageInfo struct {
	Index           int         `json:"index"`
	Name            string      `json:"name"`
	Background      bool        `json:"background"`
	BackPage        string      `json:"back_page"`
	WidthInches     float64     `json:"width_in"`
	HeightInches    float64     `json:"height_in"`
	ShapeCount      int         `json:"shape_count"`
	Layers          []string    `json:"layers"`
	Shapes          []ShapeInfo `json:"shapes"`
	ShapesTruncated bool        `json:"shapes_truncated,omitempty"`
}

// DocInfo holds read-only inspection output for a Visio document.
type DocInfo struct {
	Path  string     `json:"path"`
	Pages []PageInfo `json:"pages"`
}

// DefaultPreviewLimit is the number of top-level shapes listed per page unless --all is set.
const DefaultPreviewLimit = 12

// FlattenText replaces line feeds, carriage returns, and Visio soft line breaks
// (U+2028) with spaces so each shape summary stays on a single line.
func FlattenText(text string) string {
	r := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\u2028", " ")
	return r.Replace(text)
}

// TruncateRunes truncates s to at most maxRunes Unicode code points without
// splitting multi-byte UTF-8 characters.
func TruncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

// ValidateInputExt checks whether path has a supported input extension (.svg, .vsd, .vsdx).
func ValidateInputExt(path string) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".svg", ".vsd", ".vsdx":
		return ext, nil
	default:
		return "", fmt.Errorf("unsupported input extension %q (expected .svg, .vsd, or .vsdx)", ext)
	}
}

// ValidateOutputExt checks whether path has a supported output extension (.vsd, .vsdx).
func ValidateOutputExt(path string) (string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".vsd", ".vsdx":
		return ext, nil
	default:
		return "", fmt.Errorf("unsupported output extension %q (expected .vsd or .vsdx)", ext)
	}
}

// ResolveOutputPath computes the default output path when omitted and validates
// that output will not overwrite the input file.
func ResolveOutputPath(srcAbs, explicitOut string) (string, error) {
	inExt, err := ValidateInputExt(srcAbs)
	if err != nil {
		return "", err
	}
	var outAbs string
	if strings.TrimSpace(explicitOut) != "" {
		outAbs, err = filepath.Abs(explicitOut)
		if err != nil {
			return "", fmt.Errorf("resolve output path: %w", err)
		}
	} else {
		base := strings.TrimSuffix(srcAbs, filepath.Ext(srcAbs))
		if inExt == ".svg" {
			outAbs = base + ".vsd"
		} else {
			outAbs = base + "-tight.vsd"
		}
	}
	if _, err := ValidateOutputExt(outAbs); err != nil {
		return "", err
	}
	if strings.EqualFold(filepath.Clean(outAbs), filepath.Clean(srcAbs)) {
		return "", errors.New("output path must not overwrite the input file")
	}
	return outAbs, nil
}
