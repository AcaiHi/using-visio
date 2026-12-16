package svgsafe

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type pt struct {
	x, y float64
}

type markerDef struct {
	id          string
	viewBox     [4]float64
	hasViewBox  bool
	preserveAR  string
	refX, refY  float64
	refXCenter  bool
	refYCenter  bool
	refXEnd     bool
	refYEnd     bool
	width       float64
	height      float64
	orient      string // "auto", "auto-start-reverse", or numeric degrees
	orientAngle float64
	orientFixed bool
	userSpace   bool // true if markerUnits="userSpaceOnUse"
	tri         [3]pt
	fill        string // empty means default #000000; "context-stroke" inherits host stroke
}

var (
	reURLRef     = regexp.MustCompile(`url\(\s*["']?#([^"')\s]+)["']?\s*\)`)
	reMarkerAttr = regexp.MustCompile(`\s+(marker-start|marker-end)\s*=\s*(?:"[^"]*"|'[^']*')`)
	reStyleAttr  = regexp.MustCompile(`(\s+style\s*=\s*)(?:"([^"]*)"|'([^']*)')`)
)

func expandTriangleMarkers(svg string) (string, []string, []string) {
	defs := parseTriangleMarkers(svg)
	if len(defs) == 0 {
		return svg, nil, nil
	}

	type inheritedStyle struct {
		stroke      string
		strokeWidth float64
		hasSW       bool
		opacity     string
	}
	type frame struct {
		name      string
		openStart int
		openEnd   int
		attrs     map[string]string
		styleMap  map[string]string
		inh       inheritedStyle
		inDefs    bool
	}
	type edit struct {
		start int
		end   int
		repl  string
	}

	dec := xml.NewDecoder(strings.NewReader(svg))
	dec.Strict = false

	var stack []frame
	var edits []edit
	expandedSet := make(map[string]bool)
	var expandedOrder []string
	var warnings []string

	for {
		prevOff := int(dec.InputOffset())
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("SVG XML parse stopped during marker expansion: %v", err))
			return svg, nil, warnings
		}
		curOff := int(dec.InputOffset())

		switch t := tok.(type) {
		case xml.StartElement:
			openStart := findTagStart(svg, prevOff, curOff)
			attrs := make(map[string]string, len(t.Attr))
			for _, a := range t.Attr {
				attrs[a.Name.Local] = a.Value
			}
			sMap := parseInlineStyle(attrs["style"])

			inh := inheritedStyle{stroke: "#000000", strokeWidth: 1.0}
			inDefs := strings.EqualFold(t.Name.Local, "defs") || strings.EqualFold(t.Name.Local, "marker")
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				inh = parent.inh
				if parent.inDefs {
					inDefs = true
				}
			}
			if v := attrOrStyle(attrs, sMap, "stroke"); v != "" && !strings.EqualFold(v, "inherit") {
				inh.stroke = v
			}
			if v := attrOrStyle(attrs, sMap, "stroke-width"); v != "" && !strings.EqualFold(v, "inherit") {
				if sw, ok := parseSVGLength(v); ok && sw > 0 {
					inh.strokeWidth = sw
					inh.hasSW = true
				}
			}
			if v := attrOrStyle(attrs, sMap, "opacity"); v != "" && !strings.EqualFold(v, "inherit") {
				inh.opacity = v
			}

			stack = append(stack, frame{
				name:      strings.ToLower(t.Name.Local),
				openStart: openStart,
				openEnd:   curOff,
				attrs:     attrs,
				styleMap:  sMap,
				inh:       inh,
				inDefs:    inDefs,
			})

		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if f.inDefs {
				continue
			}
			if f.name != "line" && f.name != "polyline" && f.name != "polygon" && f.name != "path" {
				continue
			}

			msID := extractMarkerID(attrOrStyle(f.attrs, f.styleMap, "marker-start"))
			meID := extractMarkerID(attrOrStyle(f.attrs, f.styleMap, "marker-end"))
			msDef, hasMS := defs[msID]
			meDef, hasME := defs[meID]
			if !hasMS && !hasME {
				continue
			}

			geom, ok := extractElementEnds(f.name, f.attrs)
			if !ok {
				continue
			}

			var polys strings.Builder
			stripMS := false
			stripME := false

			if hasMS && geom.hasStart {
				poly := buildArrowPolygon(msDef, geom.start, geom.startDir, true, f.inh.stroke, f.inh.strokeWidth, f.attrs["transform"], attrOrStyle(f.attrs, f.styleMap, "opacity"))
				polys.WriteString(poly)
				stripMS = true
				if !expandedSet[msID] {
					expandedSet[msID] = true
					expandedOrder = append(expandedOrder, msID)
				}
			}
			if hasME && geom.hasEnd {
				poly := buildArrowPolygon(meDef, geom.end, geom.endDir, false, f.inh.stroke, f.inh.strokeWidth, f.attrs["transform"], attrOrStyle(f.attrs, f.styleMap, "opacity"))
				polys.WriteString(poly)
				stripME = true
				if !expandedSet[meID] {
					expandedSet[meID] = true
					expandedOrder = append(expandedOrder, meID)
				}
			}

			if !stripMS && !stripME {
				continue
			}

			if f.openStart >= 0 && f.openEnd <= len(svg) && f.openStart < f.openEnd {
				openTag := svg[f.openStart:f.openEnd]
				updatedTag := stripMarkerAttrs(openTag, stripMS, stripME)
				if updatedTag != openTag {
					edits = append(edits, edit{start: f.openStart, end: f.openEnd, repl: updatedTag})
				}
			}
			edits = append(edits, edit{start: curOff, end: curOff, repl: polys.String()})
		}
	}

	if len(edits) == 0 {
		return svg, nil, warnings
	}

	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].start != edits[j].start {
			return edits[i].start < edits[j].start
		}
		return edits[i].end < edits[j].end
	})

	var out strings.Builder
	out.Grow(len(svg) + 256)
	cursor := 0
	for _, e := range edits {
		if e.start < cursor {
			continue
		}
		out.WriteString(svg[cursor:e.start])
		out.WriteString(e.repl)
		cursor = e.end
	}
	out.WriteString(svg[cursor:])
	return out.String(), expandedOrder, warnings
}

