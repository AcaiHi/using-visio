// Command visio-cli converts SVG and Visio (.vsd/.vsdx) files into borderless
// Visio files ready for Office embedding, inspects Visio documents read-only,
// sanitizes Visio-unsafe SVG constructs cross-platform, and checks environment readiness.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/AcaiHi/using-visio/internal/doctor"
	"github.com/AcaiHi/using-visio/internal/svgsafe"
	"github.com/AcaiHi/using-visio/internal/visio"
)

// version is injected at build time via -ldflags "-X main.version=vX.Y.Z".
var version = "dev"

// Overridable seams for deterministic offline CLI unit testing.
var (
	convertFn = visio.Convert
	inspectFn = visio.Inspect
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}

	switch args[0] {
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	case "-v", "--version", "version":
		fmt.Fprintf(stdout, "visio-cli %s\n", version)
		return 0
	case "sanitize-svg":
		return runSanitizeSVG(args[1:], stdout, stderr)
	case "doctor", "check-env":
		return runDoctor(args[1:], stdout, stderr)
	case "convert":
		return runConvert(args[1:], stdout, stderr)
	case "info":
		return runInfo(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `visio-cli — Borderless Visio (.vsd/.vsdx) converter & cross-platform SVG sanitizer

Usage:
  visio-cli sanitize-svg <input.svg> [-o <out.svg>] [--in-place] [--check] [--expand-markers] [--json]
  visio-cli doctor [--quick] [--json]            (alias: check-env)
  visio-cli convert <in.svg|.vsd|.vsdx> [out.vsd|.vsdx] [--page 1] [--group] [--keep-raw-svg] [--keep-markers] [--font-latin <name>] [--font-asian <name>] [--calibrate-text] [--json]
  visio-cli info <file.vsd|.vsdx> [--all] [--json]
  visio-cli --version

Commands:
  sanitize-svg   Rewrite Visio-unsafe SVG constructs (auto-start-reverse markers,
                 percentage root dimensions, optional triangle marker expansion) and
                 warn on <foreignObject>. Works on all OSes.
  doctor         Check Visio COM registration, default printer risk, desktop session,
                 and optional live Visio launch (use --quick to skip launching Visio).
  convert        Convert SVG or a foreground page of .vsd/.vsdx into a borderless .vsd/.vsdx
                 on Windows via native Go COM (no Python required), locking CJK/Latin fonts
                 and optionally calibrating text-anchor PinX coordinates.
  info           Read-only inspection of pages, background pages, dimensions, layers,
                 and top-level shapes in a .vsd/.vsdx file (Windows).
`)
}

