package proxy

import "syscall"

// lowerPriority runs Xray at nice 5, so under load the kernel, dnsmasq and
// the panel still get the CPU first.
func lowerPriority(pid int) {
	syscall.Setpriority(syscall.PRIO_PROCESS, pid, 5)
}
