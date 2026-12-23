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

// TextSlack is the width multiplier applied to TEXTWIDTH(TheText) to prevent unintended wrapping.
const TextSlack = 1.03

// PageSummary describes a page's name and foreground/background role for page selection.
type PageSummary struct {
	Name       string
	Background bool
}

// SelectForegroundPage resolves a 1-based foreground page index while ignoring background pages.
func SelectForegroundPage(pages []PageSummary, targetPage int) (string, error) {
	var fg []string
	for _, p := range pages {
		if !p.Background {
			fg = append(fg, p.Name)
		}
	}
	if targetPage < 1 || targetPage > len(fg) {
		return "", fmt.Errorf("page %d out of range; document has %d foreground page(s)", targetPage, len(fg))
	}
	return fg[targetPage-1], nil
}

// PlanPageDeletions returns page names to delete in a safe two-phase order:
// non-target foreground pages first, then background pages. Deleting background
// pages last ensures Visio never refuses Page.Delete(0) due to another
// foreground page still referencing that background page.
func PlanPageDeletions(pages []PageSummary, keepName string) []string {
	var fgDel, bgDel []string
	for _, p := range pages {
		if p.Name == keepName {
			continue
		}
		if p.Background {
			bgDel = append(bgDel, p.Name)
		} else {
			fgDel = append(fgDel, p.Name)
		}
	}
	return append(fgDel, bgDel...)
}

// FitTextBoxWidth computes the tightened width for a pure-text shape.
// When grow is false (existing VSD input), text wider than its box is assumed to be
// intentionally wrapped and left untouched.
func FitTextBoxWidth(width, textWidth float64, grow bool) (newWidth float64, changed bool) {
	if textWidth <= 0 || (!grow && textWidth > width*1.001) {
		return width, false
	}
	return textWidth * TextSlack, true
}

// ReanchorPinX computes the adjusted PinX after Width has been updated from oldWidth to newWidth,
// taking into account both oldLocPinX (before Width update) and newLocPinX (re-read after Width update,
// since LocPinX is typically governed by a formula like Width*0.5) while preserving left (0),
// center (1), or right (2) horizontal alignment.
func ReanchorPinX(oldWidth, newWidth, oldPinX, oldLocPinX, newLocPinX float64, horzAlign int) float64 {
	left := oldPinX - oldLocPinX
	var shift float64
	switch horzAlign {
	case 0:
		shift = 0
	case 2:
		shift = oldWidth - newWidth
	default:
		shift = (oldWidth - newWidth) / 2
	}
	return left + shift + newLocPinX
}

// FitTextBox computes the tightened width and adjusted PinX assuming a fixed locPinX.
// Callers mutating live Visio shapes whose LocPinX uses a Width-dependent formula (such as Width*0.5)
// should use FitTextBoxWidth, set Width first, re-read LocPinX, and then call ReanchorPinX.
func FitTextBox(width, textWidth, pinX, locPinX float64, horzAlign int, grow bool) (newWidth, newPinX float64, changed bool) {
	nw, ok := FitTextBoxWidth(width, textWidth, grow)
	if !ok {
		return width, pinX, false
	}
	return nw, ReanchorPinX(width, nw, pinX, locPinX, locPinX, horzAlign), true
}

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
