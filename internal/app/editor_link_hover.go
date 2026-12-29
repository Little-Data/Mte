package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/languages"
	"mte/internal/loc"
)

const (
	editorHoverImageMaxW float32 = 340
	editorHoverImageMaxH float32 = 220
)

type editorLinkInfo struct {
	start    int
	end      int
	dest     string
	isImage  bool
	markdown bool
}

func isHoverPreviewImageDest(dest string) bool {
	dest = strings.TrimSpace(dest)
	if dest == "" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(dest), "data:image/") {
		return true
	}
	if u, err := url.Parse(dest); err == nil {
		scheme := strings.ToLower(u.Scheme)
		if scheme == "http" || scheme == "https" {
			return isImagePath(u.Path)
		}
		if scheme == "" && u.Host == "" && u.Path != "" {
			return isImagePath(u.Path)
		}
	}
	rawPath, _, _ := strings.Cut(dest, "#")
	rawPath, _, _ = strings.Cut(rawPath, "?")
	if decoded, err := url.PathUnescape(rawPath); err == nil {
		rawPath = decoded
	}
	return isImagePath(strings.TrimSpace(rawPath))
}

func editorLinkAt(snap editor.Snapshot, off int, markdown bool) (editorLinkInfo, bool) {
	if off < 0 || off >= snap.Len() {
		return editorLinkInfo{}, false
	}
	line := snap.LineOf(off)
	lineStart := snap.LineStart(line)
	text := snap.Line(line)
	col := off - lineStart
	if col < 0 || col >= len(text) {
		return editorLinkInfo{}, false
	}
	for _, span := range languages.ScanLineLinks(text, markdown) {
		if col >= span.Start && col < span.End {
			if !markdown && !ui.SafeToOpen(span.Dest) {
				continue
			}
			isImg := (markdown && span.IsImage) || isHoverPreviewImageDest(span.Dest)
			return editorLinkInfo{
				start:    lineStart + span.Start,
				end:      lineStart + span.End,
				dest:     span.Dest,
				isImage:  isImg,
				markdown: markdown,
			}, true
		}
	}
	return editorLinkInfo{}, false
}

func urlLinkAt(snap editor.Snapshot, off int) (start, end int, dest string, ok bool) {
	info, found := editorLinkAt(snap, off, false)
	if !found {
		return 0, 0, "", false
	}
	return info.start, info.end, info.dest, true
}

func (a *app) openEditorLink(d *document, info editorLinkInfo) {
	if info.markdown {
		a.openMarkdownEditorLink(d, info.dest)
		return
	}
	if ui.SafeToOpen(info.dest) {
		ui.Current().OpenURL(info.dest)
	}
}

func followLinkShortcutText() string {
	if runtime.GOOS == "darwin" {
		return loc.EditorLinkShortcutMac()
	}
	return loc.EditorLinkShortcutOther()
}

func (a *app) editorFollowLinkRow(d *document, info editorLinkInfo) {
	ui.Row().Style(fixedRow, s.Gap(5)).Children(func() {
		ui.ButtonBase().Label(loc.EditorFollowLink()).KeepFocus().
			Style(s.Padding(0), s.Background(s.Transparent), s.Cursor(s.CursorPointer)).
			OnClick(func() {
				d.hideManagedHover()
				a.openEditorLink(d, info)
			}).Children(func() {
			ui.Text(loc.EditorFollowLink()).Style(
				s.FontSize(12), a.fg(tpLink), s.NoWrap(true),
			)
		})
		ui.Text(fmt.Sprintf("(%s)", followLinkShortcutText())).
			Style(s.FontSize(12), s.TextColor(muted), s.NoWrap(true))
	})
}

func imageSourceNaturalSize(src ui.ImageSource) (float32, float32) {
	switch v := src.(type) {
	case *ui.Bitmap:
		if v != nil {
			w, h := v.Size()
			return float32(w), float32(h)
		}
	case *ui.SVG:
		if v != nil {
			return v.Size()
		}
	}
	return 0, 0
}

