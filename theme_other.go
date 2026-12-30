//go:build !linux

package main

// showTheme does nothing: here the title bar has the theme that the window was made
// with, and Wails cannot change it later.
func showTheme(string) {}
