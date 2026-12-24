package core

import (
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"toofanwrt/internal/env"
	"toofanwrt/internal/proxy"
	"toofanwrt/internal/wifi"
)

// The uplink guard repairs a Wi-Fi uplink (the router taking its internet
// from the modem over Wi-Fi) that died and does not come back by itself.
//
// Seen on a Google WiFi using one 5 GHz radio both to reach the modem and to
// serve its own network: after a drop the client side stayed stuck, the
// router had no internet for hours while the modem worked fine, and only a
// power cycle helped. Nothing in OpenWrt retries this on its own.
//
// Steps, each only while the link is still dead:
//
//	30 s   renew the interface (a new DHCP lease)
//	90 s   restart the radio (its own Wi-Fi drops for a few seconds)
//	then   restart the radio again, waiting 3, 6, 12, 24, then 30 minutes
//	20 min reboot, if the modem's network is in range, at most every 6 h
//
// A modem whose own internet is down still answers on the local network, so
// it is never mistaken for a broken link.

const (
	uplinkRenewAfter  = 30 * time.Second
	uplinkRadioAfter  = 90 * time.Second
	uplinkRebootAfter = 20 * time.Minute
	uplinkRebootGap   = 6 * time.Hour
	uplinkTick        = 10 * time.Second
	uplinkMaxGap      = 30 * time.Minute
	uplinkBootGrace   = 2 * time.Minute
)

type uplinkAction int

const (
	upNone uplinkAction = iota
	upRenew
	upRadio
	upReboot
)

// uplinkWatch is the state of one uplink slot.
type uplinkWatch struct {
	badSince time.Time
	lastAct  time.Time
	acts     int
}

// next decides what to do now; healthy is this tick's check and
// mayReboot whether a reboot is allowed at all.
func (w *uplinkWatch) next(now time.Time, healthy, mayReboot bool) uplinkAction {
	if healthy {
		*w = uplinkWatch{}
		return upNone
	}
	if w.badSince.IsZero() {
		w.badSince = now
		return upNone
	}
	bad := now.Sub(w.badSince)
	act := upNone
	switch {
	case w.acts == 0 && bad >= uplinkRenewAfter:
		act = upRenew
	case w.acts == 1 && bad >= uplinkRadioAfter:
		act = upRadio
	case w.acts >= 2:
		// 3, 6, 12, 24, then every 30 minutes: a modem switched off for
		// the night must not blink the router's own Wi-Fi every few minutes.
		wait := uplinkMaxGap
		if w.acts-2 < 5 {
			wait = min(3*time.Minute<<(w.acts-2), uplinkMaxGap)
		}
		if now.Sub(w.lastAct) < wait {
			return upNone
		}
		act = upRadio
		if bad >= uplinkRebootAfter && mayReboot {
			act = upReboot
		}
	}
	if act != upNone {
		w.acts++
		w.lastAct = now
	}
	return act
}

func (c *Core) uplinkGuardLoop() {
	if env.Mock {
		return
	}
	time.Sleep(uplinkBootGrace) // the uplink needs a while to join after boot
	watch := map[int]*uplinkWatch{}
	for {
		time.Sleep(uplinkTick)
		for _, slot := range wifi.Slots() {
			u := wifi.UplinkStatusSlot(slot)
			if !u.Configured {
				delete(watch, slot)
				continue
			}
			w := watch[slot]
			if w == nil {
				w = &uplinkWatch{}
				watch[slot] = w
			}
			healthy := uplinkHealthy(u, c.netUp)
			wasBad := !w.badSince.IsZero()
			badFor := time.Since(w.badSince)
			acts := w.acts
			act := w.next(time.Now(), healthy, slot == 1 && rebootAllowed())
			if healthy && wasBad && acts > 0 {
				c.Proxy.Note("info", "Wi-Fi uplink %q is back after %s", u.SSID, badFor.Round(time.Second))
			}
			c.uplinkAct(slot, u, act)
		}
	}
}

