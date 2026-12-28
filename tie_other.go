//go:build !windows

package main

import (
	"os"
	"os/exec"
)

func tie(*os.Process) {}

func quiet(c *exec.Cmd) *exec.Cmd { return c }
