package window

import (
	"fmt"
	"slices"
	"strings"
)

// lineNote is a comment the person wrote on a line of a file. It is a part of the
// draft: it goes to the Agent with the next message, as words.
type lineNote struct {
	spot lineSpot
	// quote is the line as it read then, and text what the person says of it.
	quote, text string
}

// place names the line of a comment: its file, as short writes it, and its number.
func (n lineNote) place(short func(path string) string) string {
	at := short(n.spot.path)
	if n.spot.no > 0 {
		at += fmt.Sprintf(":%d", n.spot.no)
	}
	if n.spot.old {
		at += " (before the change)"
	}
	return at
}

// notesText writes comments as the Agent reads them: under the place of each, the
// line it is on and what the person says of it.
func notesText(notes []lineNote, short func(path string) string) string {
	parts := make([]string, len(notes))
	for i, n := range notes {
		words := []string{n.place(short)}
		if quote := strings.TrimSpace(n.quote); quote != "" {
			words = append(words, "> "+quote)
		}
		parts[i] = strings.Join(append(words, n.text), "\n")
	}
	return strings.Join(parts, textsApart)
}

// withNotesText is a text with the comments under it.
func withNotesText(text string, notes []lineNote, short func(path string) string) string {
	if len(notes) == 0 {
		return text
	}
	if strings.TrimSpace(text) == "" {
		return notesText(notes, short)
	}
	return strings.TrimRight(text, "\n") + textsApart + notesText(notes, short)
}

// wholePath leaves a path as it is, for a text that is read away from its folder.
func wholePath(path string) string { return path }

// comments are the comments of the draft in the order of their files and lines. A
// binding that calls it follows them.
func (d *draft) comments() []lineNote { return d.notes.Get() }

// commentOn is the comment on a line.
func commentOn(notes []lineNote, spot lineSpot) (lineNote, bool) {
	i := slices.IndexFunc(notes, func(n lineNote) bool { return n.spot == spot })
	if i < 0 {
		return lineNote{}, false
	}
	return notes[i], true
}

// comment puts a comment on its line, in place of the one there. One that says
// nothing is taken away.
func (d *draft) comment(n lineNote) {
	n.text = strings.TrimSpace(n.text)
	d.notes.Update(func(all []lineNote) []lineNote {
		all = slices.Clone(all)
		i := slices.IndexFunc(all, func(m lineNote) bool { return m.spot == n.spot })
		switch {
		case n.text == "" && i >= 0:
			return slices.Delete(all, i, i+1)
		case n.text == "":
			return all
		case i >= 0:
			all[i] = n
			return all
		}
		at := slices.IndexFunc(all, func(m lineNote) bool { return n.before(m) })
		if at < 0 {
			at = len(all)
		}
		return slices.Insert(all, at, n)
	})
}

// before orders the comments of one file by their lines. Files stand in the order in
// which the person came to them.
func (n lineNote) before(m lineNote) bool {
	return n.spot.path == m.spot.path && (n.spot.no < m.spot.no || n.spot.no == m.spot.no && n.spot.at < m.spot.at)
}

// blank reports whether there is nothing to send: no words and no comment. A binding
// that calls it follows both.
func (d *draft) blank() bool {
	return strings.TrimSpace(d.Get()) == "" && len(d.notes.Get()) == 0
}