func parseTriangleMarkers(svg string) map[string]markerDef {
	dec := xml.NewDecoder(strings.NewReader(svg))
	dec.Strict = false

	defs := make(map[string]markerDef)
	var cur *markerDef
	var childCount int
	var childTag string
	var childAttrs map[string]string
	var invalid bool

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			if local == "marker" {
				attrs := attrMap(t.Attr)
				id := attrs["id"]
				if id == "" {
					continue
				}
				m := markerDef{
					id:         id,
					width:      3,
					height:     3,
					orient:     "0",
					preserveAR: strings.TrimSpace(attrs["preserveAspectRatio"]),
					fill:       attrOrStyle(attrs, parseInlineStyle(attrs["style"]), "fill"),
				}
				if vb, ok := parseViewBox(attrs["viewBox"]); ok {
					m.viewBox = vb
					m.hasViewBox = true
				}
				if v, ok := parseSVGLength(attrs["markerWidth"]); ok && v > 0 {
					m.width = v
				}
				if v, ok := parseSVGLength(attrs["markerHeight"]); ok && v > 0 {
					m.height = v
				}
				if strings.EqualFold(strings.TrimSpace(attrs["markerUnits"]), "userSpaceOnUse") {
					m.userSpace = true
				}
				parseMarkerRef(attrs["refX"], true, &m)
				parseMarkerRef(attrs["refY"], false, &m)

				orient := strings.TrimSpace(attrs["orient"])
				switch orient {
				case "", "0", "0deg":
					m.orient = "0"
					m.orientFixed = true
					m.orientAngle = 0
				case "auto", "auto-start-reverse":
					m.orient = orient
				default:
					if deg, ok := parseAngleDeg(orient); ok {
						m.orient = orient
						m.orientFixed = true
						m.orientAngle = deg * math.Pi / 180.0
					} else {
						m.orient = "auto"
					}
				}
				cur = &m
				childCount = 0
				childTag = ""
				childAttrs = nil
				invalid = false
			} else if cur != nil {
				if local == "g" || local == "title" || local == "desc" {
					continue
				}
				childCount++
				if childCount > 1 {
					invalid = true
					continue
				}
				childTag = local
				childAttrs = attrMap(t.Attr)
			}
		case xml.EndElement:
			local := strings.ToLower(t.Name.Local)
			if local == "marker" && cur != nil {
				if !invalid && childCount == 1 {
					if tri, fill, ok := extractMarkerTriangle(childTag, childAttrs, cur.fill); ok {
						cur.tri = tri
						cur.fill = fill
						defs[cur.id] = *cur
					}
				}
				cur = nil
			}
		}
	}
	return defs
}

