package svgsafe

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExpandTriangleMarkersLinePolylinePath(t *testing.T) {
	in := `<svg xmlns="http://www.w3.org/2000/svg" width="400px" height="200px" viewBox="0 0 400 200">
  <defs>
    <marker id="ar" markerWidth="8" markerHeight="7" refX="7" refY="3.5" orient="auto" markerUnits="userSpaceOnUse">
      <path d="M0,0 L8,3.5 L0,7 Z" fill="#1E293B"/>
    </marker>
    <marker id="ctx" viewBox="0 0 10 10" refX="5" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
      <polygon points="0,0 10,5 0,10" fill="context-stroke"/>
    </marker>
  </defs>
  <line x1="20" y1="40" x2="120" y2="40" stroke="#1E293B" stroke-width="2" marker-end="url(#ar)"/>
  <polyline points="20,90 80,90 80,140" fill="none" stroke="#059669" stroke-width="2" style="marker-start: url('#ctx'); marker-end: url('#ctx')"/>
  <path d="M 180 40 C 220 40, 220 120, 260 120" fill="none" stroke="#dc2626" stroke-width="1.5" marker-end="url(#ar)"/>
  <g transform="translate(10, 20)" stroke="#334155" stroke-width="1.5">
    <path d="M 0 0 H 60 V 30" fill="none" marker-end="url(#ar)"/>
  </g>
</svg>`

	res := SanitizeWithOptions(in, Options{ExpandMarkers: true})
	if !res.Changed {
		t.Fatal("expected Changed=true")
	}
	if len(res.ExpandedMarkers) != 2 {
		t.Fatalf("expected 2 expanded marker ids, got %v", res.ExpandedMarkers)
	}
	if len(res.RewrittenMarkers) != 0 {
		t.Fatalf("expected no __rev rewrite once all marker-start uses were expanded, got %v", res.RewrittenMarkers)
	}
	if strings.Contains(res.SVG, "auto-start-reverse") {
		t.Fatalf("auto-start-reverse should be normalized in defs:\n%s", res.SVG)
	}
	if strings.Contains(res.SVG, `marker-end="url(#ar)"`) || strings.Contains(res.SVG, `marker-start:`) {
		t.Fatalf("expanded marker attributes/styles should be stripped:\n%s", res.SVG)
	}
	if count := strings.Count(res.SVG, "<polygon "); count != 6 {
		t.Fatalf("expected 6 <polygon> elements (5 expanded + 1 inside defs marker), got %d:\n%s", count, res.SVG)
	}
	if !strings.Contains(res.SVG, `fill="#059669"`) {
		t.Fatalf("context-stroke should inherit host stroke #059669:\n%s", res.SVG)
	}
	if !strings.Contains(res.SVG, `points="113,36.5 121,40 113,43.5"`) {
		t.Fatalf("unexpected exact horizontal marker-end polygon coordinates:\n%s", res.SVG)
	}
	// Verify valid XML output.
	dec := xml.NewDecoder(strings.NewReader(res.SVG))
	for {
		if _, err := dec.Token(); err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("expanded SVG is not valid XML: %v\n%s", err, res.SVG)
		}
	}
	// Verify idempotency.
	second := SanitizeWithOptions(res.SVG, Options{ExpandMarkers: true})
	if second.Changed {
		t.Fatalf("second pass should be idempotent:\n%s", second.SVG)
	}
}