// reorderArgs moves flag tokens before positional arguments so callers can pass
// flags in any order (e.g. `visio-cli convert in.vsdx --page 2 --json`).
func reorderArgs(args []string, valueFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") && valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

func runSanitizeSVG(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sanitize-svg", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("o", "", "write sanitized SVG to this file path")
	outPathLong := fs.String("output", "", "write sanitized SVG to this file path")
	inPlace := fs.Bool("in-place", false, "overwrite the input SVG file when changes are needed")
	checkOnly := fs.Bool("check", false, "check only; exit 3 if sanitization changes are required")
	expandMarkers := fs.Bool("expand-markers", false, "expand basic triangular <marker> arrowheads into explicit <polygon> shapes")
	asJSON := fs.Bool("json", false, "output structured JSON report")

	reordered := reorderArgs(args, map[string]bool{"o": true, "output": true})
	if err := fs.Parse(reordered); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: visio-cli sanitize-svg <input.svg> [-o <out.svg>] [--in-place] [--check] [--expand-markers] [--json]")
		return 2
	}
	inPath := fs.Arg(0)
	target := *outPath
	if target == "" {
		target = *outPathLong
	}
	if *inPlace && target != "" {
		fmt.Fprintln(stderr, "cannot combine --in-place with -o/--output")
		return 2
	}

	raw, err := os.ReadFile(inPath)
	if err != nil {
		fmt.Fprintf(stderr, "read %s: %v\n", inPath, err)
		return 1
	}

	res := svgsafe.SanitizeWithOptions(string(raw), svgsafe.Options{
		ExpandMarkers: *expandMarkers,
	})

	if *checkOnly {
		if *asJSON {
			writeJSON(stdout, res)
		} else {
			for _, w := range res.Warnings {
				fmt.Fprintf(stderr, "[WARN] %s\n", w)
			}
			if res.Changed {
				fmt.Fprintf(stdout, "NEEDS_SANITIZE %s (markers=%d expanded=%d percent_size=%v)\n",
					inPath, len(res.RewrittenMarkers), len(res.ExpandedMarkers), res.FixedPercentSize)
			} else {
				fmt.Fprintf(stdout, "CLEAN %s\n", inPath)
			}
		}
		if res.Changed {
			return 3
		}
		return 0
	}

	if *inPlace {
		target = inPath
	}

	if target != "" {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			fmt.Fprintf(stderr, "mkdir %s: %v\n", filepath.Dir(target), err)
			return 1
		}
		if err := os.WriteFile(target, []byte(res.SVG), 0o644); err != nil {
			fmt.Fprintf(stderr, "write %s: %v\n", target, err)
			return 1
		}
		if *asJSON {
			writeJSON(stdout, struct {
				svgsafe.Result
				InputPath  string `json:"input_path"`
				OutputPath string `json:"output_path"`
			}{
				Result:     res,
				InputPath:  inPath,
				OutputPath: target,
			})
		} else {
			for _, w := range res.Warnings {
				fmt.Fprintf(stderr, "[WARN] %s\n", w)
			}
			fmt.Fprintf(stdout, "sanitized=%v markers=%d expanded=%d percent_size=%v -> %s\n",
				res.Changed, len(res.RewrittenMarkers), len(res.ExpandedMarkers), res.FixedPercentSize, target)
		}
		return 0
	}

	if *asJSON {
		writeJSON(stdout, struct {
			svgsafe.Result
			InputPath string `json:"input_path"`
			SVGText   string `json:"svg"`
		}{
			Result:    res,
			InputPath: inPath,
			SVGText:   res.SVG,
		})
		return 0
	}

	for _, w := range res.Warnings {
		fmt.Fprintf(stderr, "[WARN] %s\n", w)
	}
	_, _ = io.WriteString(stdout, res.SVG)
	return 0
}

func runDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	quick := fs.Bool("quick", false, "check registry and printer only; skip launching Visio")
	asJSON := fs.Bool("json", false, "output structured JSON report")

	if err := fs.Parse(reorderArgs(args, nil)); err != nil {
		return 2
	}

	rep := doctor.Run(doctor.Options{Quick: *quick})
	if *asJSON {
		writeJSON(stdout, rep)
	} else {
		_, _ = io.WriteString(stdout, rep.FormatText())
	}
	if !rep.Ready {
		return 1
	}
	return 0
}