func extractMarkerTriangle(tag string, attrs map[string]string, markerFill string) ([3]pt, string, bool) {
	var zero [3]pt
	if tag != "path" && tag != "polygon" {
		return zero, "", false
	}
	sMap := parseInlineStyle(attrs["style"])
	fill := attrOrStyle(attrs, sMap, "fill")
	if fill == "" {
		fill = markerFill
	}
	if strings.EqualFold(fill, "none") {
		return zero, "", false
	}
	if fill == "" {
		fill = "#000000"
	}

	var pts []pt
	if tag == "polygon" {
		pts = parsePoints(attrs["points"])
	} else {
		var ok bool
		pts, ok = parseTrianglePath(attrs["d"])
		if !ok {
			return zero, "", false
		}
	}
	if len(pts) == 4 && almostPt(pts[0], pts[3]) {
		pts = pts[:3]
	}
	if len(pts) != 3 {
		return zero, "", false
	}
	// Verify non-degenerate triangle area.
	area2 := math.Abs((pts[1].x-pts[0].x)*(pts[2].y-pts[0].y) - (pts[2].x-pts[0].x)*(pts[1].y-pts[0].y))
	if area2 < 1e-6 {
		return zero, "", false
	}
	return [3]pt{pts[0], pts[1], pts[2]}, fill, true
}

func parseTrianglePath(d string) ([]pt, bool) {
	toks := scanPathTokens(d)
	if len(toks) == 0 {
		return nil, false
	}
	var pts []pt
	var cur pt
	idx := 0
	cmd := byte(0)

	readNum := func() (float64, bool) {
		if idx >= len(toks) || toks[idx].isCmd {
			return 0, false
		}
		v := toks[idx].num
		idx++
		return v, true
	}

	for idx < len(toks) {
		if toks[idx].isCmd {
			cmd = toks[idx].cmd
			idx++
		}
		switch cmd {
		case 'M', 'm':
			x, ok1 := readNum()
			y, ok2 := readNum()
			if !ok1 || !ok2 {
				return nil, false
			}
			if cmd == 'm' {
				x += cur.x
				y += cur.y
				cmd = 'l'
			} else {
				cmd = 'L'
			}
			cur = pt{x, y}
			pts = append(pts, cur)
		case 'L', 'l':
			x, ok1 := readNum()
			y, ok2 := readNum()
			if !ok1 || !ok2 {
				return nil, false
			}
			if cmd == 'l' {
				x += cur.x
				y += cur.y
			}
			cur = pt{x, y}
			pts = append(pts, cur)
		case 'H', 'h':
			x, ok := readNum()
			if !ok {
				return nil, false
			}
			if cmd == 'h' {
				x += cur.x
			}
			cur = pt{x, cur.y}
			pts = append(pts, cur)
		case 'V', 'v':
			y, ok := readNum()
			if !ok {
				return nil, false
			}
			if cmd == 'v' {
				y += cur.y
			}
			cur = pt{cur.x, y}
			pts = append(pts, cur)
		case 'Z', 'z':
			// Close triangle.
		default:
			return nil, false
		}
		if len(pts) > 4 {
			return nil, false
		}
	}
	return pts, len(pts) >= 3
}

type elemEndpoints struct {
	hasStart bool
	start    pt
	startDir pt
	hasEnd   bool
	end      pt
	endDir   pt
}

