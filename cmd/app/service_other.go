//go:build !windows

package main

// runAsService is only needed on Windows. Elsewhere, a service is a normal program.
func runAsService() bool { return false }
