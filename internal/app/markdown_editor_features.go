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

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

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
	n := len(line)
	if n == 0 {
		return nil
	}

	// Build a quick mask of inline code spans (`...`) so links inside code
	// examples like `[foo](bar.png)` are ignored.
	inCode := make([]bool, n)
	for i := 0; i < n; {
		if line[i] != '`' {
			i++
			continue
		}
		tickStart := i
		for i < n && line[i] == '`' {
			i++
		}
		ticks := i - tickStart
		closeEnd := -1
		for j := i; j < n; {
			if line[j] != '`' {
				j++
				continue
			}
			k := j
			for k < n && line[k] == '`' {
				k++
			}
			if k-j == ticks {
				closeEnd = k
				break
			}
			j = k
		}
		if closeEnd > 0 {
			for k := tickStart; k < closeEnd; k++ {
				inCode[k] = true
			}
			i = closeEnd
		}
	}

	var spans []mdLinkSpan
	addSpan := func(start, end int, dest string) {
		if start < 0 || end <= start || end > n || dest == "" {
			return
		}
		for _, existing := range spans {
			if start < existing.end && end > existing.start {
				return
			}
		}
		spans = append(spans, mdLinkSpan{start: start, end: end, dest: dest})
	}

	// 1. Reference link definition: [label]: dest "optional title"
	if s, e, d, ok := parseMarkdownRefDef(line, inCode); ok {
		addSpan(s, e, d)
	}

	// 2. Inline links and images: [text](dest) and ![alt](dest), including
	// nested image links like [![alt](img.png)](https://example.com).
	for i := 0; i < n-1; i++ {
		if inCode[i] || line[i] != ']' || line[i+1] != '(' {
			continue
		}
		if i > 0 && line[i-1] == '\\' {
			continue
		}
		// Require a matching unescaped '[' earlier on the same line.
		if !hasMatchingOpenBracket(line, inCode, i) {
			continue
		}
		if s, e, d, ok := parseMarkdownParenDest(line, inCode, i+1); ok {
			addSpan(s, e, d)
		}
	}

	// 3. Autolinks: <https://...>, <http://...>, <mailto:...>
	for i := 0; i < n; i++ {
		if inCode[i] || line[i] != '<' {
			continue
		}
		closeIdx := strings.IndexByte(line[i+1:], '>')
		if closeIdx <= 0 {
			continue
		}
		innerStart := i + 1
		innerEnd := innerStart + closeIdx
		inner := line[innerStart:innerEnd]
		if !strings.ContainsAny(inner, " \t\r\n<>") && ui.SafeToOpen(inner) {
			addSpan(innerStart, innerEnd, inner)
			i = innerEnd
		}
	}

	// 4. Bare HTTP(S) URLs outside already-matched spans.
	for i := 0; i < n; i++ {
		if inCode[i] {
			continue
		}
		var prefixLen int
		if strings.HasPrefix(line[i:], "https://") {
			prefixLen = len("https://")
		} else if strings.HasPrefix(line[i:], "http://") {
			prefixLen = len("http://")
		} else {
			continue
		}
		j := i + prefixLen
		parens := 0
		for j < n && !inCode[j] {
			c := line[j]
			if c == ' ' || c == '\t' || c == '\r' || c == '<' || c == '>' || c == '"' || c == '\'' || c == '`' {
				break
			}
			if c == '(' {
				parens++
			} else if c == ')' {
				if parens == 0 {
					break
				}
				parens--
			}
			j++
		}
		for j > i+prefixLen {
			last := line[j-1]
			if last == '.' || last == ',' || last == ';' || last == ':' || last == '!' || last == '?' || last == ']' {
				j--
				continue
			}
			break
		}
		if j > i+prefixLen {
			urlStr := line[i:j]
			if ui.SafeToOpen(urlStr) {
				addSpan(i, j, urlStr)
			}
		}
		i = j
	}

	return spans
}