func runConvert(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("convert", flag.ContinueOnError)
	fs.SetOutput(stderr)
	page := fs.Int("page", 1, "1-based foreground page index for .vsd/.vsdx input")
	keepGroup := fs.Bool("group", false, "keep the top-level group produced by Visio SVG import")
	keepRawSVG := fs.Bool("keep-raw-svg", false, "skip visioSafeSVG preprocessing before SVG import")
	keepMarkers := fs.Bool("keep-markers", false, "keep SVG <marker> references instead of expanding basic triangle markers")
	fontLatin := fs.String("font-latin", "", "lock Visio Char.Font (Latin font name) across shapes")
	fontAsian := fs.String("font-asian", "", "lock Visio Char.AsianFont (CJK font name) across shapes")
	calibrateText := fs.Bool("calibrate-text", false, "calibrate imported SVG <text> PinX/LocPinX/Para.HorzAlign via 2-corner anchors")
	asJSON := fs.Bool("json", false, "output structured JSON report")

	reordered := reorderArgs(args, map[string]bool{"page": true, "font-latin": true, "font-asian": true})
	if err := fs.Parse(reordered); err != nil {
		return 2
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		fmt.Fprintln(stderr, "usage: visio-cli convert <in.svg|.vsd|.vsdx> [out.vsd|.vsdx] [--page 1] [--group] [--keep-raw-svg] [--keep-markers] [--font-latin <name>] [--font-asian <name>] [--calibrate-text] [--json]")
		return 2
	}

	opts := visio.ConvertOptions{
		InputPath:     fs.Arg(0),
		Page:          *page,
		KeepGroup:     *keepGroup,
		KeepRawSVG:    *keepRawSVG,
		KeepMarkers:   *keepMarkers,
		FontLatin:     *fontLatin,
		FontAsian:     *fontAsian,
		CalibrateText: *calibrateText,
	}
	if fs.NArg() == 2 {
		opts.OutputPath = fs.Arg(1)
	}

	res, err := convertFn(opts)
	if err != nil {
		if errors.Is(err, visio.ErrUnsupportedPlatform) {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		fmt.Fprintf(stderr, "convert failed: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSON(stdout, res)
		return 0
	}

	for _, w := range res.Warnings {
		fmt.Fprintf(stderr, "[WARN] %s\n", w)
	}
	if res.SanitizedSVG {
		fmt.Fprintf(stdout, "sanitized SVG (markers=%d expanded=%d percent_size=%v)\n",
			len(res.RewrittenMarkers), len(res.ExpandedMarkers), res.FixedPercentSize)
	}
	if res.LockedFontLatin != "" || res.LockedFontAsian != "" || res.CalibratedTexts > 0 {
		fmt.Fprintf(stdout, "fonts(latin=%q asian=%q) calibrated_texts=%d\n",
			res.LockedFontLatin, res.LockedFontAsian, res.CalibratedTexts)
	}
	fmt.Fprintf(stdout, "shapes=%d page=%.2fx%.2f in\n", res.ShapeCount, res.PageWidthInches, res.PageHeightInches)
	fmt.Fprintf(stdout, "-> %s\n", res.OutputPath)
	return 0
}

func runInfo(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	fs.SetOutput(stderr)
	showAll := fs.Bool("all", false, "list all top-level shapes on each page")
	asJSON := fs.Bool("json", false, "output structured JSON report")

	if err := fs.Parse(reorderArgs(args, nil)); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: visio-cli info <file.vsd|.vsdx> [--all] [--json]")
		return 2
	}

	info, err := inspectFn(fs.Arg(0), *showAll)
	if err != nil {
		fmt.Fprintf(stderr, "info failed: %v\n", err)
		return 1
	}

	if *asJSON {
		writeJSON(stdout, info)
		return 0
	}

	for _, pg := range info.Pages {
		kind := "background"
		if !pg.Background {
			bp := pg.BackPage
			if bp == "" {
				bp = "none"
			}
			kind = fmt.Sprintf("foreground back_page=%s", bp)
		}
		fmt.Fprintf(stdout, "Page %d %q [%s] size=%.2fx%.2f in shapes=%d layers=%v\n",
			pg.Index, pg.Name, kind, pg.WidthInches, pg.HeightInches, pg.ShapeCount, pg.Layers)
		for _, sh := range pg.Shapes {
			summary := visio.TruncateRunes(sh.Text, 30)
			fmt.Fprintf(stdout, "   %-24s %-34q layers=%v\n", sh.Name, summary, sh.Layers)
		}
		if pg.ShapesTruncated {
			fmt.Fprintln(stdout, "   ... (pass --all to list every shape)")
		}
	}
	return 0
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
