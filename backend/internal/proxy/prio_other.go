//go:build !linux

package proxy

func lowerPriority(pid int) {}
