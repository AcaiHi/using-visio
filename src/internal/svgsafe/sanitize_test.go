package svgsafe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeEmptyAndCleanSVG(t *testing.T) {
	if res := Sanitize(""); res.Changed || res.SVG != "" || len(res.Warnings) != 0 {
		t.Fatalf("unexpected empty result: %+v", res)
	}

	clean := `<svg xmlns="http://www.w3.org/2000/svg" width="320px" height="180px" viewBox="0 0 320 180"><rect width="100" height="50"/><text x="10" y="20">Hello</text></svg>`
	res := Sanitize(clean)
	if res.Changed || res.FixedPercentSize || len(res.RewrittenMarkers) != 0 || len(res.Warnings) != 0 {
		t.Fatalf("expected unchanged clean SVG, got %+v", res)
	}
	if res.SVG != clean {
		t.Fatalf("clean SVG was mutated")
	}
}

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
	if !strings.Contains(res.SVG, `id="arr__rev"`) {
		t.Fatalf("missing reversed marker clone:\n%s", res.SVG)
	}
	if !strings.Contains(res.SVG, `transform="rotate(180 5 5)"`) {
		t.Fatalf("missing rotate(180 5 5) wrapper:\n%s", res.SVG)
	}
	if !strings.Contains(res.SVG, `marker-start="url(#arr__rev)"`) {
		t.Fatalf("marker-start was not rewritten to #arr__rev:\n%s", res.SVG)
	}
	if !strings.Contains(res.SVG, `marker-end="url(#arr)"`) {
		t.Fatalf("marker-end should remain #arr:\n%s", res.SVG)
	}
	if !strings.Contains(res.SVG, `width="400px" height="200px"`) {
		t.Fatalf("percentage dimensions were not replaced with viewBox px:\n%s", res.SVG)
	}

	// Verify idempotency on second pass.
	second := Sanitize(res.SVG)
	if second.Changed {
		t.Fatalf("second pass should be idempotent, got Changed=true")
	}
	if second.SVG != res.SVG {
		t.Fatalf("second pass altered sanitized SVG")
	}
}

func TestSanitizeMarkerEdgeCases(t *testing.T) {
	t.Run("CSS style marker-start, single quotes, regex-special id, missing refX/refY", func(t *testing.T) {
		in := `<svg width="200px" height="100px">
  <defs>
    <marker id='arr.1+2' orient='auto-start-reverse'><path d="M0 0 L6 3 L0 6 Z"/></marker>
    <marker orient="auto-start-reverse"><circle r="3"/></marker>
  </defs>
  <path d="M10 10 L90 10" style="stroke:#000; marker-start: url('#arr.1+2'); marker-end: url('#arr.1+2')"/>
</svg>`
		res := Sanitize(in)
		if !res.Changed {
			t.Fatal("expected Changed=true")
		}
		if strings.Contains(res.SVG, "auto-start-reverse") {
			t.Fatalf("auto-start-reverse still present:\n%s", res.SVG)
		}
		if len(res.RewrittenMarkers) != 1 || res.RewrittenMarkers[0] != "arr.1+2" {
			t.Fatalf("unexpected RewrittenMarkers: %v", res.RewrittenMarkers)
		}
		if !strings.Contains(res.SVG, `transform="rotate(180 0 0)"`) {
			t.Fatalf("expected default rotate(180 0 0) when refX/refY absent:\n%s", res.SVG)
		}
		if !strings.Contains(res.SVG, `marker-start: url('#arr.1+2__rev')`) {
			t.Fatalf("CSS marker-start was not rewritten:\n%s", res.SVG)
		}
		if !strings.Contains(res.SVG, `marker-end: url('#arr.1+2')`) {
			t.Fatalf("CSS marker-end should remain unchanged:\n%s", res.SVG)
		}
	})

	t.Run("multiple distinct markers", func(t *testing.T) {
		in := `<svg width="300px" height="100px"><defs>
  <marker id="m1" refX="4.5" refY="2.5" orient="auto-start-reverse"><path d="M0 0 L4 2 L0 4 Z"/></marker>
  <marker id="m2" refX="8" refY="4" orient="auto-start-reverse"><path d="M0 0 L8 4 L0 8 Z"/></marker>
</defs>
<line marker-start="url(#m1)" marker-end="url(#m2)"/>
<line marker-start="url(#m2)" marker-end="url(#m1)"/>
</svg>`
		res := Sanitize(in)
		if len(res.RewrittenMarkers) != 2 {
			t.Fatalf("expected 2 rewritten markers, got %v", res.RewrittenMarkers)
		}
		if !strings.Contains(res.SVG, `rotate(180 4.5 2.5)`) || !strings.Contains(res.SVG, `rotate(180 8 4)`) {
			t.Fatalf("expected both rotated clones:\n%s", res.SVG)
		}
		if !strings.Contains(res.SVG, `marker-start="url(#m1__rev)"`) || !strings.Contains(res.SVG, `marker-start="url(#m2__rev)"`) {
			t.Fatalf("expected both marker-start references rewritten:\n%s", res.SVG)
		}
	})
}

