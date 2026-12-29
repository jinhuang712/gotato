//go:build !darwin

package main

import "github.com/egoist/mygo"

func installWindowLifecycle(*mygo.Window, func(), func()) {}
