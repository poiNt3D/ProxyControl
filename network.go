package main

import (
	"os/exec"
	"strconv"
)

// CheckNetwork tests whether the proxy on the given port can reach the
// internet.  proxyType is "socks5" (WireProxy, ByeDPI) or "http" (NoDPI).
// It runs curl through the proxy with a short timeout — the same approach
// the bash version used.
//
// Returns true if the probe succeeded (the proxy is up and forwarding),
// false otherwise.  The caller maps the result to the connection
// indicator (see serviceTab.setConnection).
func CheckNetwork(port int, proxyType string) bool {
	addr := "127.0.0.1:" + strconv.Itoa(port)
	var args []string
	if proxyType == "http" {
		args = []string{"--proxy", "http://" + addr}
	} else {
		args = []string{"--socks5-hostname", addr}
	}
	args = append(args,
		"-sI", // headers only, silent
		"--connect-timeout", "5",
		"--max-time", "8",
		"https://www.google.com",
	)
	return exec.Command("curl", args...).Run() == nil
}