func TestSanitizePercentageViewBoxEdgeCases(t *testing.T) {
	t.Run("comma-separated negative origin decimal viewBox", func(t *testing.T) {
		in := `<svg width="100%" viewBox="-10.5, -20, 640.5, 360.25"><rect/></svg>`
		res := Sanitize(in)
		if !res.Changed || !res.FixedPercentSize {
			t.Fatalf("expected FixedPercentSize=true, got %+v", res)
		}
		if !strings.Contains(res.SVG, `width="640.5px" height="360.25px"`) {
			t.Fatalf("unexpected rewritten root:\n%s", res.SVG)
		}
	})

	t.Run("percentage root without viewBox emits warning", func(t *testing.T) {
		in := `<svg width="100%" height="80%"><rect width="50" height="50"/></svg>`
		res := Sanitize(in)
		if res.FixedPercentSize {
			t.Fatalf("should not mark FixedPercentSize without viewBox")
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "viewBox") {
			t.Fatalf("expected viewBox warning, got %v", res.Warnings)
		}
	})
}

func TestSanitizeForeignObjectWarning(t *testing.T) {
	in := `<svg width="100px" height="100px"><ForeignObject width="80" height="40"><div>hi</div></ForeignObject></svg>`
	res := Sanitize(in)
	if res.Changed {
		t.Fatalf("foreignObject warning should not mutate SVG")
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "foreignObject") {
		t.Fatalf("expected foreignObject warning, got %v", res.Warnings)
	}
}

func TestSanitizePublicFixtures(t *testing.T) {
	fixturesDir := filepath.Join("..", "..", "..", "examples")

	t.Run("bidirectional-arrows.svg", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(fixturesDir, "bidirectional-arrows.svg"))
		if err != nil {
			t.Fatalf("read fixture: %v", err)
		}
		res := Sanitize(string(raw))
		if !res.Changed || !res.FixedPercentSize || len(res.RewrittenMarkers) != 1 {
			t.Fatalf("expected marker and percent-size fixes, got %+v", res)
		}
		if !strings.Contains(res.SVG, `width="420px" height="140px"`) {
			t.Fatalf("expected 420x140 px dimensions")
		}
		if !strings.Contains(res.SVG, `marker-start="url(#bi-arrow__rev)"`) {
			t.Fatalf("expected bi-arrow__rev marker-start")
		}
	})

	t.Run("input-output-text.svg", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(fixturesDir, "input-output-text.svg"))
		if err != nil {
			t.Fatalf("read fixture: %v", err)
		}
		res := Sanitize(string(raw))
		if res.Changed || len(res.Warnings) != 0 {
			t.Fatalf("expected clean fixture, got %+v", res)
		}
	})

	t.Run("foreign-object-warning.svg", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join(fixturesDir, "foreign-object-warning.svg"))
		if err != nil {
			t.Fatalf("read fixture: %v", err)
		}
		res := Sanitize(string(raw))
		if len(res.Warnings) != 1 {
			t.Fatalf("expected 1 warning, got %v", res.Warnings)
		}
	})
}
