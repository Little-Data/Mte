package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestMarkdownLinkAtParsing(t *testing.T) {
	src := strings.Join([]string{
		`普通文本与 English words 都不应触发链接`,
		`![alt text](925370-20250113105240994-1526114762.png)`,
		`查看 [指南](docs/guide.md#L12) 和 [![logo](img/logo.png)](https://example.com/home)`,
		`![pic](<assets/my photo (1).png> "title")`,
		`[ref]: ./notes.md`,
		`自动链接 <https://example.com/a> 与裸链接 https://en.wikipedia.org/wiki/Foo_(bar).`,
		"行内代码 `![alt](fake.png)` 与 `https://ignored.example.com` 不应触发",
	}, "\n")
	buf := editor.NewBuffer(src)
	snap := buf.Snapshot()

	mustMatch := func(needle, wantDest string) {
		t.Helper()
		idx := strings.Index(src, needle)
		if idx < 0 {
			t.Fatalf("missing test substring %q", needle)
		}
		for _, off := range []int{idx, idx + len(needle)/2, idx + len(needle) - 1} {
			s, e, dest, ok := markdownLinkAt(snap, off)
			if !ok || dest != wantDest || src[s:e] != wantDest {
				t.Fatalf("markdownLinkAt(%q @ %d) = (%d,%d,%q,%v), want dest %q", needle, off, s, e, dest, ok, wantDest)
			}
		}
	}
	mustNotMatch := func(needle string) {
		t.Helper()
		idx := strings.Index(src, needle)
		if idx < 0 {
			t.Fatalf("missing test substring %q", needle)
		}
		if s, e, dest, ok := markdownLinkAt(snap, idx+len(needle)/2); ok {
			t.Fatalf("expected no link at %q, got (%d,%d,%q)", needle, s, e, dest)
		}
	}

	mustMatch("925370-20250113105240994-1526114762.png", "925370-20250113105240994-1526114762.png")
	mustMatch("docs/guide.md#L12", "docs/guide.md#L12")
	mustMatch("img/logo.png", "img/logo.png")
	mustMatch("https://example.com/home", "https://example.com/home")
	mustMatch("assets/my photo (1).png", "assets/my photo (1).png")
	mustMatch("./notes.md", "./notes.md")
	mustMatch("https://example.com/a", "https://example.com/a")
	mustMatch("https://en.wikipedia.org/wiki/Foo_(bar)", "https://en.wikipedia.org/wiki/Foo_(bar)")

	mustNotMatch("普通文本")
	mustNotMatch("English")
	mustNotMatch("alt text")
	mustNotMatch("fake.png")
	mustNotMatch("ignored.example.com")
}

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 20, G: 180, B: 90, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMarkdownEditorLinkClickOnlyOnRealLinks(t *testing.T) {
	root := t.TempDir()
	writeTestPNG(t, filepath.Join(root, "pic.png"))
	write(t, root, "other.md", "# Other\n")
	mdText := strings.Join([]string{
		"Plain word here",
		"![alt text](pic.png)",
		"[Go to other](other.md)",
		"[Jump](#target-heading)",
		"",
		"## Target Heading",
		"done",
	}, "\n")
	write(t, root, "index.md", mdText)

	a, tt := testApp(t, root)
	until(t, tt, func() bool { return tt.HasExactText("index.md") })
	click(t, tt, "index.md")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "index.md" })
	d := a.current()
	d.preview.Set(false)
	tt.Frame()

	pointFor := func(needle string) ui.Point {
		t.Helper()
		off := strings.Index(d.buffer.String(), needle)
		if off < 0 {
			t.Fatalf("missing %q in buffer", needle)
		}
		r, ok := d.edit.Rect(off + len(needle)/2)
		if !ok {
			t.Fatalf("missing rect for %q", needle)
		}
		box := a.activeEditor().Bounds()
		return ui.Point{X: box.X + r.X + 2, Y: box.Y + r.Y + r.H/2}
	}
	clickOffsetWithMod := func(needle string) {
		t.Helper()
		pt := pointFor(needle)
		tt.HoldModifiers(ui.Cmd)
		tt.MoveTo(pt)
		tt.Press(pt, ui.Cmd)
		tt.Release(pt)
		tt.HoldModifiers(0)
		tt.Frame()
	}

	// Holding Cmd/Ctrl over plain prose must NOT show a pointer link cursor,
	// while holding Cmd/Ctrl over pic.png MUST show CursorPointer.
	tt.HoldModifiers(ui.Cmd)
	tt.MoveTo(pointFor("Plain"))
	if got := tt.Cursor(); got == s.CursorPointer {
		t.Fatalf("expected non-link cursor on plain Markdown word, got %v", got)
	}
	tt.MoveTo(pointFor("pic.png"))
	if got := tt.Cursor(); got != s.CursorPointer {
		t.Fatalf("expected pointer link cursor on pic.png link, got %v", got)
	}
	tt.HoldModifiers(0)

	// Cmd/Ctrl+click on plain prose must NOT trigger Go To Definition or quick open.
	clickOffsetWithMod("Plain")
	if a.quick.open.Peek() {
		t.Fatal("Cmd/Ctrl+click on plain Markdown word should not open symbol picker")
	}
	if a.current().title() != "index.md" {
		t.Fatalf("unexpected active tab after clicking plain text: %q", a.current().title())
	}

	// Cmd/Ctrl+click on #target-heading jumps to the matching heading line.
	clickOffsetWithMod("#target-heading")
	if got := d.edit.CursorPos().Line; got != 5 {
		t.Fatalf("anchor jump moved cursor to line %d, want 5", got)
	}

	// Cmd/Ctrl+click on pic.png opens the image preview tab.
	clickOffsetWithMod("pic.png")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "pic.png" })

	// Switch back to index.md and Cmd/Ctrl+click on other.md.
	click(t, tt, "index.md")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "index.md" })
	clickOffsetWithMod("other.md")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "other.md" })
}

