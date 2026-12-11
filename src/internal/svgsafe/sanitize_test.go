package svgsafe

import (
	"strings"
	"testing"
)

func TestSanitizeAutoStartReverseAndPercentSize(t *testing.T) {
	in := `<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 400 200">
  <defs>
    <marker id="arr" viewBox="0 0 10 10" refX="5" refY="5" orient="auto-start-reverse">
      <path d="M 0 0 L 10 5 L 0 10 z"/>
    </marker>
  </defs>
  <line x1="20" y1="100" x2="380" y2="100" marker-start="url(#arr)" marker-end="url(#arr)"/>
</svg>`

	res := Sanitize(in)
	if !res.Changed {
		t.Fatal("expected Changed=true")
	}
	if !res.FixedPercentSize {
		t.Fatal("expected FixedPercentSize=true")
	}
	if len(res.RewrittenMarkers) != 1 || res.RewrittenMarkers[0] != "arr" {
		t.Fatalf("unexpected RewrittenMarkers: %v", res.RewrittenMarkers)
	}
	if strings.Contains(res.SVG, "auto-start-reverse") {
		t.Fatalf("output still contains auto-start-reverse:\n%s", res.SVG)
	}
	if !strings.Contains(res.SVG, `marker-start="url(#arr__rev)"`) {
		t.Fatalf("marker-start was not rewritten to #arr__rev:\n%s", res.SVG)
	}
	if !strings.Contains(res.SVG, `width="400px" height="200px"`) {
		t.Fatalf("percentage dimensions were not replaced with viewBox px:\n%s", res.SVG)
	}
}
