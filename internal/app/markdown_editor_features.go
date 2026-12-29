package app

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/languages"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/workspace"
)

func isMarkdownLanguage(lang *editor.Language) bool {
	if lang == nil {
		return false
	}
	return lang.Name == "Markdown" || lang.Name == "MDX"
}

func isMarkdownDocument(d *document) bool {
	if d == nil || d.edit == nil {
		return false
	}
	if d.language != nil && isMarkdownLanguage(d.language.Peek()) {
		return true
	}
	ext := strings.ToLower(filepath.Ext(d.path))
	return ext == ".md" || ext == ".markdown" || ext == ".mdx"
}

type mdLinkSpan struct {
	start int // byte offset within line
	end   int // byte offset within line
	dest  string
}

// markdownLinkAt returns the byte range [start, end) and destination of the
// Markdown link, image target, reference definition, autolink, or bare URL
// containing byte offset off in snap. Returns ok=false for plain prose or
// inline code spans so modifier-hover and modifier-click never trigger on
// arbitrary characters.
func markdownLinkAt(snap editor.Snapshot, off int) (start, end int, dest string, ok bool) {
	if off < 0 || off >= snap.Len() {
		return 0, 0, "", false
	}
	line := snap.LineOf(off)
	lineStart := snap.LineStart(line)
	text := snap.Line(line)
	col := off - lineStart
	if col < 0 || col >= len(text) {
		return 0, 0, "", false
	}
	for _, span := range scanMarkdownLineLinks(text) {
		if col >= span.start && col < span.end {
			return lineStart + span.start, lineStart + span.end, span.dest, true
		}
	}
	return 0, 0, "", false
}

// scanMarkdownLineLinks finds clickable link destination spans on a single
// Markdown line while skipping inline backtick code spans.
func scanMarkdownLineLinks(line string) []mdLinkSpan {
	raw := languages.ScanLineLinks(line, true)
	if len(raw) == 0 {
		return nil
	}
	spans := make([]mdLinkSpan, 0, len(raw))
	for _, sp := range raw {
		spans = append(spans, mdLinkSpan{start: sp.Start, end: sp.End, dest: sp.Dest})
	}
	return spans
}

func (a *app) openMarkdownEditorLink(d *document, dest string) {
	dest = strings.TrimSpace(dest)
	if dest == "" {
		return
	}
	c := ui.Current()
	if strings.HasPrefix(dest, "#") {
		a.jumpToMarkdownHeading(d, strings.TrimPrefix(dest, "#"))
		return
	}
	if ui.SafeToOpen(dest) {
		c.OpenURL(dest)
		return
	}
	if d == nil || d.isUntitled() || d.path == "" {
		return
	}
	target, fragment, ok := resolveMarkdownEditorFileLink(a.root.Peek(), filepath.Dir(d.path), dest)
	if !ok {
		c.Toast(os.ErrNotExist.Error())
		return
	}
	line, col := parseFileLinkFragment(fragment)
	if pathutil.Same(target, d.path) {
		if line > 0 {
			d.edit.GoTo(editor.Pos{Line: max(0, line-1), Col: max(0, col-1)})
		} else if fragment != "" {
			a.jumpToMarkdownHeading(d, fragment)
		}
		return
	}
	a.openFile(target, line, col)
}

