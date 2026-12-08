package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Page padding on the right of the page column (shell.go): sp6 at
// 1280x800, sp4 in compact frames. The top bar and the pinned action bar
// use the same right inset.
const (
	pagePadX        = sp6
	pagePadXCompact = sp4
)

// cmdClearance is the space a command's longest line must leave before
// the block's inner padding, so no glyph reaches the padding edge.
const cmdClearance = sp1

// renderedCmds collects every command block a frame lays out, so the
// margin check can compare each command's natural width with its block.
var renderedCmds []string

// naturalCmd lays a command out alone, unconstrained, in the same font as
// cmdBlockP, and returns its natural box.
func naturalCmd(cmd string) ui.Rect {
	view := func(c *ui.Context) {
		c.SetTheme(theme())
		ui.Row(c).AlignItems(ui.Start).Children(func() {
			ui.Text(c, cmd).Font(fontMono).FontSize(fsMono).LineHeight(1.5).Shrink(0)
		})
	}
	tt := ui.NewTesterWith(view, 4000, 1000, ui.TesterOptions{})
	tt.Frame()
	r, _ := tt.Find(cmd)
	return r
}

// marginFrame reports, for one frame, any text or accessible widget whose
// right edge passes the page content margin (window width minus the page
// padding), and any command line that does not fit its code block with
// cmdClearance to spare.
func marginFrame(f frame) int {
	fw, fh := f.size()
	pad := pagePadX
	if fw == compactW {
		pad = pagePadXCompact
	}
	limit := float32(fw-pad) + 0.5
	renderedCmds = nil
	tt := ui.NewTesterWith(f.view, fw, fh, ui.TesterOptions{})
	tt.Frame()
	bad := 0
	seen := map[string]bool{}
	for _, s := range tt.Texts() {
		if seen[s] || strings.TrimSpace(s) == "" {
			continue
		}
		seen[s] = true
		r, ok := tt.Find(s)
		if !ok || r.W <= 0 || spansToEdge(r, fw) {
			continue
		}
		if r.X+r.W > limit {
			fmt.Printf("%s %s: text %q ends at %.1f, margin %d\n", f.id, f.slug, s, r.X+r.W, fw-pad)
			bad++
		}
	}
	for _, a := range tt.AccessAll() {
		b := a.Bounds
		if b.W <= 0 || spansToEdge(b, fw) {
			continue
		}
		if b.X+b.W > limit {
			fmt.Printf("%s %s: widget (role %v) %q ends at %.1f, margin %d\n", f.id, f.slug, a.Role, a.Name, b.X+b.W, fw-pad)
			bad++
		}
	}
	cmds := renderedCmds
	done := map[string]bool{}
	for _, cmd := range cmds {
		if done[cmd] {
			continue
		}
		done[cmd] = true
		r, ok := tt.Find(cmd)
		if !ok {
			continue
		}
		n := naturalCmd(cmd)
		if n.W > r.W-cmdClearance || r.H > n.H+1 {
			first := strings.SplitN(cmd, "\n", 2)[0]
			fmt.Printf("%s %s: command %q needs %.1f DIP, block gives %.1f\n", f.id, f.slug, first, n.W, r.W)
			bad++
		}
	}
	return bad
}

// spansToEdge is a container that legitimately reaches the window edge, as
// the page scroll area and the pinned action bar do: their content is what
// the margin governs. Every such container is wider than a third of the
// window; no text or control is.
func spansToEdge(r ui.Rect, fw int) bool {
	return r.X+r.W > float32(fw)-0.5 && r.W > float32(fw)/3
}