func fitHoverImageSize(natW, natH float32) (float32, float32) {
	if natW <= 0 || natH <= 0 {
		return 180, 120
	}
	scale := min(editorHoverImageMaxW/natW, editorHoverImageMaxH/natH, 1)
	w := max(float32(24), natW*scale)
	h := max(float32(24), natH*scale)
	return w, h
}

type hoverImageState struct {
	loading bool
	src     ui.ImageSource
	err     error
}

func (a *app) showEditorImageHover(c *ui.Context, d *document, req editor.HoverRequest) bool {
	if d == nil || d.edit == nil || d.buffer == nil {
		return false
	}
	if req.Version != d.buffer.Version() {
		return false
	}
	info, ok := editorLinkAt(d.buffer.Snapshot(), req.Offset, isMarkdownDocument(d))
	if !ok || !info.isImage {
		return false
	}
	hc := d.ensureHoverController()
	byPointer := hc.isPointerHover(d, req.Offset)

	root := a.root.Peek()
	dir := root
	if !d.isUntitled() && d.path != "" {
		dir = filepath.Dir(d.path)
	}
	previewRoot := root
	if previewRoot == "" {
		previewRoot = dir
	}
	trusted := ui.Untrack(func() bool { return a.isWorkspaceTrustedReactive(previewRoot) })

	// Normalize workspace-root-relative paths (/foo/bar.png) and decoded spaces
	// for local Markdown images while keeping markdownImageCache's security checks.
	loadDest := info.dest
	if info.markdown && !strings.HasPrefix(strings.ToLower(loadDest), "http://") &&
		!strings.HasPrefix(strings.ToLower(loadDest), "https://") &&
		!strings.HasPrefix(strings.ToLower(loadDest), "data:") {
		if target, _, found := resolveMarkdownEditorFileLink(root, dir, info.dest); found && isImagePath(target) {
			if rel, err := filepath.Rel(dir, target); err == nil {
				loadDest = filepath.ToSlash(rel)
			}
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cache := newMarkdownImageCache(ctx, root, dir)
	cache.shared = a.mdImages
	if a.markdownClient != nil {
		cache.client = a.markdownClient
	}
	cache.allowRemote = trusted

	var initial hoverImageState
	if src := cache.peek(loadDest); src != nil {
		cancel()
		initial = hoverImageState{src: src}
	} else {
		initial = hoverImageState{loading: true}
	}
	state := ui.NewSignal(initial)

	if initial.loading {
		docVer := req.Version
		go func() {
			defer cancel()
			src, err := cache.load(loadDest)
			c.Post(func() {
				if d.edit == nil || d.buffer == nil || d.buffer.Version() != docVer || !slices.Contains(a.tabs.Peek(), d) {
					return
				}
				state.Set(hoverImageState{src: src, err: err})
			})
		}()
	}

	d.showManagedHover(info.start, info.end, "", func() {
		ui.OnCleanup(cancel)
		ui.Column().Style(s.MaxWidth(editorHoverImageMaxW), s.Gap(6)).Children(func() {
			ui.DynamicOn(state.Get, func(st hoverImageState) {
				switch {
				case st.loading:
					ui.Row().Style(fixedRow, s.Padding(4, 2), s.Gap(8)).Children(func() {
						ui.Text(loc.EditorImageHoverLoading()).Style(s.FontSize(12), s.TextColor(muted))
					})
				case st.err != nil:
					msg := loc.EditorImageHoverFailed()
					if errors.Is(st.err, errRemoteImagesBlocked) {
						msg = loc.EditorImageHoverBlocked()
					}
					ui.Row().Style(fixedRow, s.Padding(2, 0), s.Gap(6)).Children(func() {
						icon(confirmWarningIcon, 14).Style(s.TextColor(s.Palette.Warning))
						ui.Text(msg).Style(s.FontSize(12), s.TextColor(muted))
					})
				case st.src != nil:
					natW, natH := imageSourceNaturalSize(st.src)
					dispW, dispH := fitHoverImageSize(natW, natH)
					ui.Column().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
						box := ui.Box().Style(
							s.Width(dispW), s.Height(dispH),
							s.Radius(3), s.Overflow(s.Clip),
							s.Align(s.Center), s.Justify(s.Center),
						).Draw(func(p *ui.Painter, r ui.Rect) {
							drawImageCheckerboard(p, r)
						})
						box.Children(func() {
							switch img := st.src.(type) {
							case *ui.Bitmap:
								ui.Image(img).Fit(ui.Contain).Label(info.dest).
									Style(s.Width(dispW), s.Height(dispH))
							case *ui.SVG:
								ui.Image(img).Fit(ui.Contain).Label(info.dest).
									Style(s.Width(dispW), s.Height(dispH))
							}
						})
						if natW > 0 && natH > 0 {
							ui.Text(fmt.Sprintf("%d × %d px", int(natW+0.5), int(natH+0.5))).
								Style(s.FontSize(11), s.TextColor(muted))
						}
					})
				}
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), a.bg(tpHoverCardDivider))
			a.editorFollowLinkRow(d, info)
		})
	}, byPointer, false)
	return true
}

