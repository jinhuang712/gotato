//go:build !darwin

package main

func prepareDockMotion() func(bool) { return nil }
