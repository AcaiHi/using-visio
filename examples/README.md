# Test & Demo Fixtures

All fixtures in this directory are self-contained, public test cases used by automated tests, Go benchmarks, and `evals/evals.json`.

| File | Purpose |
| :--- | :--- |
| `bidirectional-arrows.svg` | Reproduces both real-world Visio SVG Import hazards (`orient="auto-start-reverse"` marker and `width="100%" height="100%"` root dimensions). Fails Visio Import with `--keep-raw-svg`; succeeds cleanly with default `visioSafeSVG`. |
| `cjk-mixed-arrows.svg` | Exercises mixed `Times New Roman, Microsoft JhengHei` font lists, `<tspan>` multi-line centered labels (`text-anchor="middle"`), and `marker-end` arrowheads on `<line>` and cubic `<path>` curves. |
| `input-output-text.svg` | Exercises Chinese single-line labels, grouped shapes, >30-char explanatory text, and intentional multi-line `<tspan>` blocks. |
| `foreign-object-warning.svg` | Triggers the `<foreignObject>` compatibility warning in `visio-cli sanitize-svg`. |
| `multi-page-architecture.vsd` | 3 foreground pages (`Overview`, `Core Pipeline`, `Deployment`) with an interleaved background page (`FrameBG`), saved while viewing foreground page 3. Used to verify `--page 2` foreground-only indexing. |
| `oversized-bg-flow.vsdx` | Small foreground flowchart attached to an oversized background border page (`LargeFrame`). Used to verify background detachment, `-tight.vsd` default naming, and borderless bounding box shrinking. |