func resolveMarkdownEditorFileLink(root, dir, dest string) (target, fragment string, ok bool) {
	if target, anchor, found := resolveMarkdownFileLink(root, dir, dest); found {
		return target, anchor, true
	}
	// Fall back for unescaped spaces or workspace-root-relative paths (/foo/bar.png).
	rawPath, frag, _ := strings.Cut(dest, "#")
	if decoded, err := url.PathUnescape(rawPath); err == nil {
		rawPath = decoded
	}
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return "", "", false
	}
	var candidate string
	if strings.HasPrefix(rawPath, "/") && root != "" {
		candidate = filepath.Clean(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(rawPath, "/"))))
	} else if !filepath.IsAbs(rawPath) {
		candidate = filepath.Clean(filepath.Join(dir, filepath.FromSlash(rawPath)))
	} else {
		return "", "", false
	}
	baseRoot := root
	if baseRoot == "" {
		baseRoot = dir
	} else if rel, err := filepath.Rel(baseRoot, dir); err != nil || !filepath.IsLocal(rel) {
		baseRoot = dir
	}
	rel, err := filepath.Rel(baseRoot, candidate)
	if err != nil || !filepath.IsLocal(rel) {
		return "", "", false
	}
	if err := workspace.CheckEntry(baseRoot, workspace.Entry{Path: rel}); err != nil {
		return "", "", false
	}
	info, err := os.Stat(candidate)
	if err != nil || info.IsDir() {
		return "", "", false
	}
	return candidate, frag, true
}

func (a *app) jumpToMarkdownHeading(d *document, anchor string) {
	if d == nil || d.edit == nil || anchor == "" {
		return
	}
	if decoded, err := url.PathUnescape(anchor); err == nil {
		anchor = decoded
	}
	want := markdownHeadingSlug(anchor)
	if want == "" {
		return
	}
	snap := d.buffer.Snapshot()
	for i := range snap.LineCount() {
		s := strings.TrimLeft(snap.Line(i), " ")
		if !strings.HasPrefix(s, "#") {
			continue
		}
		title := strings.TrimSpace(strings.TrimLeft(s, "#"))
		if markdownHeadingSlug(title) == want {
			d.edit.GoTo(editor.Pos{Line: i})
			return
		}
	}
}

func markdownHeadingSlug(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_' || unicode.IsSpace(r):
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}

// --- Smart Shift+Drag File Drop into Markdown Editor ---

var markdownImageExts = []string{
	".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg",
	".bmp", ".ico", ".avif", ".tif", ".tiff", ".heic", ".heif",
}

func isMarkdownImageExt(path string) bool {
	return slices.Contains(markdownImageExts, strings.ToLower(filepath.Ext(path)))
}

func formatMarkdownLinkDest(dest string) string {
	if strings.ContainsAny(dest, " \t()") {
		return "<" + dest + ">"
	}
	return dest
}

func formatMarkdownFileSnippet(relPath string) string {
	relPath = filepath.ToSlash(relPath)
	dest := formatMarkdownLinkDest(relPath)
	if isMarkdownImageExt(relPath) {
		return fmt.Sprintf("![alt text](%s)", dest)
	}
	return fmt.Sprintf("[%s](%s)", filepath.Base(relPath), dest)
}

// explorerFileDrag carries workspace entries dragged from the Explorer tree.
// entries holds top-level dragged files and folders for Explorer moves/copies;
// paths holds non-directory full paths for editor and Markdown drops.
type explorerFileDrag struct {
	root    string
	entries []workspace.Entry
	paths   []string
}

// editorDropOffsetAt maps window pointer coordinates at to a byte offset in ed.
// When the pointer sits in the margin or below the last line of text, it falls
// back cleanly to the clamped line/EOF offset instead of losing the drop point.
func editorDropOffsetAt(ed *editor.State, el ui.Element, at ui.Point) (int, bool) {
	if ed == nil || ed.Buffer == nil {
		return 0, false
	}
	b := el.Bounds()
	local := ui.Point{X: at.X - b.X, Y: at.Y - b.Y}
	if off, ok := ed.OffsetAt(local); ok {
		return off, true
	}
	if b.W > 2 && b.H > 2 {
		clamped := ui.Point{
			X: min(max(local.X, 1), b.W-2),
			Y: min(max(local.Y, 1), b.H-2),
		}
		if off, ok := ed.OffsetAt(clamped); ok {
			return off, true
		}
	}
	snap := ed.Buffer.Snapshot()
	if snap.Len() == 0 || local.Y <= 0 {
		return 0, true
	}
	if lr, ok := ed.Rect(snap.Len()); ok && local.Y >= lr.Y {
		return snap.Len(), true
	}
	return 0, false
}