func TestExpandMarkersSkipsNonTriangleAndPreservesMixedMarkers(t *testing.T) {
	in := `<svg xmlns="http://www.w3.org/2000/svg" width="200px" height="100px">
  <defs>
    <marker id="open" viewBox="0 0 10 10" refX="5" refY="5" orient="auto">
      <path d="M0,0 L10,5 L0,10" fill="none" stroke="#111"/>
    </marker>
    <marker id="dot" viewBox="0 0 10 10" refX="5" refY="5" orient="auto-start-reverse">
      <circle cx="5" cy="5" r="4" fill="#111"/>
    </marker>
    <marker id="tri" markerWidth="6" markerHeight="6" refX="6" refY="3" orient="90deg" markerUnits="userSpaceOnUse">
      <path d="M 0 0 L 6 3 L 0 6 z" fill="#2563eb"/>
    </marker>
  </defs>
  <line x1="10" y1="20" x2="100" y2="20" marker-start="url(#dot)" marker-end="url(#open)"/>
  <path d="M 10 60 Q 50 30 90 60" marker-end="url(#tri)" transform="translate(5,0)" opacity="0.8"/>
</svg>`

	res := SanitizeWithOptions(in, Options{ExpandMarkers: true})
	if len(res.ExpandedMarkers) != 1 || res.ExpandedMarkers[0] != "tri" {
		t.Fatalf("only tri should be expanded, got %v", res.ExpandedMarkers)
	}
	if len(res.RewrittenMarkers) != 1 || res.RewrittenMarkers[0] != "dot" {
		t.Fatalf("unexpanded auto-start-reverse dot marker should fall back to __rev, got %v", res.RewrittenMarkers)
	}
	if !strings.Contains(res.SVG, `marker-end="url(#open)"`) {
		t.Fatalf("open fill=none chevron marker should stay untouched:\n%s", res.SVG)
	}
	if !strings.Contains(res.SVG, `marker-start="url(#dot__rev)"`) {
		t.Fatalf("dot marker-start should rewrite to __rev:\n%s", res.SVG)
	}
	if !strings.Contains(res.SVG, `transform="translate(5,0)"`) || !strings.Contains(res.SVG, `opacity="0.8"`) {
		t.Fatalf("polygon should carry host element transform and opacity:\n%s", res.SVG)
	}
}

func TestExpandMarkersEllipticalArcAndComplexPaths(t *testing.T) {
	in := `<svg xmlns="http://www.w3.org/2000/svg" width="240px" height="160px">
  <defs>
    <marker id="ar" markerWidth="6" markerHeight="6" refX="6" refY="3" orient="auto" markerUnits="userSpaceOnUse">
      <path d="M0,0 L6,3 L0,6 Z" fill="#000"/>
    </marker>
  </defs>
  <path d="M 20 80 A 40 40 0 0 1 100 80" fill="none" stroke="#000" marker-end="url(#ar)"/>
  <path d="M 20 120 Q 60 90 100 120 T 180 120" fill="none" stroke="#000" marker-end="url(#ar)"/>
  <path d="M 10 10 C 30 10 40 40 60 40 S 90 10 110 10 Z" fill="none" stroke="#000" marker-end="url(#ar)"/>
</svg>`

	res := SanitizeWithOptions(in, Options{ExpandMarkers: true})
	if len(res.ExpandedMarkers) != 1 {
		t.Fatalf("expected expanded marker, got %+v", res)
	}
	if count := strings.Count(res.SVG, "<polygon "); count != 3 {
		t.Fatalf("expected 3 expanded polygons, got %d:\n%s", count, res.SVG)
	}
}

func TestExpandMarkersOnPublicCJKFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "cjk-mixed-arrows.svg"))
	if err != nil {
		t.Fatalf("read cjk-mixed-arrows.svg: %v", err)
	}
	res := SanitizeWithOptions(string(raw), Options{ExpandMarkers: true})
	if !res.Changed || len(res.ExpandedMarkers) != 1 || res.ExpandedMarkers[0] != "flow-arrow" {
		t.Fatalf("unexpected fixture expansion result: %+v", res)
	}
	if strings.Contains(res.SVG, `marker-end="url(#flow-arrow)"`) {
		t.Fatalf("marker-end references should be replaced with polygons")
	}
	if count := strings.Count(res.SVG, "<polygon "); count != 2 {
		t.Fatalf("expected 2 arrow polygons (line + cubic curve), got %d", count)
	}
}
