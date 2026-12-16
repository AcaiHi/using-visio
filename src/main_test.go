package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AcaiHi/using-visio/internal/visio"
)

func TestCLIHelpVersionAndUnknownCommand(t *testing.T) {
	var out, errBuf bytes.Buffer

	if code := run(nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "Usage:") {
		t.Fatalf("no-args: code=%d out=%q", code, out.String())
	}

	out.Reset()
	if code := run([]string{"--help"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "sanitize-svg") {
		t.Fatalf("--help: code=%d out=%q", code, out.String())
	}

	out.Reset()
	if code := run([]string{"--version"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "visio-cli ") {
		t.Fatalf("--version: code=%d out=%q", code, out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"bogus"}, &out, &errBuf); code != 2 || !strings.Contains(errBuf.String(), "unknown command") {
		t.Fatalf("unknown command: code=%d err=%q", code, errBuf.String())
	}
}

func TestReorderArgs(t *testing.T) {
	got := reorderArgs([]string{"in.svg", "out.vsd", "--page", "2", "--json"}, map[string]bool{"page": true})
	want := []string{"--page", "2", "--json", "in.svg", "out.vsd"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("reorderArgs = %v, want %v", got, want)
	}

	gotDash := reorderArgs([]string{"--json", "--", "-literal.svg"}, nil)
	wantDash := []string{"--json", "-literal.svg"}
	if strings.Join(gotDash, "|") != strings.Join(wantDash, "|") {
		t.Fatalf("reorderArgs(--) = %v, want %v", gotDash, wantDash)
	}
}

func TestCLISanitizeSVGModes(t *testing.T) {
	dir := t.TempDir()
	dirtySVG := filepath.Join(dir, "dirty.svg")
	cleanSVG := filepath.Join(dir, "clean.svg")
	outSVG := filepath.Join(dir, "fixed.svg")

	dirtyContent := `<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 300 120"><defs><marker id="a" refX="4" refY="4" orient="auto-start-reverse"><path d="M0 0 L8 4 L0 8 z"/></marker></defs><line marker-start="url(#a)" marker-end="url(#a)"/></svg>`
	cleanContent := `<svg xmlns="http://www.w3.org/2000/svg" width="300px" height="120px"><rect width="50" height="50"/></svg>`

	if err := os.WriteFile(dirtySVG, []byte(dirtyContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cleanSVG, []byte(cleanContent), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. --check on dirty SVG -> exit 3 (flag after positional arg)
	var out, errBuf bytes.Buffer
	if code := run([]string{"sanitize-svg", dirtySVG, "--check"}, &out, &errBuf); code != 3 {
		t.Fatalf("--check dirty: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 2. --check on clean SVG -> exit 0
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"sanitize-svg", cleanSVG, "--check"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "CLEAN") {
		t.Fatalf("--check clean: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// 3. -o output file + --json
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"sanitize-svg", dirtySVG, "-o", outSVG, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("-o --json: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, out.String())
	}
	if payload["changed"] != true {
		t.Fatalf("expected changed=true, got %v", payload["changed"])
	}
	fixedBytes, err := os.ReadFile(outSVG)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(fixedBytes), "auto-start-reverse") {
		t.Fatalf("output file still contains auto-start-reverse")
	}

	// 4. stdout mode + --json
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"sanitize-svg", dirtySVG, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("stdout --json: code=%d err=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "a__rev") {
		t.Fatalf("expected sanitized SVG in JSON output: %s", out.String())
	}

	// 5. stdout raw SVG mode
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"sanitize-svg", dirtySVG}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), `width="300px"`) {
		t.Fatalf("stdout raw: code=%d out=%q", code, out.String())
	}

	// 6. --in-place
	inPlacePath := filepath.Join(dir, "inplace.svg")
	if err := os.WriteFile(inPlacePath, []byte(dirtyContent), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"sanitize-svg", "--in-place", inPlacePath}, &out, &errBuf); code != 0 {
		t.Fatalf("--in-place: code=%d err=%q", code, errBuf.String())
	}
	if code := run([]string{"sanitize-svg", "--check", inPlacePath}, &out, &errBuf); code != 0 {
		t.Fatalf("expected clean after --in-place, got code=%d", code)
	}

	// 7. Conflicting flags and missing file
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"sanitize-svg", dirtySVG, "--in-place", "-o", outSVG}, &out, &errBuf); code != 2 {
		t.Fatalf("conflicting flags expected code 2, got %d", code)
	}
	if code := run([]string{"sanitize-svg", filepath.Join(dir, "missing.svg")}, &out, &errBuf); code != 1 {
		t.Fatalf("missing file expected code 1, got %d", code)
	}
	if code := run([]string{"sanitize-svg"}, &out, &errBuf); code != 2 {
		t.Fatalf("missing arg expected code 2, got %d", code)
	}

	// 8. --expand-markers
	markerSVG := filepath.Join(dir, "markers.svg")
	markerContent := `<svg xmlns="http://www.w3.org/2000/svg" width="200px" height="80px" viewBox="0 0 200 80"><defs><marker id="ar" markerWidth="8" markerHeight="7" refX="7" refY="3.5" orient="auto" markerUnits="userSpaceOnUse"><path d="M0,0 L8,3.5 L0,7 Z" fill="#1E293B"/></marker></defs><line x1="10" y1="40" x2="100" y2="40" stroke="#1E293B" marker-end="url(#ar)"/></svg>`
	if err := os.WriteFile(markerSVG, []byte(markerContent), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"sanitize-svg", markerSVG, "--expand-markers", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("--expand-markers --json: code=%d err=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"expanded_markers"`) || !strings.Contains(out.String(), `<polygon`) {
		t.Fatalf("expected expanded polygon in --expand-markers output: %s", out.String())
	}
}

func TestCLIDoctorQuickAndErrors(t *testing.T) {
	var out, errBuf bytes.Buffer
	_ = run([]string{"doctor", "--quick", "--json"}, &out, &errBuf)
	var rep map[string]any
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("doctor --quick --json invalid JSON: %v\n%s", err, out.String())
	}
	if _, ok := rep["checks"]; !ok {
		t.Fatalf("missing checks field in doctor JSON: %s", out.String())
	}

	// check-env alias in text mode
	out.Reset()
	errBuf.Reset()
	_ = run([]string{"check-env", "--quick"}, &out, &errBuf)
	if !strings.Contains(out.String(), "Platform") {
		t.Fatalf("expected Platform line in check-env output: %q", out.String())
	}

	// convert and info usage/error validation (offline)
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"convert"}, &out, &errBuf); code != 2 {
		t.Fatalf("convert no args: expected 2, got %d", code)
	}
	if code := run([]string{"info"}, &out, &errBuf); code != 2 {
		t.Fatalf("info no args: expected 2, got %d", code)
	}
	if code := run([]string{"convert", filepath.Join(t.TempDir(), "missing.svg")}, &out, &errBuf); code != 1 {
		t.Fatalf("convert missing file: expected 1, got %d", code)
	}
	if code := run([]string{"info", filepath.Join(t.TempDir(), "missing.vsd")}, &out, &errBuf); code != 1 {
		t.Fatalf("info missing file: expected 1, got %d", code)
	}
}

