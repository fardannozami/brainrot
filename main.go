// brainrot: jendela short video kecil yang mengambang selama coding agent
// (Claude Code, Codex, OpenCode, Command Code) lagi mikir, dan tertutup sendiri
// begitu agent selesai atau butuh input kamu.
package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var version = "dev"

//go:embed assets/brainrot.lua assets/input.conf
var assets embed.FS

func confDir() string {
	if d := os.Getenv("BRAINROT_CONFIG"); d != "" {
		return d
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "brainrot")
	}
	return filepath.Join(homeDir(), ".config", "brainrot")
}

func cacheDir() string {
	if d := os.Getenv("BRAINROT_CACHE"); d != "" {
		return d
	}
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "brainrot")
	}
	return filepath.Join(homeDir(), ".cache", "brainrot")
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

func videosDir() string { return filepath.Join(cacheDir(), "videos") }
func stateDir() string  { return filepath.Join(cacheDir(), "state") }

const usage = `brainrot - nonton short video selama coding agent mikir

  install [agent...]   pasang hook (claude, codex, opencode, commandcode; default: yang terdeteksi)
  uninstall [--purge]  copot hook (--purge: ikut hapus cache & config)
  doctor               cek dependency & setup
  fetch                download video ke cache
  clear [--all]        hapus video & riwayat tontonan (--all: ikut archive, video lama bisa didownload ulang)
  stop [durasi]        nonaktifkan sementara (mis. 30m, 2h; tanpa durasi: sampai brainrot start)
  start | resume       aktifkan lagi setelah stop
  play | toggle        buka/tutup jendela manual
  next | prev          ganti video
  mute | pause         toggle suara / pause
  volume <n|+n|-n>     atur volume jendela yang tayang (mis. 40, +10, -10)
  stats [--week]       statistik tontonan hari ini / 7 hari terakhir
  config               buat & tampilkan lokasi file config
  version | -v         tampilkan versi (cek update otomatis kalau ada versi baru)

  start, stop, dan warm juga dipakai hook (dari hook selalu diam, exit 0)
`

func main() {
	cmd := "help"
	args := os.Args[1:]
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	code := run(cmd, args)
	// Command interaktif boleh menampilkan pemberitahuan update; hook & proses latar tidak.
	if !silentCmd(cmd) {
		notifyUpdate()
	}
	os.Exit(code)
}

// silentCmd: command yang dipanggil hook atau berjalan sebagai proses latar. Tidak
// boleh menampilkan apa pun (termasuk pemberitahuan update) supaya agent tidak terganggu.
func silentCmd(cmd string) bool {
	switch cmd {
	case "start", "stop", "substart", "substop", "warm", "fetch", "_run", "_updatecheck":
		return true
	}
	return false
}

func run(cmd string, args []string) int {
	switch cmd {
	// Perintah hook: tidak boleh print apa pun dan selalu exit 0, supaya agent tidak terganggu.
	case "start":
		in, empty := readHookStdin(os.Stdin, hookStdinWait)
		if manualCall(args, empty) {
			resume()
			return 0
		}
		if _, off := pausedUntil(); off {
			return 0
		}
		ev, _ := in["hook_event_name"].(string)
		hookStart(sessionKey(args, in), flagInt(args, "--delay", loadConfig().Delay), ev)
	case "stop":
		// Dengan argumen durasi pasti dari user, tidak perlu melihat stdin.
		if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			return pauseAll(args)
		}
		in, empty := readHookStdin(os.Stdin, hookStdinWait)
		if manualCall(args, empty) {
			return pauseAll(nil)
		}
		hookStopEvent(sessionKey(args, in), in)
	case "substart", "substop":
		in := readHookInput()
		trackSubagent(sessionKey(args, in), in, cmd == "substart")
	case "warm":
		readHookInput()
		if _, off := pausedUntil(); !off {
			warm()
		}
	case "resume":
		resume()

	case "play", "toggle":
		toggle()
	case "next":
		ipcLatest("playlist-next")
	case "prev":
		ipcLatest("playlist-prev")
	case "mute":
		ipcLatest("cycle", "mute")
	case "pause":
		ipcLatest("cycle", "pause")
	case "volume", "vol":
		setVolume(args)
	case "fetch":
		return fetchAll(loadConfig(), true)
	case "clear":
		return clearCache(args)
	case "stats":
		showStats(args)
	case "doctor":
		return doctor()
	case "config":
		showConfig()
	case "install":
		return install(args)
	case "uninstall":
		return uninstall(args)
	case "version", "--version", "-v":
		fmt.Println("brainrot", resolveVersion())
	case "_run": // internal: proses detached yang menunggu delay lalu memutar video
		if len(args) == 3 {
			d, _ := strconv.Atoi(args[2])
			runPlayer(args[0], args[1], d)
		}
	case "_updatecheck": // internal: cek versi terbaru di latar, tulis cache
		runUpdateCheck()
	default:
		fmt.Print(usage)
	}
	return 0
}

func flagValue(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v
		}
	}
	return ""
}

func flagInt(args []string, name string, def int) int {
	if n, err := strconv.Atoi(flagValue(args, name)); err == nil && n >= 0 {
		return n
	}
	return def
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}