func (c *Core) uplinkAct(slot int, u wifi.Uplink, act uplinkAction) {
	switch act {
	case upRenew:
		c.Proxy.Note("warn", "Wi-Fi uplink %q lost the internet (%s); renewing it", u.SSID, uplinkWhy(u))
		c.journalWiFiLog()
		wifi.RenewUplink(slot)
	case upRadio:
		c.Proxy.Note("warn", "Wi-Fi uplink %q is still down (%s); restarting the %s radio", u.SSID, uplinkWhy(u), u.Radio)
		wifi.RestartRadio(u.Radio)
	case upReboot:
		if !wifi.SSIDVisible(u.SSID) {
			// The modem is off or out of range: a reboot can't bring it back.
			c.Proxy.Note("warn", "Wi-Fi uplink %q: the modem's network is not in range", u.SSID)
			wifi.RestartRadio(u.Radio)
			return
		}
		c.Proxy.Note("error", "Wi-Fi uplink %q stayed down for %d minutes; rebooting the router", u.SSID, int(uplinkRebootAfter.Minutes()))
		markReboot()
		// The service is stopped (and its state saved) by the reboot itself.
		env.Run(10*time.Second, "reboot")
	}
}

func uplinkWhy(u wifi.Uplink) string {
	switch {
	case !u.Connected:
		return "not associated"
	case u.IP == "":
		return "no address"
	default:
		return "modem not answering"
	}
}

// uplinkHealthy: joined, addressed, and either the modem answers or the
// internet works (some modems answer nothing on the LAN side).
func uplinkHealthy(u wifi.Uplink, netUp func() bool) bool {
	if !u.Connected || u.IP == "" {
		return false
	}
	if u.Gateway != "" && hostAnswers(u.Gateway) {
		return true
	}
	return netUp()
}

// hostAnswers reports whether a LAN host responds at all: a refused
// connection is an answer too.
func hostAnswers(ip string) bool {
	for _, port := range []string{"53", "80", "443"} {
		cn, err := net.DialTimeout("tcp", net.JoinHostPort(ip, port), 2*time.Second)
		if err == nil {
			cn.Close()
			return true
		}
		if errors.Is(err, syscall.ECONNREFUSED) {
			return true
		}
	}
	_, err := env.Run(5*time.Second, "ping", "-c", "2", "-W", "1", ip)
	return err == nil
}

// journalWiFiLog keeps the system log's recent Wi-Fi lines with the events,
// so the cause of a drop can be read after a reboot.
func (c *Core) journalWiFiLog() {
	out, err := env.Run(10*time.Second, "logread", "-l", "400")
	if err != nil {
		return
	}
	var keep []string
	for _, l := range strings.Split(out, "\n") {
		for _, k := range []string{"wl-uplink", "wpa_supplicant", "ath10k", "CTRL-EVENT", "deauth", "DFS", "radar", "netifd: wwan"} {
			if strings.Contains(l, k) {
				keep = append(keep, l)
				break
			}
		}
	}
	if len(keep) > 12 {
		keep = keep[len(keep)-12:]
	}
	for _, l := range keep {
		c.Journal.Add(proxy.Event{At: time.Now().Unix(), Kind: "trace", Msg: l})
	}
}

const rebootMark = "/etc/toofanwrt/uplink-reboot"

// rebootAllowed: no reboot by the guard in the last 6 hours. After a reboot
// the clock starts from the newest file in /etc (this mark among them), so
// the gap holds even before the time is synced.
func rebootAllowed() bool {
	b, err := os.ReadFile(rebootMark)
	if err != nil {
		return true
	}
	t, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return true
	}
	return time.Since(time.Unix(t, 0)) >= uplinkRebootGap
}

func markReboot() {
	os.WriteFile(rebootMark, []byte(strconv.FormatInt(time.Now().Unix(), 10)), 0o600)
}
