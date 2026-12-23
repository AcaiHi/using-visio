package visio

import (
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFlattenText(t *testing.T) {
	got := FlattenText("第一行\r\n第二行\n第三行\u2028第四行\r第五行")
	want := "第一行 第二行 第三行 第四行 第五行"
	if got != want {
		t.Fatalf("FlattenText = %q, want %q", got, want)
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := TruncateRunes("hello", 0); got != "" {
		t.Fatalf("expected empty string for maxRunes=0, got %q", got)
	}
	if got := TruncateRunes("短文字", 10); got != "短文字" {
		t.Fatalf("unexpected short result: %q", got)
	}
	long := "這是一段超過十個中文字元的測試文字內容"
	got := TruncateRunes(long, 10)
	if len([]rune(got)) != 10 {
		t.Fatalf("expected 10 runes, got %d (%q)", len([]rune(got)), got)
	}
	if strings.ContainsRune(got, '\ufffd') {
		t.Fatalf("truncated string contains invalid UTF-8 replacement rune: %q", got)
	}
}

func TestValidateExtensions(t *testing.T) {
	for _, p := range []string{"a.svg", "B.VSD", "c.Vsdx"} {
		if _, err := ValidateInputExt(p); err != nil {
			t.Fatalf("ValidateInputExt(%q) unexpected error: %v", p, err)
		}
	}
	for _, p := range []string{"a.png", "a.pdf", "noext"} {
		if _, err := ValidateInputExt(p); err == nil {
			t.Fatalf("ValidateInputExt(%q) expected error", p)
		}
	}

	for _, p := range []string{"out.vsd", "OUT.VSDX"} {
		if _, err := ValidateOutputExt(p); err != nil {
			t.Fatalf("ValidateOutputExt(%q) unexpected error: %v", p, err)
		}
	}
	for _, p := range []string{"out.svg", "out.png"} {
		if _, err := ValidateOutputExt(p); err == nil {
			t.Fatalf("ValidateOutputExt(%q) expected error", p)
		}
	}
}

func TestResolveOutputPath(t *testing.T) {
	dir := t.TempDir()

	svgIn := filepath.Join(dir, "flow.svg")
	out, err := ResolveOutputPath(svgIn, "")
	if err != nil {
		t.Fatalf("ResolveOutputPath svg default: %v", err)
	}
	if filepath.Base(out) != "flow.vsd" {
		t.Fatalf("got %q, want flow.vsd", out)
	}

	vsdxIn := filepath.Join(dir, "arch.vsdx")
	out, err = ResolveOutputPath(vsdxIn, "")
	if err != nil {
		t.Fatalf("ResolveOutputPath vsdx default: %v", err)
	}
	if filepath.Base(out) != "arch-tight.vsd" {
		t.Fatalf("got %q, want arch-tight.vsd", out)
	}

	explicit := filepath.Join(dir, "custom.vsdx")
	out, err = ResolveOutputPath(svgIn, explicit)
	if err != nil || filepath.Base(out) != "custom.vsdx" {
		t.Fatalf("explicit output failed: out=%q err=%v", out, err)
	}

	if _, err := ResolveOutputPath(vsdxIn, vsdxIn); err == nil {
		t.Fatalf("expected error when output overwrites input")
	}
	if _, err := ResolveOutputPath(svgIn, filepath.Join(dir, "bad.png")); err == nil {
		t.Fatalf("expected error for invalid output extension")
	}
	if _, err := ResolveOutputPath(filepath.Join(dir, "bad.txt"), ""); err == nil {
		t.Fatalf("expected error for invalid input extension")
	}
}

func TestSelectForegroundPage(t *testing.T) {
	pages := []PageSummary{
		{Name: "Overview", Background: false},
		{Name: "FrameBG", Background: true},
		{Name: "Core Pipeline", Background: false},
		{Name: "Deployment", Background: false},
	}

	got, err := SelectForegroundPage(pages, 2)
	if err != nil || got != "Core Pipeline" {
		t.Fatalf("page 2: got=%q err=%v, want Core Pipeline", got, err)
	}
	got, err = SelectForegroundPage(pages, 3)
	if err != nil || got != "Deployment" {
		t.Fatalf("page 3: got=%q err=%v, want Deployment", got, err)
	}
	if _, err := SelectForegroundPage(pages, 0); err == nil {
		t.Fatal("expected error for page 0")
	}
	if _, err := SelectForegroundPage(pages, 4); err == nil {
		t.Fatal("expected error for page 4 (only 3 foreground pages)")
	}
}

func TestPlanPageDeletions(t *testing.T) {
	pages := []PageSummary{
		{Name: "Overview", Background: false},
		{Name: "FrameBG", Background: true},
		{Name: "Core Pipeline", Background: false},
		{Name: "Deployment", Background: false},
		{Name: "ExtraBG", Background: true},
	}
	got := PlanPageDeletions(pages, "Core Pipeline")
	want := []string{"Overview", "Deployment", "FrameBG", "ExtraBG"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("PlanPageDeletions = %v, want %v", got, want)
	}
}

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func TestFitTextBox(t *testing.T) {
	// Left-aligned (0): left edge stays anchored.
	nw, pinX, changed := FitTextBox(4.0, 2.0, 3.0, 2.0, 0, false)
	if !changed || !almostEqual(nw, 2.0*TextSlack) || !almostEqual(pinX, 3.0) {
		t.Fatalf("left-aligned: nw=%v pinX=%v changed=%v", nw, pinX, changed)
	}

	// Center-aligned (1): center stays anchored.
	nw, pinX, changed = FitTextBox(4.0, 2.0, 3.0, 2.0, 1, true)
	wantShift := (4.0 - 2.0*TextSlack) / 2.0
	if !changed || !almostEqual(nw, 2.0*TextSlack) || !almostEqual(pinX, 1.0+wantShift+2.0) {
		t.Fatalf("center-aligned: nw=%v pinX=%v changed=%v", nw, pinX, changed)
	}

	// Right-aligned (2): right edge stays anchored.
	nw, pinX, changed = FitTextBox(4.0, 2.0, 3.0, 2.0, 2, true)
	if !changed || !almostEqual(pinX, 1.0+(4.0-2.0*TextSlack)+2.0) {
		t.Fatalf("right-aligned: nw=%v pinX=%v changed=%v", nw, pinX, changed)
	}

	// Existing VSD (grow=false): intentionally wrapped text (tw > w) is untouched.
	_, _, changed = FitTextBox(2.0, 3.5, 3.0, 1.0, 0, false)
	if changed {
		t.Fatal("grow=false should preserve intentionally wrapped text")
	}

	// SVG (grow=true): text wider than box is still expanded to tw * TextSlack.
	nw, _, changed = FitTextBox(2.0, 3.5, 3.0, 1.0, 0, true)
	if !changed || nw != 3.5*TextSlack {
		t.Fatalf("grow=true should expand box: nw=%v changed=%v", nw, changed)
	}

	// Zero/negative textWidth is ignored.
	_, _, changed = FitTextBox(2.0, 0, 1.0, 1.0, 0, true)
	if changed {
		t.Fatal("zero textWidth should not change box")
	}
}

func TestReanchorPinXWithProportionalLocPinX(t *testing.T) {
	// Visio SVG import sets LocPinX formula = Width*0.5.
	// Suppose oldWidth=4.0, oldPinX=5.0, oldLocPinX=2.0 (box spans [3.0, 7.0], center=5.0).
	// After shrinking Width to nw=2.0, Visio updates LocPinX to newLocPinX=1.0.
	oldW, oldPinX, oldLoc := 4.0, 5.0, 2.0
	nw, changed := FitTextBoxWidth(oldW, 2.0/TextSlack, true)
	if !changed || !almostEqual(nw, 2.0) {
		t.Fatalf("FitTextBoxWidth: nw=%v changed=%v", nw, changed)
	}
	newLoc := nw * 0.5 // 1.0

	// Center-aligned (1): box must span [4.0, 6.0], so PinX stays 5.0!
	gotCenter := ReanchorPinX(oldW, nw, oldPinX, oldLoc, newLoc, 1)
	if !almostEqual(gotCenter, 5.0) {
		t.Fatalf("center-aligned proportional LocPinX: got PinX=%v, want 5.0", gotCenter)
	}

	// Left-aligned (0): left edge stays at 3.0 -> box [3.0, 5.0], so PinX = 3.0 + 1.0 = 4.0.
	gotLeft := ReanchorPinX(oldW, nw, oldPinX, oldLoc, newLoc, 0)
	if !almostEqual(gotLeft, 4.0) {
		t.Fatalf("left-aligned proportional LocPinX: got PinX=%v, want 4.0", gotLeft)
	}

	// Right-aligned (2): right edge stays at 7.0 -> box [5.0, 7.0], so PinX = 5.0 + 1.0 = 6.0.
	gotRight := ReanchorPinX(oldW, nw, oldPinX, oldLoc, newLoc, 2)
	if !almostEqual(gotRight, 6.0) {
		t.Fatalf("right-aligned proportional LocPinX: got PinX=%v, want 6.0", gotRight)
	}
}

func TestReanchorPinXEdgeCases(t *testing.T) {
	// 1. Expanding width (grow=true) with LocPinX = Width*0.5: old [4.0, 6.0] -> newW=4.0.
	oldW, oldPinX, oldLoc := 2.0, 5.0, 1.0
	nw, changed := FitTextBoxWidth(oldW, 4.0/TextSlack, true)
	if !changed || !almostEqual(nw, 4.0) {
		t.Fatalf("grow FitTextBoxWidth: nw=%v changed=%v", nw, changed)
	}
	newLoc := nw * 0.5 // 2.0
	if got := ReanchorPinX(oldW, nw, oldPinX, oldLoc, newLoc, 1); !almostEqual(got, 5.0) {
		t.Fatalf("grow center: got %v, want 5.0", got)
	}
	if got := ReanchorPinX(oldW, nw, oldPinX, oldLoc, newLoc, 0); !almostEqual(got, 6.0) {
		t.Fatalf("grow left: got %v, want 6.0", got)
	}
	if got := ReanchorPinX(oldW, nw, oldPinX, oldLoc, newLoc, 2); !almostEqual(got, 4.0) {
		t.Fatalf("grow right: got %v, want 4.0", got)
	}

	// 2. Right-edge formula LocPinX = Width: box [3.0, 7.0] -> shrink to 2.0.
	// Right-aligned keeps right edge at 7.0 so PinX stays 7.0.
	if got := ReanchorPinX(4.0, 2.0, 7.0, 4.0, 2.0, 2); !almostEqual(got, 7.0) {
		t.Fatalf("LocPinX=Width right-aligned: got %v, want 7.0", got)
	}
	// Center-aligned keeps center at 5.0 so right edge (PinX) becomes 6.0.
	if got := ReanchorPinX(4.0, 2.0, 7.0, 4.0, 2.0, 1); !almostEqual(got, 6.0) {
		t.Fatalf("LocPinX=Width center-aligned: got %v, want 6.0", got)
	}
	// Left-aligned keeps left edge at 3.0 so right edge (PinX) becomes 5.0.
	if got := ReanchorPinX(4.0, 2.0, 7.0, 4.0, 2.0, 0); !almostEqual(got, 5.0) {
		t.Fatalf("LocPinX=Width left-aligned: got %v, want 5.0", got)
	}

	// 3. Static constant LocPinX must match legacy FitTextBox across all alignments.
	for _, align := range []int{0, 1, 2} {
		wFit, pFit, ok := FitTextBox(4.0, 2.0/TextSlack, 5.0, 1.5, align, true)
		if !ok {
			t.Fatalf("FitTextBox unexpectedly unchanged for align=%d", align)
		}
		pRe := ReanchorPinX(4.0, wFit, 5.0, 1.5, 1.5, align)
		if !almostEqual(pFit, pRe) {
			t.Fatalf("static LocPinX mismatch align=%d: FitTextBox=%v ReanchorPinX=%v", align, pFit, pRe)
		}
	}
}

func TestNonWindowsStubs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("non-Windows stub test")
	}
	if _, err := Convert(ConvertOptions{InputPath: "a.svg"}); err != ErrUnsupportedPlatform {
		t.Fatalf("Convert = %v, want ErrUnsupportedPlatform", err)
	}
	if _, err := Inspect("a.vsd", false); err != ErrUnsupportedPlatform {
		t.Fatalf("Inspect = %v, want ErrUnsupportedPlatform", err)
	}
	if _, err := LaunchVersion(); err != ErrUnsupportedPlatform {
		t.Fatalf("LaunchVersion = %v, want ErrUnsupportedPlatform", err)
	}
}