func hasMatchingOpenBracket(line string, inCode []bool, closeIdx int) bool {
	depth := 0
	for i := closeIdx; i >= 0; i-- {
		if inCode[i] {
			continue
		}
		if i > 0 && line[i-1] == '\\' {
			continue
		}
		switch line[i] {
		case ']':
			depth++
		case '[':
			depth--
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

func parseMarkdownParenDest(line string, inCode []bool, openParen int) (start, end int, dest string, ok bool) {
	n := len(line)
	j := openParen + 1
	for j < n && (line[j] == ' ' || line[j] == '\t') {
		j++
	}
	if j >= n || line[j] == ')' {
		return 0, 0, "", false
	}
	if line[j] == '<' {
		destStart := j + 1
		k := destStart
		for k < n {
			if line[k] == '\\' && k+1 < n {
				k += 2
				continue
			}
			if line[k] == '>' {
				// Ensure a closing ')' follows somewhere on the line.
				if strings.IndexByte(line[k+1:], ')') < 0 {
					return 0, 0, "", false
				}
				d := strings.TrimSpace(line[destStart:k])
				return destStart, k, d, d != ""
			}
			k++
		}
		return 0, 0, "", false
	}

	destStart := j
	parens := 0
	k := j
	for k < n && !inCode[k] {
		c := line[k]
		if c == '\\' && k+1 < n {
			k += 2
			continue
		}
		if c == ' ' || c == '\t' || c == '\r' {
			break
		}
		if c == '(' {
			parens++
		} else if c == ')' {
			if parens == 0 {
				break
			}
			parens--
		}
		k++
	}
	destEnd := k
	if destEnd <= destStart {
		return 0, 0, "", false
	}
	// Verify the parenthesized link actually closes on this line.
	rest := line[destEnd:]
	if parens != 0 || !strings.ContainsRune(rest, ')') {
		return 0, 0, "", false
	}
	return destStart, destEnd, line[destStart:destEnd], true
}

func parseMarkdownRefDef(line string, inCode []bool) (start, end int, dest string, ok bool) {
	n := len(line)
	i := 0
	for i < n && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= n || line[i] != '[' || inCode[i] {
		return 0, 0, "", false
	}
	closeBracket := -1
	for j := i + 1; j < n; j++ {
		if line[j] == '\\' && j+1 < n {
			j++
			continue
		}
		if line[j] == ']' {
			closeBracket = j
			break
		}
		if line[j] == '[' {
			return 0, 0, "", false
		}
	}
	if closeBracket <= i+1 || closeBracket+1 >= n || line[closeBracket+1] != ':' {
		return 0, 0, "", false
	}
	j := closeBracket + 2
	for j < n && (line[j] == ' ' || line[j] == '\t') {
		j++
	}
	if j >= n {
		return 0, 0, "", false
	}
	if line[j] == '<' {
		destStart := j + 1
		k := destStart
		for k < n && line[k] != '>' {
			k++
		}
		if k >= n || k <= destStart {
			return 0, 0, "", false
		}
		return destStart, k, line[destStart:k], true
	}
	destStart := j
	k := j
	for k < n && line[k] != ' ' && line[k] != '\t' && line[k] != '\r' {
		k++
	}
	if k <= destStart {
		return 0, 0, "", false
	}
	return destStart, k, line[destStart:k], true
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

func (a *app) bindEditorFileDrop(el ui.Element, g *editorGroup, d *document) {
	if d == nil || d.edit == nil {
		return
	}
	c := ui.Current()
	var (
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
	updateCaretAt := func(at ui.Point) bool {
		b := el.Bounds()
		local := ui.Point{X: at.X - b.X, Y: at.Y - b.Y}
		if off, ok := d.edit.OffsetAt(local); ok {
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
			clearDrop()
		}
	})
	el.OnDataDragMove(func(_ transfer.Offer, at ui.Point) {
		if !canInsertMarkdown() {
			clearDrop()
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
		if dropActive && hasOffset {
			cr, ok := d.edit.Rect(dropOffset)
			if !ok {
				return
			}
			x := r.X + cr.X
			y := r.Y + cr.Y
			h := max(float32(14), cr.H)
			p.Fill(ui.Rect{X: x - 1, Y: y, W: 2, H: h}, blue, 1)
			return
		}
		if explorerDragging && explorerSide != dropNone {
			p.Fill(explorerSide.preview(r), blue.Alpha(0.2), 0)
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
			b := el.Bounds()
			local := ui.Point{X: at.X - b.X, Y: at.Y - b.Y}
			off, ok := d.edit.OffsetAt(local)
			a.insertDroppedMarkdownFiles(d, drag.paths, off, ok)
			return
		}
		a.openFilesInGroup(g, explorerDropAt(el.Bounds(), at), drag.paths)
	})
	el.OnDataDrop(transfer.DropOptions{
		Formats:    []transfer.Format{transfer.FileList},
		Operations: transfer.Copy | transfer.Move,
	}, func(drop transfer.Drop) {
		insertAt := dropOffset
		useOffset := hasOffset
		clearDrop()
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
