package contract

import (
	"reflect"
	"testing"
)

// A file whose line would not tell the model where it is, is not valid.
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

// A label that another file has gives way to the next number, or to the label
// that the same file has already, and every other label stays. The marks of a text
// change all at once, so that no two files trade places.
func TestALabelNamesOneFile(t *testing.T) {
	file := func(label, path string) Attachment { return Attachment{Label: label, Path: path} }
	held := []Attachment{file("Image #1", "/a.png"), file("File #2", "/b.txt"), {Label: "Image #3", Data: []byte("x")}}
	for _, c := range []struct {
		name  string
		files []Attachment
		want  map[string]string
	}{
		{"its own", []Attachment{file("Image #1", "/a.png"), file("Image #7", "/c.png")}, map[string]string{"Image #1": "Image #1", "Image #7": "Image #7"}},
		{"taken", []Attachment{file("Image #1", "/c.png"), file("File #2", "/d.txt")}, map[string]string{"Image #1": "Image #4", "File #2": "File #5"}},
		{
			"known by another label",
			[]Attachment{file("File #1", "/x"), file("File #2", "/x"), file("Image #3", "/a.png")},
			map[string]string{"File #1": "File #1", "File #2": "File #4", "Image #3": "Image #1"},
		},
		{"with no path", []Attachment{{Label: "Image #3", Data: []byte("x")}}, map[string]string{"Image #3": "Image #3"}},
		{"another with no path", []Attachment{{Label: "Image #3", Data: []byte("y")}}, map[string]string{"Image #3": "Image #4"}},
	} {
		if got := Renumber(c.files, held); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	names := map[string]string{"Image #1": "Image #2", "Image #2": "Image #3"}
	if got := RenameMarks("[Image #1] over [Image #2], not [File #1]", names); got != "[Image #2] over [Image #3], not [File #1]" {
		t.Errorf("the text says %q", got)
	}
}
