// Print whether the screen is locked, and the processes with a window on it.
// scripts/bench_mac.py runs it with: osascript -l JavaScript
ObjC.import("CoreGraphics");

const read = (ref) => ObjC.deepUnwrap(ObjC.castRefToObject(ref));
const session = read($.CGSessionCopyCurrentDictionary());
const windows = read(
  $.CGWindowListCopyWindowInfo($.kCGWindowListOptionOnScreenOnly, 0),
);
const ordinary = windows.filter(
  (each) => each.kCGWindowLayer === 0 && each.kCGWindowBounds.Width > 1,
);
JSON.stringify({
  locked: Boolean(session.CGSSessionScreenIsLocked),
  shown: ordinary.map((each) => each.kCGWindowOwnerPID),
});
