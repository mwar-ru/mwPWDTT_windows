//go:build !windows

package backend

import "os/exec"

func configureHiddenCmd(cmd *exec.Cmd) {}