func extractElementEnds(tag string, attrs map[string]string) (elemEndpoints, bool) {
	switch tag {
	case "line":
		x1, _ := parseSVGLength(attrs["x1"])
		y1, _ := parseSVGLength(attrs["y1"])
		x2, _ := parseSVGLength(attrs["x2"])
		y2, _ := parseSVGLength(attrs["y2"])
		dx, dy := x2-x1, y2-y1
		if math.Hypot(dx, dy) < 1e-9 {
			return elemEndpoints{}, false
		}
		return elemEndpoints{
			hasStart: true,
			start:    pt{x1, y1},
			startDir: pt{dx, dy},
			hasEnd:   true,
			end:      pt{x2, y2},
			endDir:   pt{dx, dy},
		}, true

	case "polyline", "polygon":
		pts := parsePoints(attrs["points"])
		if len(pts) < 2 {
			return elemEndpoints{}, false
		}
		if tag == "polygon" && !almostPt(pts[0], pts[len(pts)-1]) {
			pts = append(pts, pts[0])
		}
		var out elemEndpoints
		for i := 1; i < len(pts); i++ {
			dx, dy := pts[i].x-pts[0].x, pts[i].y-pts[0].y
			if math.Hypot(dx, dy) > 1e-9 {
				out.hasStart = true
				out.start = pts[0]
				out.startDir = pt{dx, dy}
				break
			}
		}
		last := pts[len(pts)-1]
		for i := len(pts) - 2; i >= 0; i-- {
			dx, dy := last.x-pts[i].x, last.y-pts[i].y
			if math.Hypot(dx, dy) > 1e-9 {
				out.hasEnd = true
				out.end = last
				out.endDir = pt{dx, dy}
				break
			}
		}
		return out, out.hasStart || out.hasEnd

	case "path":
		return extractPathEndpoints(attrs["d"])
	}
	return elemEndpoints{}, false
}

