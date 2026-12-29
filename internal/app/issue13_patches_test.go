package app

import (
	"fmt"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/languages"
)

func TestMarkdownStickyScrollPinsHeadings(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Chapter One\n")
	for i := range 8 {
		fmt.Fprintf(&b, "intro line %d\n", i)
	}
	b.WriteString("## Section Alpha\n")
	for i := range 8 {
		fmt.Fprintf(&b, "alpha line %d\n", i)
	}
	b.WriteString("### Deep Detail\n")
	for i := range 40 {
		fmt.Fprintf(&b, "detail line %d\n", i)
	}

	buf := editor.NewBuffer(b.String())
	buf.SetLanguage(languages.Default().For("guide.md"))
	st := &editor.State{
		Buffer: buf,
	}

	tt := ui.NewTester(func() {
		editor.View(st).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 640, 260)
	t.Cleanup(func() { tt.Close() })
	tt.Frame()

	// Scroll deep into "### Deep Detail".
	st.GoTo(editor.Pos{Line: 45})
	tt.Frame()

	// Clicking the top sticky row should jump back to "# Chapter One" (line 0).
	topRow := ui.Point{X: 120, Y: 8}
	tt.ClickAt(topRow)
	tt.Frame()
	if st.ScrollY() != 0 {
		t.Fatalf("expected clicking pinned top Markdown heading to scroll to line 0, got scrollY=%v", st.ScrollY())
	}
}

func TestDiffSplitDragPreservesCumulativeDeltaWithWrap(t *testing.T) {
	var oldB, newB strings.Builder
	for i := range 80 {
		fmt.Fprintf(&oldB, "old line %d with enough text to wrap cleanly across a narrow split pane when resized\n", i)
		fmt.Fprintf(&newB, "new line %d with enough text to wrap cleanly across a narrow split pane when resized\n", i)
	}
	diff := &editor.DiffState{
		Old:          editor.NewBuffer(oldB.String()),
		New:          editor.NewBuffer(newB.String()),
		Layout:       editor.DiffSplit,
		Wrap:         true,
		SplitPercent: 50,
	}

	tt := ui.NewTester(func() {
		editor.DiffView(diff).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 900, 400)
	t.Cleanup(func() { tt.Close() })
	tt.Frame()

	div, ok := tt.AccessByRole(ui.RoleSplitter, "")
	if !ok {
		t.Fatal("missing diff splitter")
	}
	start := div.Bounds.Center()
	startPct := diff.SplitPercent

	// Drag smoothly to the right by +120px across multiple moves without losing deltas.
	tt.Press(start, 0)
	for step := 1; step <= 12; step++ {
		tt.MoveTo(ui.Point{X: start.X + float32(step*10), Y: start.Y})
	}
	tt.Release(ui.Point{X: start.X + 120, Y: start.Y})
	tt.Frame()

	// Width ~900, +120px should move SplitPercent by roughly +13% (not ~1% from lost deltas).
	delta := diff.SplitPercent - startPct
	if delta < 10 || delta > 18 {
		t.Fatalf("diff split drag lost or distorted delta: start=%.2f end=%.2f delta=%.2f", startPct, diff.SplitPercent, delta)
	}
}