func (a *app) bindEditorFileDrop(el ui.Element, g *editorGroup, d *document) {
	if d == nil || d.edit == nil {
		return
	}
	c := ui.Current()
	var (
		externalHover    bool
		dropActive       bool
		dropOffset       int
		hasOffset        bool
		explorerDragging bool
		explorerAt       ui.Point
		explorerSide     editorDrop
	)
	clearDrop := func() {
		if dropActive || hasOffset {
			dropActive, hasOffset = false, false
			el.Repaint()
		}
	}
	clearAll := func() {
		changed := externalHover || dropActive || hasOffset || explorerDragging || explorerSide != dropNone
		externalHover = false
		dropActive, hasOffset = false, false
		explorerDragging = false
		explorerSide = dropNone
		if changed {
			el.Repaint()
		}
	}
	ui.Watch(c.WindowActive().Get, func(active, _ bool) {
		if !active {
			clearAll()
		}
	})
	updateCaretAt := func(at ui.Point) bool {
		if off, ok := editorDropOffsetAt(d.edit, el, at); ok {
			if !dropActive || !hasOffset || dropOffset != off {
				dropActive, hasOffset, dropOffset = true, true, off
				el.Repaint()
			}
			return true
		}
		clearDrop()
		return false
	}
	canInsertMarkdown := func() bool {
		return c.Modifiers()&ui.Shift != 0 && isMarkdownDocument(d) && !d.edit.ReadOnly
	}
	updateExplorerHover := func(at ui.Point) {
		explorerAt = at
		if canInsertMarkdown() {
			if explorerSide != dropNone {
				explorerSide = dropNone
				el.Repaint()
			}
			updateCaretAt(at)
			return
		}
		clearDrop()
		side := explorerDropAt(el.Bounds(), at)
		if explorerSide != side {
			explorerSide = side
			el.Repaint()
		}
	}
	el.OnDataDragOver(func(_ transfer.Offer, over bool) {
		if !over {
			if externalHover {
				externalHover = false
				el.Repaint()
			}
			clearDrop()
			return
		}
		if !externalHover {
			externalHover = true
			el.Repaint()
		}
	})
	el.OnDataDragMove(func(_ transfer.Offer, at ui.Point) {
		if !externalHover {
			externalHover = true
			el.Repaint()
		}
		if !canInsertMarkdown() {
			clearDrop()
			el.Repaint()
			return
		}
		updateCaretAt(at)
	})
	el.OnDropOperation(func(drag explorerFileDrag, _ transfer.Offer) transfer.Operation {
		if len(drag.paths) == 0 {
			return transfer.None
		}
		if explorerDragging {
			updateExplorerHover(explorerAt)
		}
		if canInsertMarkdown() {
			return transfer.Copy
		}
		return transfer.Move
	})
	el.OnDragOver(func(_ explorerFileDrag, over bool) {
		if !over {
			if explorerDragging || explorerSide != dropNone {
				explorerDragging = false
				explorerSide = dropNone
				el.Repaint()
			}
			clearDrop()
			return
		}
		explorerDragging = true
	})
	el.OnDragMove(func(_ explorerFileDrag, at ui.Point) {
		explorerDragging = true
		updateExplorerHover(at)
	})
	el.DrawOver(func(p *ui.Painter, r ui.Rect) {
		drawDropPill := func(label string) {
			if label == "" || r.W < 80 || r.H < 40 {
				return
			}
			layout := p.ShapeText(label, s.Of(s.FontSize(12), s.FontWeight(s.Medium)), max(0, r.W-36))
			pillW := layout.Width + 20
			pillH := layout.Height + 10
			pillX := r.X + max(8, (r.W-pillW)/2)
			pillY := r.Y + 10
			pillRect := ui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}
			pal := ui.Untrack(a.currentPalette)
			pillBG := pal.tooltipBG
			pillBorder := pal.tooltipBorder
			if !pillBG.IsSet() {
				pillBG = pal.panelBG
			}
			p.Fill(pillRect, pillBG, 6)
			if pillBorder.IsSet() {
				p.Border(pillRect, pillBorder, 1, 6)
			}
			p.Text(layout, pillX+10, pillY+5, ink)
		}
		if dropActive && hasOffset {
			if cr, ok := d.edit.Rect(dropOffset); ok {
				x := r.X + cr.X
				y := r.Y + cr.Y
				h := max(float32(14), cr.H)
				p.Fill(ui.Rect{X: x - 1, Y: y, W: 2, H: h}, blue, 1)
				p.Fill(ui.Rect{X: x - 3, Y: y - 1, W: 6, H: 2}, blue, 1)
				p.Fill(ui.Rect{X: x - 3, Y: y + h - 1, W: 6, H: 2}, blue, 1)
			}
			drawDropPill(loc.EditorDropInsertLink())
			return
		}
		if externalHover {
			p.Fill(r, blue.Alpha(0.06), 0)
			if r.W > 4 && r.H > 4 {
				p.Border(ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}, blue.Alpha(0.55), 1.5, 4)
			}
			if isMarkdownDocument(d) && !d.edit.ReadOnly {
				drawDropPill(loc.EditorDropOpenOrInsert())
			} else {
				drawDropPill(loc.EditorDropOpenFile())
			}
			return
		}
		if explorerDragging && explorerSide != dropNone {
			p.Fill(explorerSide.preview(r), blue.Alpha(0.2), 0)
			if isMarkdownDocument(d) && !d.edit.ReadOnly {
				drawDropPill(loc.EditorDropOpenOrInsert())
			}
		}
	})
	el.OnDrop(func(drag explorerFileDrag, at ui.Point) {
		explorerDragging = false
		explorerSide = dropNone
		clearDrop()
		el.Repaint()
		if len(drag.paths) == 0 {
			return
		}
		if canInsertMarkdown() {
			off, ok := editorDropOffsetAt(d.edit, el, at)
			a.insertDroppedMarkdownFiles(d, drag.paths, off, ok)
			return
		}
		a.openFilesInGroup(g, explorerDropAt(el.Bounds(), at), drag.paths)
	})
	el.OnDataDrop(transfer.DropOptions{
		Formats:         []transfer.Format{transfer.FileList},
		Operations:      transfer.Copy,
		HideSystemBadge: true,
	}, func(drop transfer.Drop) {
		insertAt := dropOffset
		useOffset := hasOffset
		externalHover = false
		clearDrop()
		el.Repaint()
		files, err := drop.Data.Files()
		if err != nil || len(files) == 0 {
			return
		}
		if canInsertMarkdown() {
			a.insertDroppedMarkdownFiles(d, files, insertAt, useOffset)
			return
		}
		a.openPath(files[0])
	})
}

