package harness

import (
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Of two sign-ins of a provider only the newest counts, in whatever order they
// open and end.
func TestSignInBookKeepsTheNewestSignIn(t *testing.T) {
	t.Parallel()
	book := newSignInBook()
	if s, ok := book.state("p"); ok {
		t.Fatalf("state before any sign-in = %+v, want none", s)
	}
	older, newer := book.start("p"), book.start("p")
	if s, ok := book.state("p"); ok {
		t.Fatalf("state before a sign-in opened = %+v, want none", s)
	}
	if other := book.start("q"); other != older {
		t.Errorf("first sign-in of another provider = %d, want %d", other, older)
	}
	if s := book.opened("p", older, "url-older"); s != (contract.SignIn{State: contract.SignInPending, URL: "url-older"}) {
		t.Errorf("older opened = %+v, want its own URL, pending", s)
	}
	if book.end("p", older, errors.New("stopped by the newer")) {
		t.Error("the older sign-in counted when the newer one stopped it")
	}
	pending := contract.SignIn{State: contract.SignInPending, URL: "url-newer"}
	if s := book.opened("p", newer, "url-newer"); s != pending {
		t.Errorf("newer opened = %+v, want %+v", s, pending)
	}
	if book.end("p", older, nil) {
		t.Error("the older sign-in counted when it ended")
	}
	if s, _ := book.state("p"); s != pending {
		t.Errorf("after the older ended = %+v, want %+v", s, pending)
	}
	if !book.end("p", newer, errors.New("denied")) {
		t.Error("the newest sign-in did not count when it ended")
	}
	if s, ok := book.state("p"); !ok || s != (contract.SignIn{State: contract.SignInFailed, URL: "url-newer", Message: "denied"}) {
		t.Errorf("after the newest failed = %+v, %v", s, ok)
	}
}

// A sign-in that fails to start leaves the one before it as it was: that one
// still ends, connected or not, and its outcome counts.
func TestSignInBookForgetsASignInThatDidNotStart(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err  error
		want contract.SignIn
	}{
		"connected": {nil, contract.SignIn{State: contract.SignInConnected, URL: "url"}},
		"failed":    {errors.New("denied"), contract.SignIn{State: contract.SignInFailed, URL: "url", Message: "denied"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			book := newSignInBook()
			open := book.start("p")
			book.opened("p", open, "url")
			book.start("p")
			book.notOpened("p")
			if !book.end("p", open, c.err) {
				t.Error("the open sign-in did not count when it ended")
			}
			if s, _ := book.state("p"); s != c.want {
				t.Errorf("state = %+v, want %+v", s, c.want)
			}
		})
	}
}

// A sign-in that fails while newer ones start is told as failed once the last of
// them failed to start, and as pending until then.
func TestSignInBookTellsAFailureOnceNoneIsStarting(t *testing.T) {
	t.Parallel()
	book := newSignInBook()
	open := book.start("p")
	book.opened("p", open, "url")
	book.start("p")
	book.start("p")
	if book.end("p", open, errors.New("denied")) {
		t.Error("the open sign-in counted while a newer one could have stopped it")
	}
	book.notOpened("p")
	if s, _ := book.state("p"); s != (contract.SignIn{State: contract.SignInPending, URL: "url"}) {
		t.Errorf("while a newer one starts = %+v, want pending", s)
	}
	book.notOpened("p")
	if s, _ := book.state("p"); s != (contract.SignIn{State: contract.SignInFailed, URL: "url", Message: "denied"}) {
		t.Errorf("once none is starting = %+v, want the failure", s)
	}
}

// A sign-in that ends before its URL is kept stays ended, and the next one
// starts as pending again.
func TestSignInBookKeepsAnOutcomeThatCameBeforeTheURL(t *testing.T) {
	t.Parallel()
	book := newSignInBook()
	first := book.start("p")
	if !book.end("p", first, nil) {
		t.Fatal("the only sign-in did not count when it ended")
	}
	connected := contract.SignIn{State: contract.SignInConnected, URL: "url-1"}
	if s := book.opened("p", first, "url-1"); s != connected {
		t.Errorf("opened after its end = %+v, want %+v", s, connected)
	}
	if s, _ := book.state("p"); s != connected {
		t.Errorf("state = %+v, want %+v", s, connected)
	}
	second := book.start("p")
	if s := book.opened("p", second, "url-2"); s != (contract.SignIn{State: contract.SignInPending, URL: "url-2"}) {
		t.Errorf("the next sign-in = %+v, want pending", s)
	}
}
