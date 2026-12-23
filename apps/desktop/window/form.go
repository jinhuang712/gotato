package window

import "github.com/egoist/mygo/ui"

// form is one showing of a place where the person changes something. A refusal
// is said there while it shows, and over the composer once it is gone, so that
// none is lost and none stands in a view that asked for nothing.
type form struct {
	// problem is what the last change of the form could not do, in the form's
	// own words, which says gives.
	problem *ui.Signal[string]
	says    func(failed string, err error) string
	// elsewhere is the line over the composer.
	elsewhere *ui.Signal[string]
	// shows reports whether the form still shows.
	shows func() bool
}

// newForm returns the form of the component that is being built, which shows
// for as long as the component does.
func (a *App) newForm() *form {
	gone := false
	ui.OnCleanup(func() { gone = true })
	return a.formWhile(func() bool { return !gone })
}

// formWhile returns a form that shows for as long as shows is true.
func (a *App) formWhile(shows func() bool) *form {
	return &form{problem: ui.NewSignal(""), says: problemOf, elsewhere: a.problem, shows: shows}
}

// asks forgets the refusal of the change before, as another is asked for.
func (f *form) asks() { f.problem.Set("") }

// refused says what could not be done, and why.
func (f *form) refused(failed string, err error) {
	if f.shows() {
		f.problem.Set(f.says(failed, err))
		return
	}
	f.elsewhere.Set(problemOf(failed, err))
}