func (a *app) openFilesInGroup(g *editorGroup, side editorDrop, paths []string) {
	if len(paths) == 0 {
		return
	}
	root := a.root.Peek()
	dest := g
	if dest == nil || !slices.Contains(a.tabs.layout.Peek().groups(), dest) {
		dest = a.tabs.active.Peek()
	}
	if side != dropNone && side != dropCenter && dest != nil && dest.current() != nil {
		dest = a.addEditorGroup(dest, side)
	}
	if dest == nil {
		for _, p := range paths {
			a.openPath(p)
		}
		return
	}
	var step func(int)
	step = func(i int) {
		if i >= len(paths) || a.root.Peek() != root {
			return
		}
		path := filepath.Clean(paths[i])
		place := func(d *document) {
			if a.root.Peek() != root {
				return
			}
			if d != nil {
				if !slices.Contains(a.tabs.layout.Peek().groups(), dest) {
					dest = a.tabs.active.Peek()
				}
				if dest != nil {
					a.selectGroup(dest)
					if existing := dest.viewOf(d); existing != nil {
						existing.preview.Set(false)
						a.activate(dest, slices.Index(dest.tabs.Peek(), existing), 0, 0)
					} else {
						a.addTab(d, 0, 0, false, nil)
					}
				}
			}
			step(i + 1)
		}
		for _, d := range a.tabs.Peek() {
			if d.diff == nil && !d.isGitPreview() && !d.isUntitled() && pathutil.Same(d.path, path) {
				if dest.viewOf(d) != nil {
					place(d)
				} else {
					place(a.copyView(d))
				}
				return
			}
		}
		targetID := a.resolveEditorForPath(path)
		a.readDocument(path, fileOpen{editorID: targetID, loaded: place}, "", nil)
	}
	step(0)
}

