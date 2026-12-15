//go:build !linux

package main

import "os/exec"

// Non-Linux builds retain exec.CommandContext's default child-process
// cancellation. Release artifacts are currently built for Linux.
func configureCommandCancellation(command *exec.Cmd) {}
