package svgsafe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsCJKFontNameAndExtractSVGFonts(t *testing.T) {
	cjkCases := []string{
		"微軟正黑體",
		"Microsoft JhengHei",
		"Microsoft JhengHei UI",
		"標楷體",
		"DFKai-SB",
		"PMingLiU",
		"Noto Sans TC",
		"PingFang TC",
		"SimSun",
	}
	for _, f := range cjkCases {
		if !IsCJKFontName(f) {
			t.Fatalf("IsCJKFontName(%q) = false, want true", f)
		}
	}
	for _, f := range []string{"Times New Roman", "Arial", "Consolas", "Helvetica", ""} {
		if IsCJKFontName(f) {
			t.Fatalf("IsCJKFontName(%q) = true, want false", f)
		}
	}

	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="200px" height="80px">
  <g style="font-family: 'Times New Roman', 'Microsoft JhengHei', sans-serif">
    <text x="10" y="20">Hello 中文</text>
  </g>
</svg>`
	latin, asian := ExtractSVGFonts(svg)
	if latin != "Times New Roman" || asian != "Microsoft JhengHei" {
		t.Fatalf("ExtractSVGFonts = (%q, %q), want (Times New Roman, Microsoft JhengHei)", latin, asian)
	}

	svgOnlyCJK := `<svg><text font-family="sans-serif, 微軟正黑體">測試</text></svg>`
	latin, asian = ExtractSVGFonts(svgOnlyCJK)
	if latin != "" || asian != "微軟正黑體" {
		t.Fatalf("ExtractSVGFonts CJK-only = (%q, %q), want (\"\", 微軟正黑體)", latin, asian)
	}

	if l, a := ExtractSVGFonts(""); l != "" || a != "" {
		t.Fatalf("empty SVG fonts = (%q, %q)", l, a)
	}
}

func TestExtractSVGTextAnchorsAndInjectCalibrationAnchors(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="420px" height="170px" viewBox="0 0 420 170">
  <defs><text x="99" y="99">IgnoreDefs</text></defs>
  <g text-anchor="middle" transform="translate(10, 5)">
    <text x="75" y="40">節點 <tspan font-style="italic">D</tspan><tspan dy="3">i</tspan></text>
    <text y="60"><tspan x="100">TSpanX</tspan></text>
    <text x="50" y="80" transform="rotate(45)">Rotated</text>
    <text x="30" y="100"><tspan x="30">Col1</tspan><tspan x="90">Col2</tspan></text>
  </g>
  <text x="300" y="120" style="text-anchor: end">RightLabel</text>
</svg>`

	vx0, vy0, vw, vh, ok, anchors := ExtractSVGTextAnchors(svg)
	if !ok || vx0 != 0 || vy0 != 0 || vw != 420 || vh != 170 {
		t.Fatalf("unexpected viewBox: (%v,%v,%v,%v) ok=%v", vx0, vy0, vw, vh, ok)
	}
	if len(anchors) != 5 {
		t.Fatalf("expected 5 non-defs text anchors, got %d: %+v", len(anchors), anchors)
	}

	if anchors[0].Text != "節點 Di" || anchors[0].X != 85 || anchors[0].Anchor != "middle" || anchors[0].Skip {
		t.Fatalf("anchor[0] mismatch: %+v", anchors[0])
	}
	if anchors[1].Text != "TSpanX" || anchors[1].X != 110 || anchors[1].Anchor != "middle" || anchors[1].Skip {
		t.Fatalf("anchor[1] mismatch: %+v", anchors[1])
	}
	if !anchors[2].Skip {
		t.Fatalf("rotated text should be marked Skip=true: %+v", anchors[2])
	}
	if !anchors[3].Skip {
		t.Fatalf("multi-x tspan text should be marked Skip=true: %+v", anchors[3])
	}
	if anchors[4].Text != "RightLabel" || anchors[4].X != 300 || anchors[4].Anchor != "end" || anchors[4].Skip {
		t.Fatalf("anchor[4] mismatch: %+v", anchors[4])
	}

	injected, injOK := InjectCalibrationAnchors(svg, vx0, vy0, vw, vh)
	if !injOK {
		t.Fatal("expected InjectCalibrationAnchors ok=true")
	}
	if !strings.Contains(injected, `x="0.05" y="0.05" width="0.1" height="0.1"`) ||
		!strings.Contains(injected, `x="419.85" y="169.85" width="0.1" height="0.1"`) {
		t.Fatalf("missing injected corner anchors:\n%s", injected)
	}
	if !strings.HasSuffix(strings.TrimSpace(injected), "</svg>") {
		t.Fatalf("anchors must be injected inside root <svg> before </svg>:\n%s", injected)
	}

	// Missing or tiny viewBox should gracefully reject calibration.
	if _, _, _, _, okNoVB, _ := ExtractSVGTextAnchors(`<svg width="100px" height="100px"><text x="10">A</text></svg>`); okNoVB {
		t.Fatal("expected ok=false without viewBox")
	}
	if _, injTiny := InjectCalibrationAnchors(`<svg></svg>`, 0, 0, 0.2, 0.2); injTiny {
		t.Fatal("expected false for tiny viewBox")
	}
}

func TestExtractFromPublicCJKFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "cjk-mixed-arrows.svg"))
	if err != nil {
		t.Fatalf("read cjk-mixed-arrows.svg: %v", err)
	}
	latin, asian := ExtractSVGFonts(string(raw))
	if latin != "Times New Roman" || asian != "Microsoft JhengHei" {
		t.Fatalf("fixture fonts = (%q, %q)", latin, asian)
	}
	_, _, vw, vh, ok, anchors := ExtractSVGTextAnchors(string(raw))
	if !ok || vw != 420 || vh != 170 || len(anchors) != 4 {
		t.Fatalf("unexpected fixture anchors: ok=%v vw=%v vh=%v anchors=%+v", ok, vw, vh, anchors)
	}
	if anchors[0].Anchor != "middle" || anchors[0].X != 85 {
		t.Fatalf("unexpected first anchor: %+v", anchors[0])
	}
}