func extractPathEndpoints(d string) (elemEndpoints, bool) {
	toks := scanPathTokens(d)
	if len(toks) == 0 {
		return elemEndpoints{}, false
	}

	type seg struct {
		p0, p1 pt
		sDir   pt
		eDir   pt
	}

	var segs []seg
	var cur, subStart pt
	var lastCubicCtrl, lastQuadCtrl pt
	var prevCmd byte
	idx := 0
	cmd := byte(0)

	readNum := func() (float64, bool) {
		if idx >= len(toks) || toks[idx].isCmd {
			return 0, false
		}
		v := toks[idx].num
		idx++
		return v, true
	}

	for idx < len(toks) {
		if toks[idx].isCmd {
			cmd = toks[idx].cmd
			idx++
		}
		switch cmd {
		case 'M', 'm':
			x, ok1 := readNum()
			y, ok2 := readNum()
			if !ok1 || !ok2 {
				break
			}
			if cmd == 'm' {
				x += cur.x
				y += cur.y
				cmd = 'l'
			} else {
				cmd = 'L'
			}
			cur = pt{x, y}
			subStart = cur
			prevCmd = 'M'
		case 'L', 'l':
			x, ok1 := readNum()
			y, ok2 := readNum()
			if !ok1 || !ok2 {
				break
			}
			if cmd == 'l' {
				x += cur.x
				y += cur.y
			}
			p1 := pt{x, y}
			dir := pt{p1.x - cur.x, p1.y - cur.y}
			if math.Hypot(dir.x, dir.y) > 1e-9 {
				segs = append(segs, seg{p0: cur, p1: p1, sDir: dir, eDir: dir})
			}
			cur = p1
			prevCmd = cmd
		case 'H', 'h':
			x, ok := readNum()
			if !ok {
				break
			}
			if cmd == 'h' {
				x += cur.x
			}
			p1 := pt{x, cur.y}
			dir := pt{p1.x - cur.x, 0}
			if math.Abs(dir.x) > 1e-9 {
				segs = append(segs, seg{p0: cur, p1: p1, sDir: dir, eDir: dir})
			}
			cur = p1
			prevCmd = cmd
		case 'V', 'v':
			y, ok := readNum()
			if !ok {
				break
			}
			if cmd == 'v' {
				y += cur.y
			}
			p1 := pt{cur.x, y}
			dir := pt{0, p1.y - cur.y}
			if math.Abs(dir.y) > 1e-9 {
				segs = append(segs, seg{p0: cur, p1: p1, sDir: dir, eDir: dir})
			}
			cur = p1
			prevCmd = cmd
		case 'C', 'c':
			x1, ok1 := readNum()
			y1, ok2 := readNum()
			x2, ok3 := readNum()
			y2, ok4 := readNum()
			x, ok5 := readNum()
			y, ok6 := readNum()
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
				break
			}
			if cmd == 'c' {
				x1 += cur.x
				y1 += cur.y
				x2 += cur.x
				y2 += cur.y
				x += cur.x
				y += cur.y
			}
			p1 := pt{x, y}
			c1, c2 := pt{x1, y1}, pt{x2, y2}
			sDir := firstNonZeroDir(cur, c1, c2, p1)
			eDir := lastNonZeroDir(cur, c1, c2, p1)
			if math.Hypot(sDir.x, sDir.y) > 1e-9 || math.Hypot(eDir.x, eDir.y) > 1e-9 {
				segs = append(segs, seg{p0: cur, p1: p1, sDir: sDir, eDir: eDir})
			}
			lastCubicCtrl = c2
			cur = p1
			prevCmd = cmd
		case 'S', 's':
			x2, ok1 := readNum()
			y2, ok2 := readNum()
			x, ok3 := readNum()
			y, ok4 := readNum()
			if !ok1 || !ok2 || !ok3 || !ok4 {
				break
			}
			if cmd == 's' {
				x2 += cur.x
				y2 += cur.y
				x += cur.x
				y += cur.y
			}
			c1 := cur
			if prevCmd == 'C' || prevCmd == 'c' || prevCmd == 'S' || prevCmd == 's' {
				c1 = pt{2*cur.x - lastCubicCtrl.x, 2*cur.y - lastCubicCtrl.y}
			}
			c2, p1 := pt{x2, y2}, pt{x, y}
			sDir := firstNonZeroDir(cur, c1, c2, p1)
			eDir := lastNonZeroDir(cur, c1, c2, p1)
			if math.Hypot(sDir.x, sDir.y) > 1e-9 || math.Hypot(eDir.x, eDir.y) > 1e-9 {
				segs = append(segs, seg{p0: cur, p1: p1, sDir: sDir, eDir: eDir})
			}
			lastCubicCtrl = c2
			cur = p1
			prevCmd = cmd
		case 'Q', 'q':
			x1, ok1 := readNum()
			y1, ok2 := readNum()
			x, ok3 := readNum()
			y, ok4 := readNum()
			if !ok1 || !ok2 || !ok3 || !ok4 {
				break
			}
			if cmd == 'q' {
				x1 += cur.x
				y1 += cur.y
				x += cur.x
				y += cur.y
			}
			c1, p1 := pt{x1, y1}, pt{x, y}
			sDir := firstNonZeroDir(cur, c1, p1, p1)
			eDir := lastNonZeroDir(cur, c1, cur, p1)
			if math.Hypot(sDir.x, sDir.y) > 1e-9 || math.Hypot(eDir.x, eDir.y) > 1e-9 {
				segs = append(segs, seg{p0: cur, p1: p1, sDir: sDir, eDir: eDir})
			}
			lastQuadCtrl = c1
			cur = p1
			prevCmd = cmd
		case 'T', 't':
			x, ok1 := readNum()
			y, ok2 := readNum()
			if !ok1 || !ok2 {
				break
			}
			if cmd == 't' {
				x += cur.x
				y += cur.y
			}
			c1 := cur
			if prevCmd == 'Q' || prevCmd == 'q' || prevCmd == 'T' || prevCmd == 't' {
				c1 = pt{2*cur.x - lastQuadCtrl.x, 2*cur.y - lastQuadCtrl.y}
			}
			p1 := pt{x, y}
			sDir := firstNonZeroDir(cur, c1, p1, p1)
			eDir := lastNonZeroDir(cur, c1, cur, p1)
			if math.Hypot(sDir.x, sDir.y) > 1e-9 || math.Hypot(eDir.x, eDir.y) > 1e-9 {
				segs = append(segs, seg{p0: cur, p1: p1, sDir: sDir, eDir: eDir})
			}
			lastQuadCtrl = c1
			cur = p1
			prevCmd = cmd
		case 'A', 'a':
			rx, ok1 := readNum()
			ry, ok2 := readNum()
			xRot, ok3 := readNum()
			largeArc, ok4 := readNum()
			sweep, ok5 := readNum()
			x, ok6 := readNum()
			y, ok7 := readNum()
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 {
				break
			}
			if cmd == 'a' {
				x += cur.x
				y += cur.y
			}
			p1 := pt{x, y}
			if math.Hypot(p1.x-cur.x, p1.y-cur.y) > 1e-9 {
				sDir, eDir := arcEndTangents(cur, p1, rx, ry, xRot, largeArc != 0, sweep != 0)
				segs = append(segs, seg{p0: cur, p1: p1, sDir: sDir, eDir: eDir})
			}
			cur = p1
			prevCmd = cmd
		case 'Z', 'z':
			if math.Hypot(subStart.x-cur.x, subStart.y-cur.y) > 1e-9 {
				dir := pt{subStart.x - cur.x, subStart.y - cur.y}
				segs = append(segs, seg{p0: cur, p1: subStart, sDir: dir, eDir: dir})
			}
			cur = subStart
			prevCmd = cmd
		default:
			return elemEndpoints{}, false
		}
	}

	if len(segs) == 0 {
		return elemEndpoints{}, false
	}
	first := segs[0]
	last := segs[len(segs)-1]
	return elemEndpoints{
		hasStart: true,
		start:    first.p0,
		startDir: first.sDir,
		hasEnd:   true,
		end:      last.p1,
		endDir:   last.eDir,
	}, true
}