func (a *app) insertDroppedMarkdownFiles(d *document, paths []string, dropOffset int, useOffset bool) {
	if d == nil || d.edit == nil || d.edit.ReadOnly || len(paths) == 0 {
		return
	}
	c := ui.Current()
	docPath := d.path
	untitled := d.isUntitled()
	docDir := ""
	if !untitled && docPath != "" {
		docDir = filepath.Dir(docPath)
	}
	targetPos := d.edit.Cursor()
	if useOffset {
		targetPos = dropOffset
	}
	root := a.root.Peek()

	go func() {
		snippets, copied, err := prepareDroppedMarkdownFiles(root, docDir, paths)
		c.Post(func() {
			if err != nil {
				c.Toast(err.Error())
				return
			}
			if len(snippets) == 0 || d.edit == nil || d.edit.ReadOnly || !slices.Contains(a.tabs.Peek(), d) {
				return
			}
			pos := min(max(0, targetPos), d.buffer.Len())
			text := strings.Join(snippets, "\n")
			d.edit.SetSelections(editor.Selection{Anchor: pos, Head: pos})
			d.edit.Insert(text)
			if copied && root != "" && pathInside(docDir, root) {
				a.treeRefresh.Update(func(n int) int { return n + 1 })
				a.readGit()
			}
		})
	}()
}

// prepareDroppedMarkdownFiles formats dropped files as Markdown image/link
// snippets. Files already inside docDir or within the same workspace root as
// docDir use relative paths without copying; external files are copied into
// docDir using unique filenames to avoid overwriting existing files.
func prepareDroppedMarkdownFiles(root, docDir string, paths []string) (snippets []string, copied bool, err error) {
	for _, src := range paths {
		src = strings.TrimSpace(src)
		if src == "" {
			continue
		}
		info, statErr := os.Stat(src)
		if statErr != nil || info.IsDir() {
			continue
		}
		if docDir == "" {
			if root != "" && pathInside(src, root) {
				if rel, relErr := filepath.Rel(root, src); relErr == nil {
					snippets = append(snippets, formatMarkdownFileSnippet(rel))
					continue
				}
			}
			snippets = append(snippets, formatMarkdownFileSnippet(src))
			continue
		}
		if rel, relErr := filepath.Rel(docDir, src); relErr == nil {
			if filepath.IsLocal(rel) || (root != "" && pathInside(docDir, root) && pathInside(src, root)) {
				snippets = append(snippets, formatMarkdownFileSnippet(rel))
				continue
			}
		}
		dst, copyErr := copyFileUnique(src, docDir)
		if copyErr != nil {
			return nil, copied, copyErr
		}
		copied = true
		snippets = append(snippets, formatMarkdownFileSnippet(filepath.Base(dst)))
	}
	return snippets, copied, nil
}

// copyFileUnique copies src into dstDir without overwriting an existing file.
// If basename already exists, it appends -1, -2, ... before the extension.
func copyFileUnique(src, dstDir string) (string, error) {
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Base(src)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()

	var (
		out *os.File
		dst string
	)
	for i := 0; i < 10_000; i++ {
		name := base
		if i > 0 {
			name = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		candidate := filepath.Join(dstDir, name)
		f, openErr := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if openErr != nil {
			if os.IsExist(openErr) {
				continue
			}
			return "", openErr
		}
		out, dst = f, candidate
		break
	}
	if out == nil {
		return "", fmt.Errorf("could not allocate unique filename for %s", base)
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return "", closeErr
	}
	return dst, nil
}
