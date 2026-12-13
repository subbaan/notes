package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Only PRIMARY is shared on drag. Leave the regular clipboard and SECONDARY alone.
func primaryCommand(ctx context.Context, write bool) *exec.Cmd {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		name := "wl-paste"
		args := []string{"--primary", "--no-newline", "--type", "text"}
		if write {
			name = "wl-copy"
			args = []string{"--primary", "--type", "text/plain;charset=utf-8"}
		}
		if _, err := exec.LookPath(name); err == nil {
			return exec.CommandContext(ctx, name, args...)
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if _, err := exec.LookPath("xclip"); err == nil {
			mode := "-out"
			if write {
				mode = "-in"
			}
			return exec.CommandContext(ctx, "xclip", "-selection", "primary", mode)
		}
		if _, err := exec.LookPath("xsel"); err == nil {
			mode := "--output"
			if write {
				mode = "--input"
			}
			return exec.CommandContext(ctx, "xsel", "--primary", mode)
		}
	}
	return nil
}

func copyToPrimarySelection(text string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if cmd := primaryCommand(ctx, true); cmd != nil {
		cmd.Stdin = strings.NewReader(text)
		if cmd.Run() == nil {
			return
		}
	}
	// Terminals without a local clipboard helper may support OSC 52.
	if tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0); err == nil {
		defer tty.Close()
		fmt.Fprintf(tty, "\x1b]52;p;%s\x1b\\", base64.StdEncoding.EncodeToString([]byte(text)))
	}
}

func readPrimarySelection(local string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := primaryCommand(ctx, false)
	if cmd == nil {
		return local
	}
	data, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(data)
}
