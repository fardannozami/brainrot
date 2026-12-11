//go:build !windows

package main

import (
	"io"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// spawnDetached menjalankan brainrot lagi di session sendiri, lepas dari proses hook,
// jadi hook bisa langsung exit dan agent tidak menunggu.
func spawnDetached(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func ipcDial(path string) (io.WriteCloser, error) {
	return net.DialTimeout("unix", path, 300*time.Millisecond)
}

// secureIPCPath menunggu mpv membuat socket (maks 3 detik; mpv bisa lambat start saat
// mesin sibuk) lalu membatasi aksesnya ke user ini.
func secureIPCPath(path string) bool {
	for i := 0; i < 120; i++ {
		if err := os.Chmod(path, 0o600); err == nil {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}
