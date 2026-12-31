package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// pauseFile ada selama brainrot dinonaktifkan sementara lewat `brainrot stop`. Isinya
// waktu berakhir (unix detik), atau 0 = sampai `brainrot start`.
func pauseFile() string { return filepath.Join(cacheDir(), "paused") }

// manualCall membedakan `brainrot stop`/`start` yang diketik user dari panggilan hook:
// hook selalu mengirim JSON lewat stdin, --session, atau COMMANDCODE_SESSION_ID.
func manualCall(args []string, emptyStdin bool) bool {
	return emptyStdin && len(args) == 0 && os.Getenv("COMMANDCODE_SESSION_ID") == ""
}

// pausedUntil: off = sedang dinonaktifkan; until kosong berarti tanpa batas waktu.
func pausedUntil() (until time.Time, off bool) {
	b, err := os.ReadFile(pauseFile())
	if err != nil {
		return time.Time{}, false
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if n == 0 {
		return time.Time{}, true
	}
	until = time.Unix(n, 0)
	return until, time.Now().Before(until)
}

func parsePause(s string) (time.Duration, bool) {
	if _, err := strconv.Atoi(s); err == nil {
		s += "m" // angka saja = menit
	}
	d, err := time.ParseDuration(s)
	return d, err == nil && d >= time.Second
}

// pauseAll menutup semua jendela dan mencegah hook membuka yang baru.
func pauseAll(args []string) int {
	var end int64
	msg := "brainrot nonaktif sampai kamu jalankan: brainrot start"
	if len(args) > 0 {
		d, ok := parsePause(args[0])
		if !ok || len(args) > 1 {
			fmt.Println("pakai: brainrot stop [durasi], mis. brainrot stop 30m")
			return 1
		}
		until := time.Now().Add(d)
		end = until.Unix()
		msg = "brainrot nonaktif sampai " + until.Format("2006-01-02 15:04:05") + " (aktifkan lebih cepat: brainrot start)"
	}
	err := os.MkdirAll(cacheDir(), 0o755)
	if err == nil {
		err = os.WriteFile(pauseFile(), []byte(strconv.FormatInt(end, 10)), 0o644)
	}
	if err != nil {
		fmt.Println("gagal menonaktifkan:", err)
		return 1
	}
	for _, s := range allStates() {
		hookStop(s.Key)
	}
	fmt.Println(msg)
	return 0
}

func resume() {
	_, off := pausedUntil()
	if err := os.Remove(pauseFile()); err != nil && !os.IsNotExist(err) {
		fmt.Println("gagal mengaktifkan:", err)
		return
	}
	if off {
		fmt.Println("brainrot aktif lagi")
	} else {
		fmt.Println("brainrot sudah aktif")
	}
}
