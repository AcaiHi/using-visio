package svgsafe

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// TextAnchor records the normalized text content, SVG x-anchor coordinate,
// and horizontal alignment mode extracted from an SVG <text> element.
type TextAnchor struct {
	Text   string  `json:"text"`
	X      float64 `json:"x"`
	Anchor string  `json:"anchor"` // "start", "middle", or "end"
	HasX   bool    `json:"has_x"`
	Skip   bool    `json:"skip"`
}

var (
	reTransformCall = regexp.MustCompile(`([a-zA-Z]+)\s*\(([^)]*)\)`)
	reCloseSVG      = regexp.MustCompile(`(?i)</svg\s*>`)
)

var genericCSSFontFamilies = map[string]bool{
	"sans-serif":    true,
	"serif":         true,
	"monospace":     true,
	"cursive":       true,
	"fantasy":       true,
	"system-ui":     true,
	"ui-sans-serif": true,
	"ui-serif":      true,
	"ui-monospace":  true,
	"ui-rounded":    true,
	"emoji":         true,
	"math":          true,
}

var knownCJKFontPrefixes = []string{
	"microsoft jhenghei",
	"microsoft yahei",
	"dfkai-sb",
	"pmingliu",
	"mingliu",
	"simsun",
	"nsimsun",
	"simhei",
	"kaiti",
	"fangsong",
	"noto sans tc",
	"noto sans sc",
	"noto sans hk",
	"noto sans jp",
	"noto sans kr",
	"noto sans cjk",
	"noto serif tc",
	"noto serif sc",
	"noto serif hk",
	"noto serif jp",
	"noto serif kr",
	"noto serif cjk",
	"source han",
	"pingfang",
	"heiti",
	"songti",
	"stsong",
	"stkaiti",
	"stxihei",
	"meiryo",
	"yu gothic",
	"yu mincho",
	"ms gothic",
	"ms pgothic",
	"ms mincho",
	"ms pmincho",
	"malgun gothic",
	"batang",
	"gulim",
	"dotum",
	"cwtex",
	"taipei sans",
}

// IsCJKFontName reports whether a font family name refers to an East Asian / CJK font.
func IsCJKFontName(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return false
	}
	for _, r := range trimmed {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Bopomofo) {
			return true
		}
	}
	low := strings.ToLower(trimmed)
	for _, p := range knownCJKFontPrefixes {
		if low == p || strings.HasPrefix(low, p+" ") || strings.HasPrefix(low, p+"-") {
			return true
		}
	}
	return false
}

// ExtractSVGFonts walks the SVG markup and returns the first non-generic Latin
// font family and the first CJK font family declared in font-family attributes
// or inline CSS styles.
func ExtractSVGFonts(svg string) (latin, asian string) {
	if strings.TrimSpace(svg) == "" {
		return "", ""
	}
	dec := xml.NewDecoder(strings.NewReader(svg))
	dec.Strict = false

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		attrs := attrMap(se.Attr)
		ff := attrOrStyle(attrs, parseInlineStyle(attrs["style"]), "font-family")
		if ff == "" {
			continue
		}
		for _, part := range strings.Split(ff, ",") {
			name := strings.TrimSpace(part)
			name = strings.Trim(name, `"'`)
			name = strings.TrimSpace(name)
			if name == "" || genericCSSFontFamilies[strings.ToLower(name)] {
				continue
			}
			if IsCJKFontName(name) {
				if asian == "" {
					asian = name
				}
			} else if latin == "" {
				latin = name
			}
		}
		if latin != "" && asian != "" {
			break
		}
	}
	return latin, asian
}

