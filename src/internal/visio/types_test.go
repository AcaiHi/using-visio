package visio

import (
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AcaiHi/using-visio/internal/svgsafe"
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

func TestFitTextBoxAndAdjustPinXForFormulaLocPinX(t *testing.T) {
	// Left-aligned (0): left edge stays anchored.
	nw, pinX, changed := FitTextBox(4.0, 2.0, 3.0, 2.0, 0, false)
	if !changed || !almostEqual(nw, 2.0*TextSlack) || !almostEqual(pinX, 3.0) {
		t.Fatalf("left-aligned: nw=%v pinX=%v changed=%v", nw, pinX, changed)
	}

	// Center-aligned (1) with static LocPinX: center stays anchored.
	nw, pinX, changed = FitTextBox(4.0, 2.0, 3.0, 2.0, 1, true)
	wantShift := (4.0 - 2.0*TextSlack) / 2.0
	if !changed || !almostEqual(nw, 2.0*TextSlack) || !almostEqual(pinX, 1.0+wantShift+2.0) {
		t.Fatalf("center-aligned: nw=%v pinX=%v changed=%v", nw, pinX, changed)
	}

	// Center-aligned (1) with formula LocPinX="Width*0.5" (oldLocPinX=0.5, newLocPinX=0.8):
	// PinX must stay exactly at 5.0 when expanding from width=1.0 to 1.6.
	adjPin := AdjustPinXForWidth(1.0, 1.6, 5.0, 0.5, 0.8, 1)
	if !almostEqual(adjPin, 5.0) {
		t.Fatalf("formula LocPinX=Width*0.5 shifted center: got %v, want 5.0", adjPin)
	}

	// Right-aligned (2) with formula LocPinX="Width" (oldLocPinX=1.0, newLocPinX=1.6):
	// PinX (right edge) must stay exactly at 5.5.
	adjRight := AdjustPinXForWidth(1.0, 1.6, 5.5, 1.0, 1.6, 2)
	if !almostEqual(adjRight, 5.5) {
		t.Fatalf("formula LocPinX=Width shifted right edge: got %v, want 5.5", adjRight)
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

func TestResolveFontID(t *testing.T) {
	twFonts := map[string]int32{
		"Times New Roman": 4,
		"微軟正黑體":           19,
		"標楷體":             22,
	}

	name, id, ok := ResolveFontID(twFonts, "times new roman")
	if !ok || name != "Times New Roman" || id != 4 {
		t.Fatalf("case-insensitive lookup failed: (%q, %d, %v)", name, id, ok)
	}

	// English SVG font name resolves to localized Traditional Chinese Visio font name.
	name, id, ok = ResolveFontID(twFonts, "Microsoft JhengHei")
	if !ok || name != "微軟正黑體" || id != 19 {
		t.Fatalf("JhengHei alias lookup failed: (%q, %d, %v)", name, id, ok)
	}

	// Reverse localized lookup resolves back to English font name.
	enFonts := map[string]int32{"Microsoft JhengHei": 7}
	name, id, ok = ResolveFontID(enFonts, "微軟正黑體")
	if !ok || name != "Microsoft JhengHei" || id != 7 {
		t.Fatalf("reverse JhengHei alias lookup failed: (%q, %d, %v)", name, id, ok)
	}

	if _, _, ok := ResolveFontID(twFonts, "NonExistentFont"); ok {
		t.Fatal("expected ok=false for missing font")
	}
	if _, _, ok := ResolveFontID(nil, "Times New Roman"); ok {
		t.Fatal("expected ok=false for empty font map")
	}
}

func TestCalibrationHelpersAndMatchSVGTexts(t *testing.T) {
	pageAx1 := AnchorToPageX(0.001, 4.10, 2.10)
	pageAx2 := AnchorToPageX(4.199, 4.10, 2.10)
	scale, off, ok := ComputeCalibrationScale(pageAx1, pageAx2, 0, 420)
	if !ok || math.Abs(scale-0.01) > 1e-6 || math.Abs(off-2.0) > 1e-6 {
		t.Fatalf("ComputeCalibrationScale with AnchorToPageX = (%v, %v, %v)", scale, off, ok)
	}
	if _, _, ok := ComputeCalibrationScale(5.0, 1.0, 0, 420); ok {
		t.Fatal("expected ok=false when ax2 <= ax1")
	}
	if _, _, ok := ComputeCalibrationScale(1.0, 2.0, 0, 0.3); ok {
		t.Fatal("expected ok=false when vw <= 0.4")
	}

	loc, align := AnchorCells("middle")
	if loc != "Width*0.5" || align != "1" {
		t.Fatalf("middle AnchorCells = (%q, %q)", loc, align)
	}
	loc, align = AnchorCells("end")
	if loc != "Width" || align != "2" {
		t.Fatalf("end AnchorCells = (%q, %q)", loc, align)
	}
	loc, align = AnchorCells("start")
	if loc != "0 in" || align != "0" {
		t.Fatalf("start AnchorCells = (%q, %q)", loc, align)
	}

	svgTexts := []svgsafe.TextAnchor{
		{Text: "First", X: 10},
		{Text: "Second", X: 20},
		{Text: "Third", X: 30},
	}
	idx, exact := MatchSVGTexts([]string{"First", "Second", "Third"}, svgTexts)
	if !exact || len(idx) != 3 || idx[0] != 0 || idx[1] != 1 || idx[2] != 2 {
		t.Fatalf("exact match failed: idx=%v exact=%v", idx, exact)
	}

	// Equal-length mismatch: partial monotonic matching leaves mismatched shape untouched (-1).
	idx, exact = MatchSVGTexts([]string{"First", "ExtraSplit", "Third"}, svgTexts)
	if exact || idx[0] != 0 || idx[1] != -1 || idx[2] != 2 {
		t.Fatalf("equal-length partial match failed: idx=%v exact=%v", idx, exact)
	}

	// Unequal-length mismatch + whitespace difference from <tspan>.
	idx, exact = MatchSVGTexts([]string{"First", "Inserted", "Sec ond", "Third"}, svgTexts)
	if exact || idx[0] != 0 || idx[1] != -1 || idx[2] != 1 || idx[3] != 2 {
		t.Fatalf("unequal-length partial match failed: idx=%v exact=%v", idx, exact)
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
