//go:build windows

package main

import (
	"io"
	"os"
	"os/exec"
	"syscall"
)

const (
	createNewProcessGroup  = 0x00000200
	createBreakawayFromJob = 0x01000000
	createNoWindow         = 0x08000000
	processQueryLimited    = 0x1000
	stillActive            = 259
)

// spawnDetached menjalankan brainrot lagi tanpa jendela console, lepas dari job object
// agent kalau diizinkan, jadi hook bisa langsung exit dan agent tidak menunggu.
func spawnDetached(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var last error
	for _, flags := range []uint32{
		createNoWindow | createNewProcessGroup | createBreakawayFromJob,
		createNoWindow | createNewProcessGroup, // job tidak mengizinkan breakaway
	} {
		cmd := exec.Command(exe, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
		if last = cmd.Start(); last == nil {
			return cmd.Process.Release()
		}
	}
	return last
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(processQueryLimited, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == stillActive
}

// mpv di Windows memakai named pipe untuk IPC; cukup dibuka seperti file.
func ipcDial(path string) (io.WriteCloser, error) {
	return os.OpenFile(path, os.O_WRONLY, 0)
}

// mpv membuat named pipe sendiri; token acak pada nama pipe menjadi capability
// token karena permission pipe tidak dapat diatur lewat os.Chmod.
func secureIPCPath(path string) bool { return true }