func TestCLIConvertAndInfoFormatting(t *testing.T) {
	origConvert := convertFn
	origInspect := inspectFn
	t.Cleanup(func() {
		convertFn = origConvert
		inspectFn = origInspect
	})

	// Test convert text output, JSON output, explicit output arg, new flags, warnings, and errors.
	var capturedOpts visio.ConvertOptions
	convertFn = func(opts visio.ConvertOptions) (*visio.ConvertResult, error) {
		capturedOpts = opts
		return &visio.ConvertResult{
			InputPath:        opts.InputPath,
			OutputPath:       "/tmp/out.vsd",
			ShapeCount:       7,
			PageWidthInches:  4.25,
			PageHeightInches: 1.80,
			SanitizedSVG:     true,
			RewrittenMarkers: []string{"bi-arrow"},
			ExpandedMarkers:  []string{"flow-arrow"},
			FixedPercentSize: true,
			LockedFontLatin:  opts.FontLatin,
			LockedFontAsian:  opts.FontAsian,
			CalibratedTexts:  3,
			Warnings:         []string{"sample warning"},
		}, nil
	}

	var out, errBuf bytes.Buffer
	code := run([]string{
		"convert", "in.svg", "out.vsd",
		"--page", "2", "--group", "--keep-markers",
		"--font-latin", "Times New Roman",
		"--font-asian", "Microsoft JhengHei",
		"--calibrate-text",
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("convert text: code=%d err=%q", code, errBuf.String())
	}
	if capturedOpts.Page != 2 || !capturedOpts.KeepGroup || !capturedOpts.KeepMarkers ||
		capturedOpts.FontLatin != "Times New Roman" || capturedOpts.FontAsian != "Microsoft JhengHei" ||
		!capturedOpts.CalibrateText || capturedOpts.OutputPath != "out.vsd" {
		t.Fatalf("unexpected ConvertOptions: %+v", capturedOpts)
	}
	if !strings.Contains(out.String(), "sanitized SVG") || !strings.Contains(out.String(), "shapes=7") || !strings.Contains(out.String(), "calibrated_texts=3") {
		t.Fatalf("unexpected convert stdout: %q", out.String())
	}
	if !strings.Contains(errBuf.String(), "[WARN] sample warning") {
		t.Fatalf("expected warning on stderr: %q", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"convert", "in.svg", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("convert json: code=%d", code)
	}
	var convPayload map[string]any
	if err := json.Unmarshal(out.Bytes(), &convPayload); err != nil || convPayload["sanitized_svg"] != true {
		t.Fatalf("convert json decode failed: err=%v out=%s", err, out.String())
	}

	convertFn = func(_ visio.ConvertOptions) (*visio.ConvertResult, error) {
		return nil, visio.ErrUnsupportedPlatform
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"convert", "in.svg"}, &out, &errBuf); code != 1 || !strings.Contains(errBuf.String(), "sanitize-svg") {
		t.Fatalf("convert unsupported platform: code=%d err=%q", code, errBuf.String())
	}

	// Test info text output (foreground + background + truncation), JSON output, and error.
	inspectFn = func(path string, showAll bool) (*visio.DocInfo, error) {
		return &visio.DocInfo{
			Path: path,
			Pages: []visio.PageInfo{
				{
					Index:           1,
					Name:            "Core Pipeline",
					Background:      false,
					BackPage:        "FrameBG",
					WidthInches:     8.27,
					HeightInches:    11.69,
					ShapeCount:      15,
					Layers:          []string{"Flow"},
					ShapesTruncated: !showAll,
					Shapes: []visio.ShapeInfo{
						{Name: "Sheet.1", Text: "這是一段很長的中文測試文字用來驗證超過三十字時會自動安全截斷不破字", Layers: []string{"Flow"}},
					},
				},
				{
					Index:        2,
					Name:         "FrameBG",
					Background:   true,
					WidthInches:  16.0,
					HeightInches: 11.0,
					ShapeCount:   1,
				},
			},
		}, nil
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"info", "arch.vsd"}, &out, &errBuf); code != 0 {
		t.Fatalf("info text: code=%d err=%q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `back_page=FrameBG`) ||
		!strings.Contains(out.String(), `[background]`) ||
		!strings.Contains(out.String(), "--all") {
		t.Fatalf("unexpected info stdout:\n%s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"info", "arch.vsd", "--all", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("info json: code=%d", code)
	}
	var infoPayload map[string]any
	if err := json.Unmarshal(out.Bytes(), &infoPayload); err != nil {
		t.Fatalf("info json decode failed: %v", err)
	}

	inspectFn = func(_ string, _ bool) (*visio.DocInfo, error) {
		return nil, errors.New("boom")
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"info", "arch.vsd"}, &out, &errBuf); code != 1 || !strings.Contains(errBuf.String(), "boom") {
		t.Fatalf("info error: code=%d err=%q", code, errBuf.String())
	}
}
