package spatial

import (
	"fmt"
	"io"
	"strings"
)

// PrintSummary writes a compact, scannable per-object verdict table.
func PrintSummary(r Report, w io.Writer) {
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "=== Spatial acceptance summary ===")
	legacy := "PASS"
	if !r.LoudnessOnly {
		legacy = "FAIL"
	}
	strict := "PASS"
	if !r.StrictPass {
		strict = "FAIL"
	}
	fmt.Fprintf(w, "legacy loudness-only rule : %s\n", legacy)
	fmt.Fprintf(w, "strict per-object rule    : %s (%d passed, %d failed)\n",
		strict, r.Passed, r.Failed)

	for _, obj := range r.Objects {
		mark := "OK  "
		if !obj.Pass {
			mark = "BAD "
		}
		div := ""
		if obj.Divergent {
			div = fmt.Sprintf(" DIVERGENT spread=%.2fm", obj.MaxSpread)
		}
		fmt.Fprintf(w, "\n[%s] object %s%s\n", mark, obj.ObjectID, div)
		for _, c := range obj.Checks {
			fmt.Fprintf(w, "  layout %-10s audible=%-5v landed=%-5v | "+
				"angle %6.1f°(%s) dist %5.2fm(%s) spl %5.1fdB(%s) layer(%s)\n",
				c.LayoutName, c.Audible, c.Landed,
				c.AngleDeg, pass(c.AnglePass),
				c.DistErrM, pass(c.DistPass),
				c.SPLErrDB, pass(c.SPLPass),
				layerVerdict(c))
		}
	}
}

func pass(ok bool) string {
	if ok {
		return "ok"
	}
	return "FAIL"
}

func layerVerdict(c CheckResult) string {
	if c.LayerPass {
		return "ok" + noteSuffix(c.LayerNote)
	}
	return "FAIL" + noteSuffix(c.LayerNote)
}

func noteSuffix(note string) string {
	if strings.TrimSpace(note) == "" {
		return ""
	}
	return ": " + note
}
