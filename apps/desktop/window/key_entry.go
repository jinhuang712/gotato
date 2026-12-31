package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// keyEntry is the one field of a page that a key is typed into.
type keyEntry struct {
	// keyOpen is the ID of what the key is for while the field shows, else "".
	// keyDraft is what is typed, and keySaving whether a save is in flight.
	keyOpen, keyDraft *ui.Signal[string]
	keySaving         *ui.Signal[bool]
	// keyGen tells the save in flight from one that a cancel or another field
	// overtook.
	keyGen uint64
}

func newKeyEntry() keyEntry {
	return keyEntry{keyOpen: ui.NewSignal(""), keyDraft: ui.NewSignal(""), keySaving: ui.NewSignal(false)}
}

// showKey shows the field for an ID, empty.
func (k *keyEntry) showKey(id string) {
	k.keyGen++
	k.keySaving.Set(false)
	k.keyDraft.Set("")
	k.keyOpen.Set(id)
}

// closeKey closes the field and discards any unsaved key draft.
func (k *keyEntry) closeKey() { k.showKey("") }

// takeKey is the trimmed key to save and what to call once it was, or was not. A
// failed save keeps the draft, and one that was overtaken changes nothing. ok is
// false while another save is in flight, and for a blank draft, which closes the
// field.
func (k *keyEntry) takeKey() (key string, saved func(err error), ok bool) {
	if k.keySaving.Peek() {
		return "", nil, false
	}
	key = strings.TrimSpace(k.keyDraft.Peek())
	if key == "" {
		k.closeKey()
		return "", nil, false
	}
	k.keyGen++
	gen := k.keyGen
	k.keySaving.Set(true)
	return key, func(err error) {
		if k.keyGen != gen {
			return
		}
		k.keySaving.Set(false)
		if err == nil {
			k.closeKey()
		}
	}, true
}

// keyField builds the masked field that the key of name is typed into, with the
// button that saves it and Cancel. The draft stays until the Daemon took it, so a
// failed save does not force the person to paste the key again.
func (k *keyEntry) keyField(name, verb string, save func()) ui.Element {
	return ui.Row().Key("key").Style(s.Gap(gapLoose), s.Align(s.Center)).Children(func() {
		key := field("key-field", k.keyDraft, "Paste the "+name+" key").Password(true).ReadOnly(k.keySaving.Get)
		key.OnSubmit(save)
		key.AutoFocus().Style(s.Grow(1)).Label("Key")
		solid(textButton("key-save", verb, nil, nil)).Disabled(k.keySaving.Get).Style(s.NoShrink(true), s.Disabled(s.Opacity(alphaMuted))).OnClick(save)
		textButton("key-cancel", "Cancel", nil, nil).Style(s.NoShrink(true)).OnClick(k.closeKey)
	})
}
