//go:build !linux

package diagnostics

func clockStatus() string { return "sync unknown" }