func firstNonZeroDir(p0, a, b, p1 pt) pt {
	for _, cand := range []pt{a, b, p1} {
		dx, dy := cand.x-p0.x, cand.y-p0.y
		if math.Hypot(dx, dy) > 1e-9 {
			return pt{dx, dy}
		}
	}
	return pt{}
}

func lastNonZeroDir(p0, c1, c2, p1 pt) pt {
	for _, cand := range []pt{c2, c1, p0} {
		dx, dy := p1.x-cand.x, p1.y-cand.y
		if math.Hypot(dx, dy) > 1e-9 {
			return pt{dx, dy}
		}
	}
	return pt{}
}

// arcEndTangents computes start and end tangents for an SVG elliptical arc
// per W3C SVG 1.1 Implementation Notes F.6.5-F.6.6, falling back to the chord
// if radii collapse.
func arcEndTangents(p0, p1 pt, rx, ry, xAxisRotDeg float64, largeArc, sweep bool) (pt, pt) {
	chord := pt{p1.x - p0.x, p1.y - p0.y}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx < 1e-9 || ry < 1e-9 {
		return chord, chord
	}
	phi := xAxisRotDeg * math.Pi / 180.0
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)
	dx2 := (p0.x - p1.x) / 2.0
	dy2 := (p0.y - p1.y) / 2.0
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2

	rxSq, rySq := rx*rx, ry*ry
	x1pSq, y1pSq := x1p*x1p, y1p*y1p
	lam := x1pSq/rxSq + y1pSq/rySq
	if lam > 1.0 {
		s := math.Sqrt(lam)
		rx *= s
		ry *= s
		rxSq = rx * rx
		rySq = ry * ry
	}
	num := rxSq*rySq - rxSq*y1pSq - rySq*x1pSq
	den := rxSq*y1pSq + rySq*x1pSq
	if den < 1e-12 {
		return chord, chord
	}
	rad := math.Max(0, num/den)
	coef := math.Sqrt(rad)
	if largeArc == sweep {
		coef = -coef
	}
	cxp := coef * (rx * y1p / ry)
	cyp := coef * (-ry * x1p / rx)

	t1 := math.Atan2((y1p-cyp)/ry, (x1p-cxp)/rx)
	t2 := math.Atan2((-y1p-cyp)/ry, (-x1p-cxp)/rx)
	sign := -1.0
	if sweep {
		sign = 1.0
	}

	deriv := func(theta float64) pt {
		txp := -rx * math.Sin(theta) * sign
		typ := ry * math.Cos(theta) * sign
		return pt{
			x: cosPhi*txp - sinPhi*typ,
			y: sinPhi*txp + cosPhi*typ,
		}
	}
	return deriv(t1), deriv(t2)
}