func TestPrepareDroppedMarkdownFiles(t *testing.T) {
	docDir := t.TempDir()
	extDir := t.TempDir()

	extImg := filepath.Join(extDir, "demo.gif")
	if err := os.WriteFile(extImg, []byte("GIF89a"), 0o644); err != nil {
		t.Fatal(err)
	}
	extDoc := filepath.Join(extDir, "spec.pdf")
	if err := os.WriteFile(extDoc, []byte("%PDF"), 0o644); err != nil {
		t.Fatal(err)
	}
	localImg := filepath.Join(docDir, "assets", "my photo (1).png")
	writeTestPNG(t, localImg)

	// First drop copies external files into docDir and keeps in-dir file relative.
	snippets, copied, err := prepareDroppedMarkdownFiles(docDir, []string{extImg, localImg, extDoc})
	if err != nil {
		t.Fatal(err)
	}
	if !copied {
		t.Fatal("expected external files to be copied")
	}
	want := []string{
		"![alt text](demo.gif)",
		"![alt text](<assets/my photo (1).png>)",
		"[spec.pdf](spec.pdf)",
	}
	if strings.Join(snippets, "\n") != strings.Join(want, "\n") {
		t.Fatalf("snippets = %v, want %v", snippets, want)
	}
	if _, err := os.Stat(filepath.Join(docDir, "demo.gif")); err != nil {
		t.Fatalf("demo.gif was not copied to docDir: %v", err)
	}

	// Second drop of the same external filename allocates a unique suffix without overwriting.
	snippets2, copied2, err := prepareDroppedMarkdownFiles(docDir, []string{extImg})
	if err != nil || !copied2 {
		t.Fatalf("second copy failed: copied=%v err=%v", copied2, err)
	}
	if len(snippets2) != 1 || snippets2[0] != "![alt text](demo-1.gif)" {
		t.Fatalf("collision snippets = %v, want [![alt text](demo-1.gif)]", snippets2)
	}
	if _, err := os.Stat(filepath.Join(docDir, "demo-1.gif")); err != nil {
		t.Fatalf("demo-1.gif not created: %v", err)
	}
}

func TestMarkdownInsertDroppedFilesUndoable(t *testing.T) {
	root := t.TempDir()
	extDir := t.TempDir()
	extPNG := filepath.Join(extDir, "shot.png")
	writeTestPNG(t, extPNG)
	write(t, root, "post.md", "# Title\n\nBody\n")

	a := newApp(root)
	var ctx *ui.Context
	tt := ui.NewTester(func() {
		ctx = ui.Current()
		a.view()
	}, 1050, 680)
	t.Cleanup(func() { tt.Close() })

	until(t, tt, func() bool { return tt.HasExactText("post.md") })
	click(t, tt, "post.md")
	until(t, tt, func() bool { return a.current() != nil && a.current().title() == "post.md" })
	d := a.current()
	tt.Frame()

	// Insert at the blank line (line 1, offset 8).
	insertAt := d.buffer.Offset(editor.Pos{Line: 1})
	ctx.Post(func() {
		a.insertDroppedMarkdownFiles(d, []string{extPNG}, insertAt, true)
	})
	until(t, tt, func() bool { return strings.Contains(d.buffer.String(), "![alt text](shot.png)") })

	if got := d.buffer.String(); got != "# Title\n![alt text](shot.png)\nBody\n" {
		t.Fatalf("unexpected buffer after drop insert: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "shot.png")); err != nil {
		t.Fatalf("dropped image was not copied beside post.md: %v", err)
	}

	// Insertion must be cleanly undoable with a single Undo.
	d.edit.Run(editor.Undo)
	tt.Frame()
	if got := d.buffer.String(); got != "# Title\n\nBody\n" {
		t.Fatalf("undo after drop insert left %q", got)
	}
}
