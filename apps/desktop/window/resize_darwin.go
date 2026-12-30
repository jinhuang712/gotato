package window

import (
	"log"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// What the observer asks of AppKit, by its constants' values.
const (
	// leftMouseDown is NSEventTypeLeftMouseDown.
	leftMouseDown = 1
	// leftButton is the left button's bit in NSEvent.pressedMouseButtons.
	leftButton = 1
	// trackingOptions is NSTrackingMouseEnteredAndExited | MouseMoved |
	// ActiveInKeyWindow | InVisibleRect.
	trackingOptions uintptr = 0x01 | 0x02 | 0x20 | 0x200
)

// nativePoint is an NSPoint, from the bottom left of the window.
type nativePoint struct{ X, Y float64 }

// resizeWatch tells the grip where the pointer is and when a manual resize
// starts and ends. AppKit keeps the cursor, hit testing and drag, including
// the part outside the content view.
type resizeWatch struct {
	win    *mygo.Window
	grip   *resizeGrip
	native objc.ID
	size   mygo.Rectangle
	// last filters ordinary mouse motion before anything is posted to the view.
	last resizeEdge
}

// TrackResize observes the app's one native window.
func (a *App) TrackResize(win *mygo.Window) {
	w := &resizeWatch{win: win, grip: &a.grip, native: objc.ID(win.NativeHandle()), size: win.Bounds()}
	observer, err := w.newObserver()
	// [LIMITATION] the system still resizes the window if the observer is unavailable.
	if err != nil {
		log.Printf("gotato-desktop: observe window resize: %v", err)
		return
	}
	win.OnResize(func() { w.size = win.Bounds() })
	win.OnBlur(w.leave)
	win.OnMove(w.leave)
	win.OnEnterFullScreen(w.end)
	win.OnMinimize(w.end)
	win.OnHide(w.end)
	stopResizes := w.observeResizes(observer)
	stopPointer := w.observePointer(observer)
	win.OnClosed(func() {
		stopPointer()
		stopResizes()
		observer.Send(objc.RegisterName("release"))
	})
}

// newObserver builds the object that AppKit sends the window's events to.
func (w *resizeWatch) newObserver() (objc.ID, error) {
	moved := func(_ objc.ID, _ objc.SEL, event objc.ID) { w.moved(event) }
	class, err := objc.RegisterClass("GotatoResizeObserver", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: objc.RegisterName("mouseEntered:"), Fn: moved},
		{Cmd: objc.RegisterName("mouseMoved:"), Fn: moved},
		{Cmd: objc.RegisterName("mouseExited:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { w.leave() }},
		{Cmd: objc.RegisterName("resizeStarted:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { w.start() }},
		{Cmd: objc.RegisterName("resizeEnded:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) { w.end() }},
	})
	if err != nil {
		return 0, err
	}
	return objc.ID(class).Send(objc.RegisterName("new")), nil
}

// observeResizes sends the start and end of a live resize to observer until
// stop is called.
func (w *resizeWatch) observeResizes(observer objc.ID) (stop func()) {
	center := nativeClass("NSNotificationCenter").Send(objc.RegisterName("defaultCenter"))
	observe := func(name, method string) {
		notification := nativeClass("NSString").Send(objc.RegisterName("stringWithUTF8String:"), name)
		center.Send(objc.RegisterName("addObserver:selector:name:object:"), observer, objc.RegisterName(method), notification, w.native)
	}
	observe("NSWindowWillStartLiveResizeNotification", "resizeStarted:")
	observe("NSWindowDidEndLiveResizeNotification", "resizeEnded:")
	return func() { center.Send(objc.RegisterName("removeObserver:"), observer) }
}

// observePointer sends the pointer's moves over the window to observer until
// stop is called. It keeps the view until then, since OnClosed runs after MyGo
// releases the window.
func (w *resizeWatch) observePointer(observer objc.ID) (stop func()) {
	view := w.native.Send(objc.RegisterName("contentView"))
	area := nativeClass("NSTrackingArea").Send(objc.RegisterName("alloc"))
	area = area.Send(objc.RegisterName("initWithRect:options:owner:userInfo:"),
		struct{ X, Y, W, H float64 }{}, trackingOptions, observer, objc.ID(0))
	view.Send(objc.RegisterName("retain"))
	view.Send(objc.RegisterName("addTrackingArea:"), area)
	area.Send(objc.RegisterName("release"))
	return func() {
		view.Send(objc.RegisterName("removeTrackingArea:"), area)
		view.Send(objc.RegisterName("release"))
	}
}

func (w *resizeWatch) moved(event objc.ID) {
	if !w.win.IsFullScreen() {
		w.hover(w.edgeAt(locationInWindow(event)))
	}
}

func (w *resizeWatch) leave() { w.hover(resizeEdge{}) }

func (w *resizeWatch) hover(edge resizeEdge) {
	if edge != w.last {
		w.last = edge
		w.win.Update(func() { w.grip.hover(edge) })
	}
}

func (w *resizeWatch) start() {
	if w.win.IsFullScreen() {
		return
	}
	p, pressed := w.pressedAt()
	// AppKit also performs animated zooms as live resizes.
	if !pressed {
		return
	}
	// The window server also accepts grabs just outside the frame.
	p.X = min(max(0, p.X), float64(w.size.Width))
	p.Y = min(max(0, p.Y), float64(w.size.Height))
	if edge := w.edgeAt(p); edge != (resizeEdge{}) {
		w.last = edge
		w.win.Update(func() { w.grip.start(edge) })
	}
}

func (w *resizeWatch) end() {
	w.last = resizeEdge{}
	w.win.Update(w.grip.end)
}

// pressedAt is where the left button went down, and whether it is down. It
// prefers the initiating mouse-down: by the time AppKit starts tracking, a
// fast drag can already be well past the rim.
func (w *resizeWatch) pressedAt() (nativePoint, bool) {
	event := w.native.Send(objc.RegisterName("currentEvent"))
	if event.Send(objc.RegisterName("type")) == leftMouseDown && event.Send(objc.RegisterName("window")) == w.native {
		return locationInWindow(event), true
	}
	if nativeClass("NSEvent").Send(objc.RegisterName("pressedMouseButtons"))&leftButton != 0 {
		return objc.Send[nativePoint](w.native, objc.RegisterName("mouseLocationOutsideOfEventStream")), true
	}
	return nativePoint{}, false
}

// edgeAt is the edge under p, whose Y counts up from the bottom.
func (w *resizeWatch) edgeAt(p nativePoint) resizeEdge {
	width, height := float64(w.size.Width), float64(w.size.Height)
	return resizeAt(p.X, height-p.Y, width, height)
}

func locationInWindow(event objc.ID) nativePoint {
	return objc.Send[nativePoint](event, objc.RegisterName("locationInWindow"))
}

func nativeClass(name string) objc.ID { return objc.ID(objc.GetClass(name)) }