func buildArrowPolygon(m markerDef, anchor pt, dir pt, isStart bool, hostStroke string, hostSW float64, transform, opacity string) string {
	unitScale := 1.0
	if !m.userSpace {
		if hostSW > 0 {
			unitScale = hostSW
		}
	}

	sx, sy := 1.0, 1.0
	refX, refY := m.refX, m.refY
	if m.hasViewBox && m.viewBox[2] > 0 && m.viewBox[3] > 0 {
		vw, vh := m.viewBox[2], m.viewBox[3]
		rx := m.width / vw
		ry := m.height / vh
		if strings.EqualFold(m.preserveAR, "none") {
			sx, sy = rx, ry
		} else {
			u := math.Min(rx, ry)
			sx, sy = u, u
		}
		if m.refXCenter {
			refX = m.viewBox[0] + vw*0.5
		} else if m.refXEnd {
			refX = m.viewBox[0] + vw
		}
		if m.refYCenter {
			refY = m.viewBox[1] + vh*0.5
		} else if m.refYEnd {
			refY = m.viewBox[1] + vh
		}
	} else {
		if m.refXCenter {
			refX = m.width * 0.5
		} else if m.refXEnd {
			refX = m.width
		}
		if m.refYCenter {
			refY = m.height * 0.5
		} else if m.refYEnd {
			refY = m.height
		}
	}

	var theta float64
	if m.orientFixed {
		theta = m.orientAngle
	} else {
		theta = math.Atan2(dir.y, dir.x)
		if isStart && m.orient == "auto-start-reverse" {
			theta += math.Pi
		}
	}
	cosT, sinT := math.Cos(theta), math.Sin(theta)

	var pts [3]pt
	for i, p := range m.tri {
		ux := (p.x - refX) * sx * unitScale
		uy := (p.y - refY) * sy * unitScale
		pts[i] = pt{
			x: anchor.x + ux*cosT - uy*sinT,
			y: anchor.y + ux*sinT + uy*cosT,
		}
	}

	fill := m.fill
	if strings.EqualFold(fill, "context-stroke") || strings.EqualFold(fill, "currentColor") {
		fill = hostStroke
	}
	if fill == "" || strings.EqualFold(fill, "none") {
		fill = hostStroke
	}
	if fill == "" {
		fill = "#000000"
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<polygon points="%s,%s %s,%s %s,%s" fill="%s"`,
		fmtNum(pts[0].x), fmtNum(pts[0].y),
		fmtNum(pts[1].x), fmtNum(pts[1].y),
		fmtNum(pts[2].x), fmtNum(pts[2].y),
		escapeXMLAttr(fill))
	if transform != "" {
		fmt.Fprintf(&b, ` transform="%s"`, escapeXMLAttr(transform))
	}
	if opacity != "" {
		fmt.Fprintf(&b, ` opacity="%s"`, escapeXMLAttr(opacity))
	}
	b.WriteString(`/>`)
	return b.String()
}

func fmtNum(v float64) string {
	if math.Abs(v) < 1e-7 {
		v = 0
	}
	s := strconv.FormatFloat(v, 'f', 3, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

func escapeXMLAttr(s string) string {
	r := strings.NewReplacer(`&`, `&amp;`, `"`, `&quot;`, `<`, `&lt;`, `>`, `&gt;`)
	return r.Replace(s)
}

func stripMarkerAttrs(openTag string, stripStart, stripEnd bool) string {
	out := reMarkerAttr.ReplaceAllStringFunc(openTag, func(m string) string {
		low := strings.ToLower(m)
		if stripStart && strings.Contains(low, "marker-start") {
			return ""
		}
		if stripEnd && strings.Contains(low, "marker-end") {
			return ""
		}
		return m
	})
	out = reStyleAttr.ReplaceAllStringFunc(out, func(m string) string {
		g := reStyleAttr.FindStringSubmatch(m)
		if len(g) < 4 {
			return m
		}
		rawStyle := g[2]
		quote := `"`
		if rawStyle == "" && g[3] != "" {
			rawStyle = g[3]
			quote = `'`
		}
		parts := strings.Split(rawStyle, ";")
		var kept []string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			colon := strings.IndexByte(p, ':')
			if colon < 0 {
				kept = append(kept, p)
				continue
			}
			k := strings.ToLower(strings.TrimSpace(p[:colon]))
			if (stripStart && k == "marker-start") || (stripEnd && k == "marker-end") {
				continue
			}
			kept = append(kept, p)
		}
		if len(kept) == 0 {
			return ""
		}
		return g[1] + quote + strings.Join(kept, "; ") + quote
	})
	return out
}

func findTagStart(svg string, prevOff, endOff int) int {
	if prevOff < 0 {
		prevOff = 0
	}
	if endOff > len(svg) {
		endOff = len(svg)
	}
	if prevOff >= endOff {
		return prevOff
	}
	if idx := strings.IndexByte(svg[prevOff:endOff], '<'); idx >= 0 {
		return prevOff + idx
	}
	return prevOff
}

