// Package svgsafe rewrites SVG 2 constructs that trigger Visio SVG Import
// failures or page-dimension blowups into Visio-compatible SVG 1.1 markup.
package svgsafe

import (
	"regexp"
	"strings"
)

var (
	reMarkerRev     = regexp.MustCompile(`(?s)<marker\b([^>]*?)orient\s*=\s*["']auto-start-reverse["']([^>]*)>(.*?)</marker>`)
	reAttrID        = regexp.MustCompile(`\bid\s*=\s*["']([^"']+)["']`)
	reAttrRefX      = regexp.MustCompile(`\brefX\s*=\s*["']([^"']+)["']`)
	reAttrRefY      = regexp.MustCompile(`\brefY\s*=\s*["']([^"']+)["']`)
	reSVGRoot       = regexp.MustCompile(`(?s)<svg\b[^>]*>`)
	reSizePct       = regexp.MustCompile(`\s(width|height)\s*=\s*["'][^"']*%["']`)
	reViewBox       = regexp.MustCompile(`\bviewBox\s*=\s*["']\s*[-\d.]+[\s,]+[-\d.]+[\s,]+([\d.]+)[\s,]+([\d.]+)\s*["']`)
	reForeignObject = regexp.MustCompile(`(?i)<foreignObject\b`)
)

// Result describes the output and diagnostics of a Visio SVG sanitization pass.
type Result struct {
	SVG              string   `json:"-"`
	Changed          bool     `json:"changed"`
	RewrittenMarkers []string `json:"rewritten_markers,omitempty"`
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
	res := Result{SVG: svg}
	if svg == "" {
		return res
	}

	var revIDs []string
	out := reMarkerRev.ReplaceAllStringFunc(svg, func(match string) string {
		g := reMarkerRev.FindStringSubmatch(match)
		if len(g) < 4 {
			return match
		}
		attrs := g[1] + `orient="auto"` + g[2]
		inner := g[3]
		idMatch := reAttrID.FindStringSubmatch(attrs)
		res.Changed = true
		if idMatch == nil {
			return `<marker` + attrs + `>` + inner + `</marker>`
		}
		id := idMatch[1]
		rx, ry := "0", "0"
		if v := reAttrRefX.FindStringSubmatch(attrs); v != nil {
			rx = v[1]
		}
		if v := reAttrRefY.FindStringSubmatch(attrs); v != nil {
			ry = v[1]
		}
		revIDs = append(revIDs, id)
		revAttrs := replaceFirst(reAttrID, attrs, `id="`+id+`__rev"`)
		return `<marker` + attrs + `>` + inner + `</marker><marker` + revAttrs + `><g transform="rotate(180 ` + rx + ` ` + ry + `)">` + inner + `</g></marker>`
	})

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
			nr = strings.Replace(nr, "<svg", `<svg width="`+vb[1]+`px" height="`+vb[2]+`px"`, 1)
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
