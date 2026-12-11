package svgsafe

import (
	"fmt"
	"strings"
	"testing"
)

func buildComplexSVG(nodes int) string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 1600 900"><defs>`)
	b.WriteString(`<marker id="arr-primary" viewBox="0 0 10 10" refX="5" refY="5" orient="auto-start-reverse"><path d="M 0 0 L 10 5 L 0 10 z"/></marker>`)
	b.WriteString(`<marker id="arr-dashed" viewBox="0 0 10 10" refX="6" refY="5" orient="auto-start-reverse"><path d="M 0 0 L 10 5 L 0 10 z"/></marker>`)
	b.WriteString(`</defs>`)
	for i := 0; i < nodes; i++ {
		x := (i % 10) * 150
		y := (i / 10) * 60
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="120" height="40" rx="6" fill="#eef4fb" stroke="#2563eb"/>`, x, y)
		fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="12">Node %d</text>`, x+10, y+24, i)
		if i%2 == 0 {
			fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" marker-start="url(#arr-primary)" marker-end="url(#arr-primary)"/>`, x+120, y+20, x+150, y+20)
		} else {
			fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" marker-start="url(#arr-dashed)" marker-end="url(#arr-dashed)"/>`, x+120, y+20, x+150, y+20)
		}
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func BenchmarkSanitizeSmallSVG(b *testing.B) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 420 140"><defs><marker id="bi" refX="5" refY="5" orient="auto-start-reverse"><path d="M0 0 L10 5 L0 10 z"/></marker></defs><line x1="10" y1="70" x2="400" y2="70" marker-start="url(#bi)" marker-end="url(#bi)"/></svg>`
	b.SetBytes(int64(len(svg)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := Sanitize(svg)
		if !res.Changed {
			b.Fatal("expected change")
		}
	}
}

func BenchmarkSanitizeComplexDiagram(b *testing.B) {
	svg := buildComplexSVG(200)
	b.SetBytes(int64(len(svg)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := Sanitize(svg)
		if !res.Changed || len(res.RewrittenMarkers) != 2 {
			b.Fatal("expected 2 rewritten markers")
		}
	}
}

func BenchmarkSanitizeCleanSVG(b *testing.B) {
	svg := Sanitize(buildComplexSVG(200)).SVG
	b.SetBytes(int64(len(svg)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := Sanitize(svg)
		if res.Changed {
			b.Fatal("expected clean fast path")
		}
	}
}
