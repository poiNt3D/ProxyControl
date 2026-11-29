package main

import (
	"log"

	"github.com/godbus/dbus/v5"
)

// runResumeMonitor is what proxycontrol-resume.service runs (via
// `proxycontrol --resume`).  It subscribes to the systemd login1
// PrepareForSleep D-Bus signal on the system bus and, when the system
// wakes from suspend (the signal's boolean argument is false), restarts
// every ProxyControl proxy service that is still active — so WireProxy,
// ByeDPI and NoDPI tunnels recover automatically after resume.  Services
// the user had deliberately stopped are left alone.
//
// It blocks forever, reading signals until the connection closes; the
// unit's Restart=always relaunches it if it exits (e.g. the system bus is
// unavailable).  This replaces the earlier proxycontrol-resume.sh shell
// helper: the logic now lives in the binary, invoked by a command-line
// argument instead of a generated script written to the user's config
// directory.
func runResumeMonitor() {
	conn, err := dbus.SystemBus()
	if err != nil {
		log.Printf("resume monitor: cannot connect to system bus: %v", err)
		return
	}
	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.login1.Manager"),
		dbus.WithMatchMember("PrepareForSleep"),
	); err != nil {
		log.Printf("resume monitor: cannot subscribe to PrepareForSleep: %v", err)
		return
	}

	ch := make(chan *dbus.Signal, 16)
	conn.Signal(ch)
	log.Printf("resume monitor: watching for suspend/resume")
	for sig := range ch {
		if isResumeEvent(sig) {
			restartActiveProxies()
		}
	}
}

// isResumeEvent reports whether sig is a login1 PrepareForSleep signal
// announcing a resume (its single boolean argument is false).  PrepareForSleep
// carries true when the system is about to suspend and false when it is
// resuming.  Defensive against a nil signal, an unexpected name, a missing
// body, or a non-boolean argument.
func isResumeEvent(sig *dbus.Signal) bool {
	if sig == nil || sig.Name != "org.freedesktop.login1.Manager.PrepareForSleep" {
		return false
	}
	if len(sig.Body) < 1 {
		return false
	}
	resuming, ok := sig.Body[0].(bool)
	return ok && !resuming
}

// restartActiveProxies restarts every ProxyControl proxy service that is
// currently active, so tunnels recover after wake-from-sleep.  Inactive
// services are skipped — a service the user deliberately stopped stays
// stopped.
func restartActiveProxies() {
	cfg := LoadConfig()
	for _, key := range []string{"wireproxy", "byedpi", "nodpi"} {
		svc := NewService(key, cfg)
		if svc == nil || !svc.IsActive() {
			continue
		}
		if err := svc.Restart(); err != nil {
			log.Printf("resume: restart %s failed: %v", svc.UnitName, err)
		} else {
			log.Printf("resume: restarted %s", svc.UnitName)
		}
	}
}
