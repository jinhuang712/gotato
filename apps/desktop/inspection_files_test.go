package desktop_test

// filesChecks compare the Files view of an inspected conversation with the
// files its Agent used.
type filesChecks struct{ *inspected }

// check opens the Files view from its card. The one file the Agent read,
// twice, stands in it once.
func (v filesChecks) check() {
	v.t.Helper()
	v.app.ToggleOverview()
	v.tt.Frame()
	v.openCardOf("Files card")
	v.until("1 file", "Read", "notes.txt")
	rows := 0
	for _, text := range v.tt.Texts() {
		if text == "notes.txt" {
			rows++
		}
	}
	if rows != 1 {
		v.t.Errorf("a file read twice stands in %d rows: %q", rows, v.tt.Texts())
	}
}