func (a *app) showEditorLinkHover(d *document, req editor.HoverRequest) bool {
	if d == nil || d.edit == nil || d.buffer == nil {
		return false
	}
	if req.Version != d.buffer.Version() {
		return false
	}
	info, ok := editorLinkAt(d.buffer.Snapshot(), req.Offset, isMarkdownDocument(d))
	if !ok {
		return false
	}
	hc := d.ensureHoverController()
	byPointer := hc.isPointerHover(d, req.Offset)
	d.showManagedHover(info.start, info.end, "", func() {
		a.editorFollowLinkRow(d, info)
	}, byPointer, false)
	return true
}

func tokenKindAtLineCol(toks []editor.Token, col int) (editor.TokenKind, int) {
	prev := 0
	for _, tok := range toks {
		if col >= prev && col < tok.End {
			return tok.Kind, tok.End
		}
		prev = tok.End
	}
	return editor.TokenText, col + 1
}

func semanticTokenAtOffset(sem []editor.SemanticToken, off int) (editor.TokenKind, int, bool) {
	if len(sem) == 0 {
		return editor.TokenText, 0, false
	}
	lo, hi := 0, len(sem)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if sem[mid].End <= off {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(sem) && off >= sem[lo].Start && off < sem[lo].End {
		return sem[lo].Kind, sem[lo].End, true
	}
	return editor.TokenText, 0, false
}

func drawEditorLinkSpanByTokens(
	p *ui.Painter,
	ed *editor.State,
	ct *editor.Theme,
	text string,
	lineStart int,
	r ui.Rect,
	spStart, spEnd int,
	toks []editor.Token,
	semToks []editor.SemanticToken,
) {
	pos := spStart
	for pos < spEnd {
		kind := editor.TokenText
		segEnd := spEnd
		if k, endOff, ok := semanticTokenAtOffset(semToks, lineStart+pos); ok {
			kind = k
			segEnd = min(spEnd, endOff-lineStart)
		} else if len(toks) > 0 {
			k, tokEnd := tokenKindAtLineCol(toks, pos)
			kind = k
			segEnd = min(spEnd, tokEnd)
		}
		if segEnd <= pos {
			segEnd = pos + 1
		}
		var col s.Color
		if ct != nil {
			col = ct.TokenColor(kind)
		}
		if !col.IsSet() {
			col = s.LightDark(s.Hex("#1f2328"), s.Hex("#e6edf3"))
		}
		drawEditorLinkUnderlineSpan(p, ed, text, lineStart, r, pos, segEnd, col)
		pos = segEnd
	}
}

func drawEditorLinkUnderlineSpan(p *ui.Painter, ed *editor.State, text string, lineStart int, r ui.Rect, start, end int, col s.Color) {
	if end <= start {
		return
	}
	sr, ok1 := ed.Rect(lineStart + start)
	er, ok2 := ed.Rect(lineStart + end)
	if !ok1 || !ok2 {
		return
	}
	if sr.Y == er.Y {
		if w := er.X - sr.X; w > 0 {
			p.Fill(ui.Rect{X: r.X + sr.X, Y: r.Y + sr.Y + sr.H - 2, W: w, H: 1}, col, 0)
		}
		return
	}
	// Soft-wrapped link spanning multiple visual rows: draw one underline per row.
	rowStart := sr
	prevRect := sr
	for off := start; off < end; {
		_, sz := utf8.DecodeRuneInString(text[off:end])
		if sz <= 0 {
			sz = 1
		}
		nextOff := off + sz
		nr, ok := ed.Rect(lineStart + nextOff)
		if ok && nr.Y != rowStart.Y {
			if w := prevRect.X + prevRect.W - rowStart.X; w > 0 {
				p.Fill(ui.Rect{X: r.X + rowStart.X, Y: r.Y + rowStart.Y + rowStart.H - 2, W: w, H: 1}, col, 0)
			}
			rowStart = nr
		}
		if ok {
			prevRect = nr
		}
		off = nextOff
	}
	if w := er.X - rowStart.X; w > 0 {
		p.Fill(ui.Rect{X: r.X + rowStart.X, Y: r.Y + rowStart.Y + rowStart.H - 2, W: w, H: 1}, col, 0)
	}
}

// bindEditorLinkUnderlines draws permanent underlines under clickable links
// across all file types, matching each token's exact syntax-highlighted color
// and the same 1-DIP solid thickness as MyGo's active Cmd/Ctrl+hover link rule.
// When holding Cmd/Ctrl and hovering a link, MyGo's native link highlight takes
// over with the theme's accent link color and underline.
func (a *app) bindEditorLinkUnderlines(el ui.Element, d *document) {
	if d == nil || d.edit == nil || d.buffer == nil {
		return
	}
	c := ui.Current()
	el.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if d.edit == nil || d.buffer == nil {
			return
		}
		gutterW := d.edit.GutterWidth()
		textArea := ui.Rect{X: r.X + gutterW, Y: r.Y, W: max(0, r.W-gutterW), H: r.H}
		if textArea.W <= 0 || textArea.H <= 0 {
			return
		}
		snap := d.buffer.Snapshot()
		if snap.Len() == 0 {
			return
		}
		topOff, okTop := d.edit.OffsetAt(ui.Point{X: gutterW + 1, Y: 1})
		botOff, okBot := d.edit.OffsetAt(ui.Point{X: gutterW + 1, Y: max(1, r.H-1)})
		firstLine := 0
		if okTop {
			firstLine = max(0, snap.LineOf(topOff)-1)
		}
		lastLine := snap.LineCount() - 1
		if okBot {
			lastLine = min(lastLine, snap.LineOf(botOff)+1)
		}
		md := ui.Untrack(func() bool { return isMarkdownDocument(d) })
		lang := d.buffer.Language()
		pal := ui.Untrack(a.currentPalette)
		var ct *editor.Theme
		if pal != nil {
			ct = pal.codeTheme
		}
		semToks := d.edit.SemanticTokens

		hoverOff := -1
		if c != nil && c.Modifiers()&ui.Cmd != 0 {
			if hc := d.hover; hc != nil && hc.pointerIn {
				if off, ok := d.edit.OffsetAt(ui.Point{X: hc.lastX, Y: hc.lastY}); ok {
					hoverOff = off
				}
			}
		}

		var lineToks []editor.Token
		p.Clip(textArea, 0, func() {
			for line := firstLine; line <= lastLine; line++ {
				text := snap.Line(line)
				if len(text) == 0 || len(text) > 16384 {
					continue
				}
				spans := languages.ScanLineLinks(text, md)
				if len(spans) == 0 {
					continue
				}
				lineStart := snap.LineStart(line)
				lineToks = a.langs.LineTokens(lang, snap, line, lineToks[:0])
				for _, sp := range spans {
					if !md && !ui.SafeToOpen(sp.Dest) {
						continue
					}
					if hoverOff >= lineStart+sp.Start && hoverOff < lineStart+sp.End {
						// MyGo's native Cmd/Ctrl+hover link paint draws the accent color + underline.
						continue
					}
					drawEditorLinkSpanByTokens(p, d.edit, ct, text, lineStart, r, sp.Start, sp.End, lineToks, semToks)
				}
			}
		})
	})
}
