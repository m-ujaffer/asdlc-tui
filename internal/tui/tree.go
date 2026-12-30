package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/viewport"

	"github.com/m-ujaffer/asdlc-tui/internal/layer"
	"github.com/m-ujaffer/asdlc-tui/internal/scaffold"
)

// row is one line of the file tree.
type row struct {
	label string
	file  *layer.File // nil for a directory
}

// rows turns sorted files into an indented tree.
func rows(files []layer.File) []row {
	var out []row
	var open []string
	for i := range files {
		parts := strings.Split(files[i].Path, "/")
		dirs := parts[:len(parts)-1]
		common := 0
		for common < len(dirs) && common < len(open) && dirs[common] == open[common] {
			common++
		}
		for d := common; d < len(dirs); d++ {
			out = append(out, row{label: strings.Repeat("  ", d) + dirs[d] + "/"})
		}
		open = dirs
		label := strings.Repeat("  ", len(dirs)) + parts[len(parts)-1]
		if files[i].Managed {
			label += "  (governed)"
		}
		out = append(out, row{label: label, file: &files[i]})
	}
	return out
}

// Tree renders a plan's files as text, for --dry-run.
func Tree(p *scaffold.Plan) string {
	var b strings.Builder
	for _, r := range rows(p.Files) {
		b.WriteString(r.label + "\n")
	}
	return b.String()
}

// preview is the dry-run screen: a tree, and the content of one file.
type preview struct {
	rows   []row
	cursor int
	top    int
	open   bool
	view   viewport.Model
	files  int
}

func newPreview(p *scaffold.Plan) *preview {
	return &preview{rows: rows(p.Files), view: viewport.New(), files: len(p.Files)}
}

// move changes the selection by n rows and stays inside the list.
func (p *preview) move(n int) {
	p.cursor = max(0, min(len(p.rows)-1, p.cursor+n))
}

// toggle opens the selected file, or closes the open one.
func (p *preview) toggle() {
	if p.open {
		p.open = false
		return
	}
	if f := p.rows[p.cursor].file; f != nil {
		p.open = true
		p.view.SetContent(strings.ReplaceAll(string(f.Content), "\t", "    "))
		p.view.GotoTop()
	}
}

func (p *preview) render(s styles, width, height int) string {
	if p.open {
		p.view.SetWidth(width)
		p.view.SetHeight(max(1, height-1))
		f := p.rows[p.cursor].file
		return s.title.Render(f.Path) + s.faint.Render("  from "+f.Layer) + "\n" + p.view.View()
	}
	lines := max(1, height-1)
	if p.cursor < p.top {
		p.top = p.cursor
	}
	if p.cursor >= p.top+lines {
		p.top = p.cursor - lines + 1
	}
	var b strings.Builder
	b.WriteString(s.faint.Render(fmt.Sprintf("%d files. Nothing is written yet.", p.files)))
	for i := p.top; i < min(len(p.rows), p.top+lines); i++ {
		label := truncate(p.rows[i].label, width-2)
		if i == p.cursor {
			b.WriteString("\n" + s.cursor.Render("> "+label))
		} else {
			b.WriteString("\n  " + label)
		}
	}
	return b.String()
}

func truncate(v string, width int) string {
	r := []rune(v)
	if width < 1 || len(r) <= width {
		return v
	}
	return string(r[:width-1]) + "…"
}
