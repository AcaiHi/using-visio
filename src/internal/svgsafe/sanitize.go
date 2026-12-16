// Package svgsafe rewrites SVG 2 constructs that trigger Visio SVG Import
// failures or page-dimension blowups into Visio-compatible SVG 1.1 markup,
// expands basic triangular <marker> arrowheads into explicit <polygon> shapes,
// and extracts font/text-anchor metadata for Visio COM post-processing.
package svgsafe

import (
	"regexp"
	"strings"
)

var (
	reMarkerTag     = regexp.MustCompile(`(?s)<marker\b([^>]*?)>(.*?)</marker>`)
	reOrientAutoRev = regexp.MustCompile(`\borient\s*=\s*["']auto-start-reverse["']`)
	reAttrID        = regexp.MustCompile(`\bid\s*=\s*["']([^"']+)["']`)
	reAttrRefX      = regexp.MustCompile(`\brefX\s*=\s*["']([^"']+)["']`)
	reAttrRefY      = regexp.MustCompile(`\brefY\s*=\s*["']([^"']+)["']`)
	reSVGRoot       = regexp.MustCompile(`(?s)<svg\b[^>]*>`)
	reSizePct       = regexp.MustCompile(`\s(width|height)\s*=\s*["'][^"']*%["']`)
	reViewBox       = regexp.MustCompile(`\bviewBox\s*=\s*["']\s*([-+]?[\d.]+)[\s,]+([-+]?[\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)\s*["']`)
	reForeignObject = regexp.MustCompile(`(?i)<foreignObject\b`)
)

// Options controls optional transformations during SVG sanitization.
type Options struct {
	// ExpandMarkers expands basic filled triangular <marker> arrowheads referenced
	// by marker-start/marker-end on <line>, <polyline>, <polygon>, and <path>
	// elements into explicit <polygon> elements so Visio never flips or drops
	// arrowheads during SVG import.
	ExpandMarkers bool
}

// Result describes the output and diagnostics of a Visio SVG sanitization pass.
type Result struct {
	SVG              string   `json:"-"`
	Changed          bool     `json:"changed"`
	RewrittenMarkers []string `json:"rewritten_markers,omitempty"`
	ExpandedMarkers  []string `json:"expanded_markers,omitempty"`
	FixedPercentSize bool     `json:"fixed_percent_size"`
	Warnings         []string `json:"warnings,omitempty"`
}

// Sanitize rewrites SVG constructs known to fail or misbehave in Visio Import:
//  1. <marker orient="auto-start-reverse"> causes Visio to abort Import with
//     COMError "Cancel"; rewrite to orient="auto" and add a 180-degree rotated
//     "<id>__rev" clone for marker-start references.
//  2. Percentage root width/height (e.g. width="100%") inflates the Visio page
//     to dozens of inches; replace with explicit viewBox pixel dimensions.
//  3. Emit a warning when <foreignObject> is present because Visio drops HTML
//     foreignObject text during SVG import.
func Sanitize(svg string) Result {
	return SanitizeWithOptions(svg, Options{})
}

// SanitizeWithOptions runs SVG sanitization with the specified options.
func SanitizeWithOptions(svg string, opts Options) Result {
	res := Result{SVG: svg}
	if svg == "" {
		return res
	}

	out := svg
	if opts.ExpandMarkers {
		expandedSVG, expandedIDs, warnings := expandTriangleMarkers(out)
		res.Warnings = append(res.Warnings, warnings...)
		if len(expandedIDs) > 0 {
			out = expandedSVG
			res.ExpandedMarkers = expandedIDs
			res.Changed = true
		}
	}

	var revIDs []string
	if strings.Contains(out, "auto-start-reverse") {
		out = reMarkerTag.ReplaceAllStringFunc(out, func(match string) string {
			g := reMarkerTag.FindStringSubmatch(match)
			if len(g) < 3 {
				return match
			}
			attrs := g[1]
			inner := g[2]
			if !reOrientAutoRev.MatchString(attrs) {
				return match
			}
			newAttrs := reOrientAutoRev.ReplaceAllString(attrs, `orient="auto"`)
			res.Changed = true
			idMatch := reAttrID.FindStringSubmatch(newAttrs)
			if idMatch == nil {
				return `<marker` + newAttrs + `>` + inner + `</marker>`
			}
			id := idMatch[1]
			q := regexp.QuoteMeta(id)
			reStartRef := regexp.MustCompile(`marker-start\s*[:=]\s*["']?\s*url\(\s*["']?#` + q + `["']?\s*\)`)
			if !reStartRef.MatchString(out) {
				// Marker is no longer referenced via marker-start (e.g., already expanded);
				// strip auto-start-reverse cleanly without adding an unused __rev clone.
				return `<marker` + newAttrs + `>` + inner + `</marker>`
			}
			rx, ry := "0", "0"
			if v := reAttrRefX.FindStringSubmatch(newAttrs); v != nil {
				rx = v[1]
			}
			if v := reAttrRefY.FindStringSubmatch(newAttrs); v != nil {
				ry = v[1]
			}
			revIDs = append(revIDs, id)
			revAttrs := replaceFirst(reAttrID, newAttrs, `id="`+id+`__rev"`)
			return `<marker` + newAttrs + `>` + inner + `</marker><marker` + revAttrs + `><g transform="rotate(180 ` + rx + ` ` + ry + `)">` + inner + `</g></marker>`
		})
	}

	if len(revIDs) > 0 {
		res.RewrittenMarkers = revIDs
		for _, id := range revIDs {
			q := regexp.QuoteMeta(id)
			reStart := regexp.MustCompile(`(marker-start\s*[:=]\s*["']?\s*url\(\s*["']?#)` + q + `(["']?\s*\))`)
			out = reStart.ReplaceAllString(out, `${1}`+id+`__rev${2}`)
		}
	}

	if root := reSVGRoot.FindString(out); root != "" && reSizePct.MatchString(root) {
		if vb := reViewBox.FindStringSubmatch(root); vb != nil {
			nr := reSizePct.ReplaceAllString(root, "")
			nr = strings.Replace(nr, "<svg", `<svg width="`+vb[3]+`px" height="`+vb[4]+`px"`, 1)
			out = strings.Replace(out, root, nr, 1)
			res.Changed = true
			res.FixedPercentSize = true
		} else {
			res.Warnings = append(res.Warnings, "SVG root has percentage width/height without a viewBox; Visio page size may be inflated")
		}
	}

	if reForeignObject.MatchString(out) {
		res.Warnings = append(res.Warnings, "SVG contains <foreignObject>; Visio SVG import may drop its text (prefer native <text>)")
	}

	res.SVG = out
	return res
}

func replaceFirst(re *regexp.Regexp, src, repl string) string {
	loc := re.FindStringIndex(src)
	if loc == nil {
		return src
	}
	return src[:loc[0]] + repl + src[loc[1]:]
}
