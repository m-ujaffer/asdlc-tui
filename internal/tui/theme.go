package tui

import (
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

// styles holds every color in the wizard. State is always also shown by a
// word or a symbol, so the wizard works without color.
type styles struct {
	title, step, current, done, badge, faint, warn, fail, ok, cursor, box lipgloss.Style
}

func newStyles(dark bool) styles {
	pick := lipgloss.LightDark(dark)
	accent := pick(lipgloss.Color("#1D4ED8"), lipgloss.Color("#93C5FD"))
	muted := pick(lipgloss.Color("#57606A"), lipgloss.Color("#9CA3AF"))
	amber := pick(lipgloss.Color("#92400E"), lipgloss.Color("#FCD34D"))
	red := pick(lipgloss.Color("#B91C1C"), lipgloss.Color("#FCA5A5"))
	green := pick(lipgloss.Color("#166534"), lipgloss.Color("#86EFAC"))
	base := lipgloss.NewStyle()
	return styles{
		title:   base.Bold(true).Foreground(accent),
		step:    base.Foreground(muted),
		current: base.Bold(true).Foreground(accent),
		done:    base.Foreground(green),
		badge:   base.Bold(true).Foreground(amber),
		faint:   base.Foreground(muted),
		warn:    base.Foreground(amber),
		fail:    base.Foreground(red),
		ok:      base.Foreground(green),
		cursor:  base.Bold(true).Foreground(accent),
		box:     base.Border(lipgloss.RoundedBorder()).BorderForeground(muted).Padding(0, 1),
	}
}

// formTheme restyles huh's base theme with the wizard's colors.
func formTheme(s styles) huh.Theme {
	return huh.ThemeFunc(func(dark bool) *huh.Styles {
		t := huh.ThemeBase(dark)
		for _, f := range []*huh.FieldStyles{&t.Focused, &t.Blurred} {
			f.Title = s.title
			f.NoteTitle = s.title
			f.Description = s.faint
			f.ErrorIndicator = f.ErrorIndicator.Inherit(s.fail)
			f.ErrorMessage = f.ErrorMessage.Inherit(s.fail)
			f.SelectSelector = f.SelectSelector.Inherit(s.cursor)
			f.SelectedOption = s.current
			f.FocusedButton = f.FocusedButton.Reverse(true).Bold(true).UnsetForeground().UnsetBackground()
			f.BlurredButton = f.BlurredButton.UnsetForeground().UnsetBackground()
			f.TextInput.Placeholder = s.faint
			f.TextInput.Prompt = s.cursor
		}
		t.Blurred.Title = s.faint.Bold(true)
		t.FieldSeparator = lipgloss.NewStyle().SetString("\n")
		return t
	})
}
