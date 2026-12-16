# using-visio: Borderless, Editable Visio (.vsd) Files for Office Embedding

[![CI](https://github.com/AcaiHi/using-visio/actions/workflows/ci.yml/badge.svg)](https://github.com/AcaiHi/using-visio/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/AcaiHi/using-visio)](https://github.com/AcaiHi/using-visio/releases)
[![Go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)](src/go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

[繁體中文](README.md) | **English**

When writing papers, slide decks, or engineering specs in Word or PowerPoint, embedding diagrams as native Visio objects lets you double-click any figure later to edit text and connectors in place. Yet inserting raw `.vsd`/`.vsdx` files via **Insert -> Object -> Create from File**—or importing SVGs exported by AI tools and vector editors—consistently hits four frustrating snags:

- **Huge whitespace borders**: Oversized background frames, extra pages, and wide pure-text bounding boxes inflate the embedded object far beyond the visible diagram.
- **Wrong page displayed**: Office renders whichever page was active when the multi-page Visio file was last saved, not the page you wanted.
- **Visio SVG Import crashes or explodes**: Valid SVG 2 `<marker orient="auto-start-reverse">` causes Visio to abort Import with `COMError: Cancel`; percentage root dimensions (`width="100%" height="100%"`) blow up the imported page to dozens of inches.
- **Offline network printers stall or crash Visio**: If the Windows default printer points to an offline office printer (`WSD-*` / `IP_*` / UNC), headless Visio automation silently hangs or crashes.

This project is both a **single-binary native Go CLI (`visio-cli`)** and an **Agent Skill**. On Windows, it talks directly to `Visio.InvisibleApp` via `go-ole` and Win32 APIs—**zero Python or `comtypes` required**—turning an SVG or any selected foreground page of a `.vsd`/`.vsdx` into a **borderless, single-page, double-click-editable `.vsd`**. Its built-in `visioSafeSVG` sanitizer is 100% pure Go and runs natively on Linux, macOS, Windows, and CI pipelines.

**Contents**: [What It Does](#what-it-does) · [How It Works](#how-it-works) · [Real-World Verification & Benchmarks](#real-world-verification--benchmarks) · [CLI Quick Reference](#cli-quick-reference) · [FAQ](#faq) · [Project Layout](#project-layout) · [Installation](#installation) · [Changelog](CHANGELOG.md)

---

## What It Does

| Goal | What You Can Tell Your Agent |
| :--- | :--- |
| Convert an SVG to an editable borderless VSD | "Convert `architecture.svg` into a borderless `.vsd` I can embed in Word." |
| Extract one foreground page without whitespace | "Take the second foreground page of `multi-page.vsd` (ignoring background pages) and save a borderless `.vsd`." |
| Strip an oversized background frame safely | "Remove the huge background frame from `flow.vsdx` and save a borderless `.vsd` without touching the original." |
| Preflight Visio COM and printer risks | "Check if this Windows machine is ready for Visio conversion and warn about printer issues." |
| Inspect a Visio file read-only | "List all pages, background page assignments, sizes, and shape text in `diagram.vsd`." |
| Sanitize SVGs offline on Linux / macOS / CI | "Run `sanitize-svg` across our diagrams to rewrite `auto-start-reverse` and percentage root sizes." |

The tool stays focused on a single job: **sanitizing, converting, and inspecting Visio files**. It never mutates source files, never alters your Windows default printer, and does not decide where to place diagrams inside Office documents.

---

## How It Works

![using-visio Borderless Visio Conversion Workflow](docs/diagrams/architecture-en.png)

> Architecture workflow compiled from declarative YAML using the native Go diagramming tool `actflow v1.1.0` ([pure vector SVG](docs/diagrams/architecture-en.svg) · [YAML source](docs/diagrams/architecture-en.yaml)).

### Four Core Safeguards

1. **Pure-Go `visioSafeSVG` Preprocessor (Cross-Platform)**:
   - By default in `convert` (disable with `--keep-markers`, or run offline via `sanitize-svg --expand-markers`), expands basic triangular `<marker>` arrowheads on `<line>`, `<polyline>`, `<polygon>`, and `<path>` elements into explicit `<polygon>` shapes so Visio never flips or attaches `marker-end` onto `BeginArrow` (with full `markerUnits`, `viewBox`, `context-stroke`, and tangent support).
   - Rewrites any remaining `<marker orient="auto-start-reverse">` into `orient="auto"` plus a 180-degree rotated `<id>__rev` clone for `marker-start` references.
   - Replaces percentage root `width`/`height` with explicit `px` dimensions from `viewBox`, and warns on `<foreignObject>`.
2. **Two-Phase Foreground-Only Page Deletion**:
   - `--page` counts foreground pages only, skipping interleaved background pages.
   - Detaches `BackPage = ""` on every page first, then deletes non-target foreground pages before background pages—preventing Visio from silently refusing to delete a background page still referenced by another un-deleted page.
3. **Font Locking, Tight Text Box Fitting, `PinX` Calibration & Zero Margins**:
   - Supports `--font-latin` and `--font-asian` (or auto-detects CJK fonts from SVG `font-family`), recursively locking both `Char.Font` and `Char.AsianFont` (Col 51, with English <-> localized CJK Windows font alias resolution) across all shapes before measuring text width so CJK glyphs never fall back to `PMingLiU`.
   - Opt-in `--calibrate-text` injects temporary 2-corner anchor rects, aligns `LocPinX`, `Para.HorzAlign`, and `PinX` by matching SVG `<text text-anchor>` coordinates, and deletes the temporary anchors before resizing.
   - Measures single-line text width via a unique temporary User row (`tw_tmp_<8hex>`) using `TEXTWIDTH(TheText) * 1.03` and re-reads `LocPinX` after updating `Width` so formula-driven anchors (`Width*0.5` / `Width`) never shift; sets all four `Page*Margin` cells to `0 in` and calls `ResizeToFitContents()`, saving a clean OLE `.vsd` (`D0 CF 11 E0`).
4. **Win32 Preflight & Zero-Leak Process Cleanup**:
   - `doctor` queries `winspool.drv` (`GetDefaultPrinterW` + `GetPrinterW` Level 2) in milliseconds to catch `WSD-*`, `IP_*`, UNC, and offline default printers, and inspects the active desktop name via `GetUserObjectInformationW` to flag non-interactive / isolated desktops.
   - Locks the COM STA thread, sets `doc.Saved = true` before closing, and uses Win32 Toolhelp32 PID diffing to terminate **only newly leaked `VISIO.EXE` instances spawned by this invocation**, never touching your open Visio windows.

---

## Real-World Verification & Benchmarks

All numbers below were measured on real Microsoft Visio 16.0 (Windows 11) and GitHub Actions CI (`go test -race -cover`):

### 1. Live Visio 16.0 Verification (`examples/` Public Fixtures)

| Fixture & Scenario | Without Fix / Guard | `visio-cli` (v1.0.0) Verified Outcome |
| :--- | :--- | :--- |
| `examples/bidirectional-arrows.svg` (`auto-start-reverse` + `100%` root size) | `--keep-raw-svg` fails immediately with Visio COM exception `Cancel` (exit 1) | Auto-rewrites `1` marker + percentage dimensions; outputs `3.99 x 0.66 in` OLE `.vsd` (`D0 CF 11 E0`), editable Chinese text intact, `0` leaked processes |
| `examples/multi-page-architecture.vsd --page 2` (3 FG pages + shared `FrameBG`) | Naive reverse deletion left orphan `Page 2 "FrameBG"` behind | Two-phase deletion leaves exactly 1 page `"Core Pipeline"` (`4.41 x 1.01 in`, `back_page=none`), `0` leaked processes |
| `examples/oversized-bg-flow.vsdx` (small flow + `16x11 in` `LargeFrame` BG) | Office embedding stretches to `16x11 in` | Detaches background frame and shrinks to `3.81 x 0.81 in`; source unchanged |
| `visio-cli doctor --quick` (real WSD network printer queue) | Name-prefix check missed local WSD network ports | Native Win32 API flags `[WARN] Default Printer: ... (network port WSD-...)` in milliseconds and recommends `Microsoft Print to PDF` |

### 2. Pure-Go `visioSafeSVG` Benchmarks & Test Coverage

Measured on Windows 11 / Go 1.24 / Intel Core i7-14700F (`go test -run=^$ -bench=. -benchmem -count=3 ./internal/svgsafe`):

| Benchmark | Latency (ns/op) | Throughput (MB/s) | Allocations |
| :--- | ---: | ---: | ---: |
| `BenchmarkSanitizeSmallSVG` (single marker + % root) | ~12,600 ns/op | **~23.3 MB/s** | 15 KB / 102 allocs |
| `BenchmarkSanitizeComplexDiagram` (200 nodes + 2 markers, ~49 KB) | ~462,000 ns/op | **~106.7 MB/s** | 746 KB / 422 allocs |
| `BenchmarkSanitizeCleanSVG` (clean diagram fast path) | ~62,900 ns/op | **~804.4 MB/s** | 116 KB / 3 allocs |

Offline unit test coverage (Ubuntu CI `go test -race -cover`): `main` **89.9%**, `internal/doctor` **100.0%**, `internal/svgsafe` **95.6%**, `internal/visio` **98.4%**. Both Linux and Windows CI pass `go test -race` (including strict `checkptr`).

---

## CLI Quick Reference

Flags can be placed before or after positional arguments, and every subcommand supports `--json`:

```powershell
# 1. Environment & printer preflight (--quick skips launching Visio)
visio-cli doctor
visio-cli doctor --quick --json

# 2. Offline SVG sanitization (works on Linux, macOS, and Windows)
visio-cli sanitize-svg examples/bidirectional-arrows.svg -o safe.svg
visio-cli sanitize-svg examples/cjk-mixed-arrows.svg --expand-markers -o expanded.svg
visio-cli sanitize-svg examples/bidirectional-arrows.svg --check   # exits 3 if rewrite needed
visio-cli sanitize-svg diagram.svg --in-place

# 3. Convert to borderless .vsd (Windows + Microsoft Visio)
visio-cli convert examples/bidirectional-arrows.svg
visio-cli convert examples/cjk-mixed-arrows.svg --font-latin "Times New Roman" --font-asian "Microsoft JhengHei" --calibrate-text
visio-cli convert examples/multi-page-architecture.vsd out.vsd --page 2
visio-cli convert examples/oversized-bg-flow.vsdx --json           # defaults to *-tight.vsd

# 4. Read-only Visio inspection
visio-cli info out.vsd --all
visio-cli info out.vsd --all --json

# 5. Version
visio-cli --version
```

---

## FAQ

**Q: Why rewrite the Python scripts into Go?**
The Python baseline required Python 3.8+ and `comtypes`, caused frequent encoding/interpreter friction across WSL, Git Bash, and PowerShell, and could not run SVG preprocessing cleanly in non-Windows CI. Moving to Go yields a ~2.85 MB single executable on Windows talking directly to Visio COM (zero Python dependency), while keeping `sanitize-svg` and `doctor` natively cross-platform. See [CHANGELOG.md](CHANGELOG.md) for the full design rationale.

**Q: Can I use this on Linux or macOS without Microsoft Visio?**
`convert` and `info` require Microsoft Visio COM on Windows. However, `visio-cli sanitize-svg` is 100% pure Go and runs natively on Linux, macOS, and CI to validate (`--check`) or rewrite SVGs before handing them to Windows.

**Q: Does it ever modify my original diagrams or change my default printer?**
Never. `convert` operates on a copy and refuses to overwrite the input path; `info` opens with `visOpenCopy + visOpenRO`; `doctor` reports offline/network printer risks as warnings without altering OS settings.

**Q: How do I embed the generated `.vsd` in Word or PowerPoint?**
Use **Insert -> Object -> Create from File**, pick the generated `.vsd` (leave "Display as icon" unchecked). Its frame hugs the diagram tightly, and double-clicking opens Visio for native vector and text editing.

---

## Project Layout

```text
using-visio/
├── README.md                  Traditional Chinese guide
├── README.en.md               English documentation
├── CHANGELOG.md               Full evolution from v0.1.0 (Python COM) to v1.0.0 (Go visio-cli)
├── LICENSE                    MIT License
├── SKILL.md                   Agent Skill workflow & CLI contract
├── .github/workflows/         Ubuntu + Windows CI (go test -race -cover + 4-platform build) & Release
├── docs/diagrams/             Bilingual actflow v1.1.0 UML diagrams (YAML / SVG / 2x PNG)
├── src/                       Go core CLI source, cross-platform tests, and benchmarks
│   ├── main.go / main_test.go
│   └── internal/
│       ├── svgsafe/           Pure-Go visioSafeSVG sanitizer, marker expander, text extractor & benchmarks
│       ├── doctor/            Win32 COM / printer / desktop preflight & non-Windows graceful fallback
│       └── visio/             Pure-Go page/font/calibration algorithms + Windows go-ole COM & PID cleanup
├── examples/                  6 reproducible public fixtures (SVG + VSD + VSDX)
├── evals/                     Reproducible eval suite (evals.json) & verification record (eval-record.json)
├── reference/com-notes.md     Visio COM, SVG compatibility, and two-phase page deletion notes
├── scripts/                   Hardened legacy Python COM fallback scripts
└── tests/                     Unit tests for legacy Python fallback scripts
```

---

## Installation

### Option 1: Download Prebuilt Binary from GitHub Releases into `PATH` (No Go or Python Required)

1. Download the binary for your platform from [Releases](https://github.com/AcaiHi/using-visio/releases), rename it to `visio-cli` (`visio-cli.exe` on Windows), and place it in any directory on your `PATH` (for example `%USERPROFILE%\bin` or `~/.local/bin`).
2. To also install as an Agent Skill, clone this repository into your Agent skills directory.

### Option 2: Build from Source into `PATH` (Requires Go 1.24+)

```bash
git clone https://github.com/AcaiHi/using-visio.git
cd using-visio/src
# Install into GOPATH/bin (ensure $(go env GOPATH)/bin is on your PATH)
go build -ldflags "-s -w -X main.version=v1.0.1" -o "$(go env GOPATH)/bin/visio-cli" .   # append .exe on Windows

# Optional: run full test suite and benchmarks
go test -race -cover -v ./...
go test -run=^$ -bench=. -benchmem ./internal/svgsafe
```

Start a new session and ask your Agent to turn any `.svg`, `.vsd`, or `.vsdx` into a borderless `.vsd`.
