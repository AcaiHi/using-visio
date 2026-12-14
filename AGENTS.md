# AGENTS.md — using-visio

## Mission & Scope
- Single responsibility: sanitize SVGs and convert SVG/Visio foreground pages into borderless `.vsd` files via `visio-cli`.
- Core deliverables: `visio-cli` Go CLI (`src/`), `SKILL.md`, `reference/`, `examples/`, bilingual docs, and `actflow` diagrams.
- Source of truth: modify `visioSafeSVG` and Visio COM logic in `src/` and validation rules in `SKILL.md`; keep `evals/eval-record.json` current.

## Non-Goals (Out of Scope)
- Do not author UML activity diagrams from scratch (use `drawing-activity-flows`) or compile MathType equations (use `using-mathtype`).
- Do not decide document placement inside Word/PowerPoint files or assemble theses (use `writing-thesis`).
- Move COM/printer edge troubleshooting and conversion examples to `reference/` or `examples/` instead of bloating `SKILL.md`.

## Engineering & Hygiene Red Lines
- Run `go vet ./...` and `go test -race -count=1 ./...` in `src/` before pushing.
- Run `skill-lint check . --profile oss-skill --git-log --strict` (zero Emoji, zero PII, zero `Co-Authored-By`).
- Never push binaries or machine-local paths; keep `SKILL.md` concise and `PATH`-based.
