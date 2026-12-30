//go:build !darwin

package window

import "github.com/egoist/mygo"

// TrackResize is a no-op outside macOS.
func (*App) TrackResize(*mygo.Window) {}
