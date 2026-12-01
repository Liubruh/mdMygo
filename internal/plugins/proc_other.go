//go:build !windows

package plugins

import "os/exec"

func hideConsoleWindow(_ *exec.Cmd) {}
