package fw

import (
	"fmt"
	"strings"
	"time"

	"toofanwrt/internal/env"
)

/*
 * OpenWrt's own firewall lets 25 new connections a second (50 at once) in
 * to the router itself, for all devices together. Captured traffic ends in
 * Xray, on the router, so the whole house shared that allowance: a PC
 * reopening a few hundred connections left nothing for anybody, and its own
 * waited 1, 3, 7, 15 seconds for a turn. The capture chain has a limit per
 * device and one for all, so what it let through skips the general one.
 * Everything else, the WAN side first of all, stays protected as before.
 */
const tunnelRule = "toofanwrt: captured traffic has its own limits"

// OpenTunnelInput inserts the exception into the running firewall. It is
// not written to disk, so it can never break a firewall start; a reload
// drops it and the core's guard loop puts it back.
func OpenTunnelInput() {
	if env.Mock {
		return
	}
	have, err := env.Run(5*time.Second, "nft", "list", "chain", "inet", "fw4", "input")
	if err != nil || strings.Contains(have, tunnelRule) {
		return // no fw4 on this system, or already there
	}
	if _, err := env.RunInput(5*time.Second, tunnelInputScript(), "nft", "-f", "-"); err != nil {
		env.Logf("could not exempt the tunnel from the SYN limit: %v", err)
	}
}

// The mark is only ever set by the capture chain, on packets from the LAN
// to public addresses, so the router's own services are not opened by this.
func tunnelInputScript() string {
	return fmt.Sprintf("insert rule inet fw4 input meta mark 0x%x tcp flags & (fin | syn | rst | ack) == syn accept comment %q\n", ProxyMark, tunnelRule)
}