// NormalizeSVGText collapses runs of whitespace and strips invisible spacing
// helpers (\u200a, \u2028) for resilient SVG-to-Visio text matching.
func NormalizeSVGText(s string) string {
	s = strings.NewReplacer("\u200a", "", "\u2028", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// ExtractSVGTextAnchors extracts the root viewBox and ordered non-empty <text>
// anchor metadata (x coordinate and text-anchor alignment) while respecting
// inherited <g> text-anchor and translate(dx, dy) transforms.
func ExtractSVGTextAnchors(svg string) (vx0, vy0, vw, vh float64, ok bool, anchors []TextAnchor) {
	root := reSVGRoot.FindString(svg)
	if root == "" {
		return 0, 0, 0, 0, false, nil
	}
	vbMatch := reViewBox.FindStringSubmatch(root)
	if vbMatch == nil {
		return 0, 0, 0, 0, false, nil
	}
	var err error
	vx0, err = strconv.ParseFloat(vbMatch[1], 64)
	if err != nil {
		return 0, 0, 0, 0, false, nil
	}
	vy0, err = strconv.ParseFloat(vbMatch[2], 64)
	if err != nil {
		return 0, 0, 0, 0, false, nil
	}
	vw, err = strconv.ParseFloat(vbMatch[3], 64)
	if err != nil {
		return 0, 0, 0, 0, false, nil
	}
	vh, err = strconv.ParseFloat(vbMatch[4], 64)
	if err != nil {
		return 0, 0, 0, 0, false, nil
	}
	if vw <= 0.4 || vh <= 0.4 {
		return 0, 0, 0, 0, false, nil
	}

	type ctxFrame struct {
		tag        string
		anchor     string
		tx         float64
		complexXfm bool
		skipTree   bool
	}
	type activeText struct {
		anchor     string
		hasX       bool
		x          float64
		tx         float64
		complexXfm bool
		tspanDiffX bool
		buf        strings.Builder
	}

	dec := xml.NewDecoder(strings.NewReader(svg))
	dec.Strict = false

	var stack []ctxFrame
	var curText *activeText

	for {
		tok, err := dec.Token()
		if err == io.EOF || err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			attrs := attrMap(t.Attr)
			sMap := parseInlineStyle(attrs["style"])

			parentAnchor := "start"
			var parentTX float64
			var parentComplex, parentSkip bool
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				parentAnchor = top.anchor
				parentTX = top.tx
				parentComplex = top.complexXfm
				parentSkip = top.skipTree
			}

			anc := parentAnchor
			if v := attrOrStyle(attrs, sMap, "text-anchor"); v != "" {
				vLow := strings.ToLower(v)
				if vLow == "start" || vLow == "middle" || vLow == "end" {
					anc = vLow
				}
			}

			dx, complexHere := parseTranslateX(attrs["transform"])
			skipTree := parentSkip || local == "defs" || local == "marker" || local == "clippath" || local == "mask" || local == "pattern" || local == "symbol"

			stack = append(stack, ctxFrame{
				tag:        local,
				anchor:     anc,
				tx:         parentTX + dx,
				complexXfm: parentComplex || complexHere,
				skipTree:   skipTree,
			})

			if !skipTree && local == "text" {
				at := &activeText{
					anchor:     anc,
					tx:         parentTX + dx,
					complexXfm: parentComplex || complexHere,
				}
				if xv, okX := parseFirstCoord(attrs["x"]); okX {
					at.hasX = true
					at.x = xv
				}
				curText = at
			} else if !skipTree && local == "tspan" && curText != nil {
				if xv, okX := parseFirstCoord(attrs["x"]); okX {
					if !curText.hasX {
						curText.hasX = true
						curText.x = xv
					} else if math.Abs(xv-curText.x) > 1e-4 {
						curText.tspanDiffX = true
					}
				}
			}

		case xml.CharData:
			if curText != nil {
				curText.buf.Write(t)
			}

		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if f.tag == "text" && curText != nil {
				norm := NormalizeSVGText(curText.buf.String())
				if norm != "" {
					anchors = append(anchors, TextAnchor{
						Text:   norm,
						X:      curText.x + curText.tx,
						Anchor: curText.anchor,
						HasX:   curText.hasX,
						Skip:   curText.complexXfm || curText.tspanDiffX || !curText.hasX,
					})
				}
				curText = nil
			}
		}
	}

	return vx0, vy0, vw, vh, true, anchors
}

// InjectCalibrationAnchors appends two microscopic stroke-only corner <rect>
// elements inside the root <svg> right before </svg> so Visio COM can measure
// the exact linear SVG-to-page X scale and offset without altering diagram bounds.
func InjectCalibrationAnchors(svg string, vx0, vy0, vw, vh float64) (string, bool) {
	if vw <= 0.4 || vh <= 0.4 {
		return svg, false
	}
	locs := reCloseSVG.FindAllStringIndex(svg, -1)
	if len(locs) == 0 {
		return svg, false
	}
	last := locs[len(locs)-1]
	r1 := fmt.Sprintf(`<rect x="%s" y="%s" width="0.1" height="0.1" fill="none" stroke="#FFFFFF" stroke-width="0.05"/>`,
		fmtNum(vx0+0.05), fmtNum(vy0+0.05))
	r2 := fmt.Sprintf(`<rect x="%s" y="%s" width="0.1" height="0.1" fill="none" stroke="#FFFFFF" stroke-width="0.05"/>`,
		fmtNum(vx0+vw-0.15), fmtNum(vy0+vh-0.15))
	return svg[:last[0]] + r1 + r2 + svg[last[0]:], true
}

func parseTranslateX(transform string) (dx float64, hasComplex bool) {
	t := strings.TrimSpace(transform)
	if t == "" {
		return 0, false
	}
	matches := reTransformCall.FindAllStringSubmatch(t, -1)
	if len(matches) == 0 {
		return 0, true
	}
	for _, m := range matches {
		fn := strings.ToLower(strings.TrimSpace(m[1]))
		if fn != "translate" {
			return 0, true
		}
		fields := strings.Fields(strings.ReplaceAll(strings.TrimSpace(m[2]), ",", " "))
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			return 0, true
		}
		dx += v
	}
	return dx, false
}

func parseFirstCoord(raw string) (float64, bool) {
	fields := strings.Fields(strings.ReplaceAll(strings.TrimSpace(raw), ",", " "))
	if len(fields) == 0 {
		return 0, false
	}
	return parseSVGLength(fields[0])
}
