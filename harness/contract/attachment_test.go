package contract

import (
	"reflect"
	"strings"
	"testing"
)

// What the Daemon writes into a message is read back from it, whatever the
// paths hold, and a message with no files is all text.
func TestAttachmentsAreReadBackFromAMessage(t *testing.T) {
	files := []Attachment{
		{Label: "Image #1", Path: "/tmp/a b (1).png", Note: "PNG image, 3×2 pixels"},
		{Label: "File #12", Path: "/tmp/[x]: y", Note: "file, 3 bytes"},
		{Label: "Folder #3", Path: "/tmp/報告", Note: "folder"},
	}
	for _, text := range []string{"Compare [Image #1] with [File #12].\n\nThen stop.", "[Image #1]", ""} {
		message := JoinAttachments(text, files)
		got, read := SplitAttachments(message)
		if got != text || !reflect.DeepEqual(read, files) {
			t.Errorf("%q came back as %q with %+v", message, got, read)
		}
	}
	for _, text := range []string{"", "hello\n", "[Image #1]: /tmp/a.png (PNG)", "see\n[Image #1]: /tmp/a.png (PNG)", "ends\n\n[Image #1]"} {
		if JoinAttachments(text, nil) != text {
			t.Errorf("a message with no files changed %q", text)
		}
		if got, read := SplitAttachments(text); got != text || read != nil {
			t.Errorf("%q was read as %q with %+v", text, got, read)
		}
	}
}

// A /remember is read back as the person wrote it, with its files and without
// what it tells the model, and a text that only looks like one stays whole.
func TestARememberIsReadBackAsThePersonWroteIt(t *testing.T) {
	files := []Attachment{{Label: "File #1", Path: "/tmp/notes.txt", Note: "file, 3 bytes"}}
	for _, text := range []string{"/remember", "/remember never use emoji", "/remember what [File #1] says\n\nand keep it short"} {
		for _, with := range [][]Attachment{nil, files} {
			message := JoinAttachments(JoinRemember(text, "Call the tool.\nThen stop."), with)
			if !strings.Contains(message, "Call the tool.\nThen stop.") {
				t.Errorf("%q does not tell the model what to do", message)
			}
			if got, read := SplitAttachments(message); got != text || !reflect.DeepEqual(read, with) {
				t.Errorf("%q came back as %q with %+v", message, got, read)
			}
		}
	}
	for _, text := range []string{
		"Explain\n\n<remember_instructions>\nx\n</remember_instructions>",
		"/remember this\n\n<remember_instructions>\nx",
		"/remember this\n</remember_instructions>",
	} {
		if got, _ := SplitAttachments(text); got != text {
			t.Errorf("%q was cut to %q", text, got)
		}
	}
}

// A file whose line could not be read back is not valid.
func TestAnAttachmentIsOneLine(t *testing.T) {
	for label, valid := range map[string]bool{"Image #1": true, "Folder #20": true, "Image #0": false, "Image": false, "Photo #1": false, "Image #1]": false} {
		if got := (Attachment{Label: label, Path: "/a"}).Valid(); got != valid {
			t.Errorf("the label %q is valid: %t", label, got)
		}
	}
	if (Attachment{Label: "File #1", Path: "/a\nb"}).Valid() {
		t.Error("a path of two lines is valid")
	}
}

// A person reads a file by its plain name, and brackets that name no file of
// the message as they were typed.
func TestPlainMarks(t *testing.T) {
	files := []Attachment{{Label: "Image #1"}, {Label: "File #12"}}
	if got := PlainMarks("Does [Image #1] match [File #12] or [Image #7]?", files); got != "Does Image 1 match File 12 or [Image #7]?" {
		t.Errorf("got %q", got)
	}
}

// A label is taken apart into what it was made of, and one with no number, as
// an older message may hold, has the number 0.
func TestALabelIsAKindAndANumber(t *testing.T) {
	for _, kind := range []string{AttachedImage, AttachedFile, AttachedFolder} {
		a := Attachment{Label: LabelOf(kind, 12), Path: "/a"}
		if a.Kind() != kind || a.Number() != 12 || !a.Valid() {
			t.Errorf("the label %q is the %q with number %d", a.Label, a.Kind(), a.Number())
		}
	}
	if a := (Attachment{Label: AttachedImage}); a.Kind() != AttachedImage || a.Number() != 0 {
		t.Errorf("the label %q is the %q with number %d", a.Label, a.Kind(), a.Number())
	}
}
