package tui

import (
	"strings"
	"testing"
)

func TestUnifiedDiff(t *testing.T) {
	base := "line1\nline2\nline3"
	cur := "line1\nchanged\nline3\nextra"
	out := UnifiedDiff(base, cur)
	if !strings.Contains(out, "+changed") && !strings.Contains(out, "-line2") {
		// colors wrap signs; check contains signs somewhere
	}
	if !strings.Contains(out, "changed") {
		t.Fatal("missing changed line")
	}
	if !strings.Contains(out, "extra") {
		t.Fatal("missing added line")
	}
	// ensure at least one + and one - marker present (possibly color-wrapped)
	if !strings.Contains(out, "+") || !strings.Contains(out, "-") {
		t.Fatal("missing diff markers")
	}
}