func attrMap(attrs []xml.Attr) map[string]string {
	m := make(map[string]string, len(attrs))
	for _, a := range attrs {
		m[a.Name.Local] = a.Value
	}
	return m
}

func parseInlineStyle(style string) map[string]string {
	if strings.TrimSpace(style) == "" {
		return nil
	}
	m := make(map[string]string)
	for _, part := range strings.Split(style, ";") {
		colon := strings.IndexByte(part, ':')
		if colon < 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(part[:colon]))
		v := strings.TrimSpace(part[colon+1:])
		if k != "" {
			m[k] = v
		}
	}
	return m
}

func attrOrStyle(attrs, styleMap map[string]string, key string) string {
	if styleMap != nil {
		if v, ok := styleMap[strings.ToLower(key)]; ok && v != "" {
			return v
		}
	}
	return strings.TrimSpace(attrs[key])
}

func extractMarkerID(val string) string {
	if val == "" {
		return ""
	}
	m := reURLRef.FindStringSubmatch(val)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func parseViewBox(raw string) ([4]float64, bool) {
	var vb [4]float64
	fields := strings.Fields(strings.ReplaceAll(strings.TrimSpace(raw), ",", " "))
	if len(fields) != 4 {
		return vb, false
	}
	for i := 0; i < 4; i++ {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return vb, false
		}
		vb[i] = v
	}
	if vb[2] <= 0 || vb[3] <= 0 {
		return vb, false
	}
	return vb, true
}

func parseSVGLength(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasSuffix(s, "%") {
		return 0, false
	}
	s = strings.TrimSuffix(s, "px")
	s = strings.TrimSpace(s)
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseAngleDeg(raw string) (float64, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasSuffix(s, "rad") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "rad"), 64)
		return v * 180.0 / math.Pi, err == nil
	}
	s = strings.TrimSuffix(s, "deg")
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v, err == nil
}

func parseMarkerRef(raw string, isX bool, m *markerDef) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "":
		return
	case "center":
		if isX {
			m.refXCenter = true
		} else {
			m.refYCenter = true
		}
	case "left", "top":
		if isX {
			m.refX = 0
		} else {
			m.refY = 0
		}
	case "right", "bottom":
		if isX {
			m.refXEnd = true
		} else {
			m.refYEnd = true
		}
	default:
		if v, ok := parseSVGLength(s); ok {
			if isX {
				m.refX = v
			} else {
				m.refY = v
			}
		}
	}
}

func parsePoints(raw string) []pt {
	fields := strings.Fields(strings.ReplaceAll(strings.TrimSpace(raw), ",", " "))
	var pts []pt
	for i := 0; i+1 < len(fields); i += 2 {
		x, err1 := strconv.ParseFloat(fields[i], 64)
		y, err2 := strconv.ParseFloat(fields[i+1], 64)
		if err1 != nil || err2 != nil {
			continue
		}
		pts = append(pts, pt{x, y})
	}
	return pts
}

func almostPt(a, b pt) bool {
	return math.Abs(a.x-b.x) < 1e-6 && math.Abs(a.y-b.y) < 1e-6
}

type pathTok struct {
	isCmd bool
	cmd   byte
	num   float64
}

func scanPathTokens(d string) []pathTok {
	var toks []pathTok
	i := 0
	n := len(d)
	for i < n {
		c := d[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ',' {
			i++
			continue
		}
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
			toks = append(toks, pathTok{isCmd: true, cmd: c})
			i++
			continue
		}
		start := i
		if c == '+' || c == '-' {
			i++
		}
		hasDot := false
		for i < n {
			ch := d[i]
			if ch >= '0' && ch <= '9' {
				i++
				continue
			}
			if ch == '.' && !hasDot {
				hasDot = true
				i++
				continue
			}
			if (ch == 'e' || ch == 'E') && i+1 < n {
				i++
				if i < n && (d[i] == '+' || d[i] == '-') {
					i++
				}
				continue
			}
			break
		}
		if i == start {
			i++
			continue
		}
		v, err := strconv.ParseFloat(d[start:i], 64)
		if err == nil {
			toks = append(toks, pathTok{num: v})
		}
	}
	return toks
}
