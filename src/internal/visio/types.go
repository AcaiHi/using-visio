// Package visio defines cross-platform types, path resolution, text formatting,
// and Windows Visio COM automation for borderless VSD/VSDX conversion and inspection.
package visio

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/AcaiHi/using-visio/internal/svgsafe"
)

// ErrUnsupportedPlatform is returned when Visio COM operations are invoked on non-Windows OSes.
var ErrUnsupportedPlatform = errors.New("Visio COM automation requires Windows with Microsoft Visio installed (use `visio-cli sanitize-svg` for cross-platform SVG preprocessing)")

// ConvertOptions controls SVG/VSD/VSDX to borderless VSD/VSDX conversion.
type ConvertOptions struct {
	InputPath     string
	OutputPath    string
	Page          int    // 1-based foreground page index when input is .vsd/.vsdx (default 1)
	KeepGroup     bool   // Keep top-level group created by Visio SVG import
	KeepRawSVG    bool   // Skip visioSafeSVG preprocessing before import
	KeepMarkers   bool   // Keep SVG <marker> references instead of expanding basic triangle markers
	FontLatin     string // Optional Latin font override for Char.Font
	FontAsian     string // Optional Asian/CJK font override for Char.AsianFont
	CalibrateText bool   // Calibrate SVG <text> PinX/LocPinX/Para.HorzAlign via 2-corner anchors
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
	ExpandedMarkers  []string `json:"expanded_markers,omitempty"`
	FixedPercentSize bool     `json:"fixed_percent_size,omitempty"`
	LockedFontLatin  string   `json:"locked_font_latin,omitempty"`
	LockedFontAsian  string   `json:"locked_font_asian,omitempty"`
	CalibratedTexts  int      `json:"calibrated_texts,omitempty"`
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

var fontAliasGroups = [][]string{
	{"Microsoft JhengHei", "微軟正黑體"},
	{"Microsoft JhengHei UI", "微軟正黑體 UI"},
	{"Microsoft JhengHei Light", "微軟正黑體 Light"},
	{"DFKai-SB", "標楷體"},
	{"PMingLiU", "新細明體"},
	{"MingLiU", "細明體"},
	{"Microsoft YaHei", "微软雅黑"},
	{"Microsoft YaHei UI", "微软雅黑 UI"},
	{"SimSun", "宋体"},
	{"NSimSun", "新宋体"},
	{"SimHei", "黑体"},
	{"KaiTi", "楷体"},
	{"FangSong", "仿宋"},
}

// ResolveFontID looks up requested inside a Visio document's font map, falling
// back to known English <-> localized CJK Windows Visio font name aliases.
func ResolveFontID(fonts map[string]int32, requested string) (matchedName string, id int32, ok bool) {
	req := strings.TrimSpace(requested)
	if req == "" || len(fonts) == 0 {
		return "", 0, false
	}

	keys := make([]string, 0, len(fonts))
	for k := range fonts {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	candidates := []string{req}
	reqLow := strings.ToLower(req)
	for _, grp := range fontAliasGroups {
		matchedGrp := false
		for _, alias := range grp {
			if strings.ToLower(alias) == reqLow {
				matchedGrp = true
				break
			}
		}
		if matchedGrp {
			for _, alias := range grp {
				if strings.ToLower(alias) != reqLow {
					candidates = append(candidates, alias)
				}
			}
		}
	}

	for _, cand := range candidates {
		if id, exists := fonts[cand]; exists {
			return cand, id, true
		}
		for _, k := range keys {
			if strings.EqualFold(k, cand) {
				return k, fonts[k], true
			}
		}
	}
	return "", 0, false
}

// AnchorToPageX converts a shape's group-local PinX into Page X coordinates
// given the containing group's PinX and LocPinX (when Angle is 0).
func AnchorToPageX(localPinX, groupPinX, groupLocPinX float64) float64 {
	return localPinX + (groupPinX - groupLocPinX)
}

// ComputeCalibrationScale derives the linear SVG-to-Visio X mapping (scale, offset)
// from two corner anchor shapes placed at SVG x = vx0 + 0.1 and vx0 + vw - 0.1.
func ComputeCalibrationScale(ax1, ax2, vx0, vw float64) (scale, offset float64, ok bool) {
	if vw <= 0.4 || ax2 <= ax1 {
		return 0, 0, false
	}
	scale = (ax2 - ax1) / (vw - 0.2)
	offset = ax1 - (vx0+0.1)*scale
	return scale, offset, true
}

// AnchorCells returns the Visio ShapeSheet LocPinX and Para.HorzAlign formulas
// corresponding to an SVG text-anchor value ("start", "middle", or "end").
func AnchorCells(anchor string) (locPinXFormula, horzAlignFormula string) {
	switch strings.ToLower(strings.TrimSpace(anchor)) {
	case "middle":
		return "Width*0.5", "1"
	case "end":
		return "Width", "2"
	default:
		return "0 in", "0"
	}
}

// MatchSVGTexts pairs ordered Visio text shape strings with SVG <text> anchors.
// When counts and whitespace-stripped text match, it maps 1-to-1 (exact=true);
// otherwise it performs monotonic forward matching by normalized text content so
// unmatched shapes are left untouched rather than shifted onto wrong coordinates.
func MatchSVGTexts(visioTexts []string, svgTexts []svgsafe.TextAnchor) (matchedIndices []int, exact bool) {
	matched := make([]int, len(visioTexts))
	for i := range matched {
		matched[i] = -1
	}
	if len(visioTexts) == 0 || len(svgTexts) == 0 {
		return matched, len(visioTexts) == len(svgTexts)
	}

	stripWS := func(s string) string {
		return strings.ReplaceAll(svgsafe.NormalizeSVGText(s), " ", "")
	}

	if len(visioTexts) == len(svgTexts) {
		allMatch := true
		for i := range visioTexts {
			if stripWS(visioTexts[i]) != stripWS(svgTexts[i].Text) {
				allMatch = false
				break
			}
		}
		if allMatch {
			for i := range matched {
				matched[i] = i
			}
			return matched, true
		}
	}

	cursor := 0
	for vi, vt := range visioTexts {
		normV := stripWS(vt)
		if normV == "" {
			continue
		}
		for si := cursor; si < len(svgTexts); si++ {
			if stripWS(svgTexts[si].Text) == normV {
				matched[vi] = si
				cursor = si + 1
				break
			}
		}
	}
	return matched, false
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

// AdjustPinXForWidth computes the updated PinX after changing a shape's Width
// from oldWidth to newWidth, accounting for both constant and formula-driven
// LocPinX (e.g., "Width*0.5" or "Width") so the anchored edge/center stays fixed.
func AdjustPinXForWidth(oldWidth, newWidth, oldPinX, oldLocPinX, newLocPinX float64, horzAlign int) float64 {
	oldLeft := oldPinX - oldLocPinX
	var shift float64
	switch horzAlign {
	case 0:
		shift = 0
	case 2:
		shift = oldWidth - newWidth
	default:
		shift = (oldWidth - newWidth) / 2
	}
	return oldLeft + shift + newLocPinX
}

// FitTextBox computes the tightened width and adjusted PinX for a pure-text shape
// while preserving left (0), center (1), or right (2) horizontal alignment
// assuming a static LocPinX.
// When grow is false (existing VSD input), text wider than its box is assumed to be
// intentionally wrapped and left untouched.
func FitTextBox(width, textWidth, pinX, locPinX float64, horzAlign int, grow bool) (newWidth, newPinX float64, changed bool) {
	if textWidth <= 0 || (!grow && textWidth > width*1.001) {
		return width, pinX, false
	}
	nw := textWidth * TextSlack
	return nw, AdjustPinXForWidth(width, nw, pinX, locPinX, locPinX, horzAlign), true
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
