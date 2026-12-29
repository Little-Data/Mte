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
