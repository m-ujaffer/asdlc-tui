package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
)

// numbered puts the number to type in front of each option.
func numbered[T comparable](opts []huh.Option[T]) []huh.Option[T] {
	out := slices.Clone(opts)
	for i := range out {
		out[i].Key = fmt.Sprintf("%d. %s", i+1, out[i].Key)
	}
	return out
}

// choose asks for one of a fixed set of answers.
func choose[T comparable](w *Wizard, title, description string, value *T, opts []huh.Option[T]) *huh.Select[T] {
	// Keep the current answer only while it is still offered.
	if !slices.ContainsFunc(opts, func(o huh.Option[T]) bool { return o.Value == *value }) && len(opts) > 0 {
		*value = opts[0].Value
	}
	f := huh.NewSelect[T]().Title(title).Description(description).Options(numbered(opts)...).Value(value)
	w.choices[f] = len(opts)
	return f
}

func (w *Wizard) yesNo(title, description string, value *bool, yes, no string) *huh.Select[bool] {
	return choose(w, title, description, value, []huh.Option[bool]{huh.NewOption(yes, true), huh.NewOption(no, false)})
}

// focused returns the field that gets the keys, and its number of choices. A
// field for text has none.
func (w *Wizard) focused() (huh.Field, int) {
	form := w.form
	if w.quit != nil {
		form = w.quit
	}
	f := form.GetFocusedField()
	return f, w.choices[f]
}

// pick moves a list to the number being typed. A second digit continues the
// number when the list is that long, so 1 and then 2 is choice 12. It reports
// whether it used the key.
func (w *Wizard) pick(msg tea.KeyPressMsg) bool {
	typed := w.typed
	w.typed = 0
	digit, err := strconv.Atoi(msg.String())
	f, count := w.focused()
	if err != nil || count == 0 {
		return false
	}
	n := typed*10 + digit
	if n > count {
		n = digit
	}
	if n < 1 || n > count {
		return true // there is no such choice
	}
	w.typed = n
	f.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	for range n - 1 {
		f.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if _, ok := f.(*huh.MultiSelect[string]); ok {
		f.Update(tea.KeyPressMsg{Code: tea.KeySpace})
		w.typed = 0
	}
	return true
}

// modelPaths completes a path with the directories and model files it matches.
func modelPaths(typed string) []string {
	dir, _ := filepath.Split(typed)
	entries, _ := os.ReadDir(filepath.Clean(dir)) // an empty path is the current directory
	var out []string
	for _, e := range entries {
		switch name := e.Name(); {
		case strings.HasPrefix(name, "."):
		case e.IsDir():
			out = append(out, dir+name+string(filepath.Separator))
		case slices.Contains([]string{".yaml", ".yml", ".json", ".dsl"}, strings.ToLower(filepath.Ext(name))):
			out = append(out, dir+name)
		}
	}
	return out
}
