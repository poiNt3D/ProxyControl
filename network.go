package main

import (
	"os/exec"
	"strconv"
)

// CheckNetwork tests whether the SOCKS5 proxy on the given port can
// reach the internet.  It runs curl through the proxy with a short
// timeout — the same approach the bash version used.
//
// Returns true if the probe succeeded (the proxy is up and forwarding),
// false otherwise.  The caller maps the result to the connection
// indicator (see serviceTab.setConnection).
func CheckNetwork(port int) bool {
	addr := "127.0.0.1:" + strconv.Itoa(port)
	cmd := exec.Command("curl",
		"--socks5-hostname", addr,
		"-sI",               // headers only, silent
		"--connect-timeout", "5",
		"--max-time", "8",
		"https://www.google.com",
	)
	return cmd.Run() == nil
}
