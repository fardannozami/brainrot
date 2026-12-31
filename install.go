package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Agent: tempat hook dipasang dan event mana memanggil subcommand apa.
type Agent struct {
	Name   string
	Dir    string            // ada = agent terpasang
	File   string            // file yang ditulis
	Events map[string]string // event hook -> start | stop | warm (kosong untuk opencode)
}

func agents() []Agent {
	home := homeDir()
	env := func(k, def string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return def
	}
	claude := env("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	codex := env("CODEX_HOME", filepath.Join(home, ".codex"))
	cc := filepath.Join(home, ".commandcode")
	opencode := filepath.Join(env("XDG_CONFIG_HOME", filepath.Join(home, ".config")), "opencode")
	return []Agent{
		{"claude", claude, filepath.Join(claude, "settings.json"), map[string]string{
			// PostToolUse: setelah izin disetujui agent lanjut kerja, jendela dibuka lagi
			// (start diabaikan selama jendela masih menunggu/tayang).
			"SessionStart": "warm", "UserPromptSubmit": "start", "PostToolUse": "start",
			"Stop": "stop", "StopFailure": "stop", "Notification": "stop", "SessionEnd": "stop",
			// Subagent background masih jalan setelah Stop ("Waiting for N background agents"):
			// dicatat supaya Stop tidak menutup jendela selama masih ada yang kerja.
			"SubagentStart": "substart", "SubagentStop": "substop",
		}},
		{"codex", codex, filepath.Join(codex, "hooks.json"), map[string]string{
			"SessionStart": "warm", "UserPromptSubmit": "start", "PostToolUse": "start",
			"Stop": "stop", "PermissionRequest": "stop",
		}},
		// Command Code belum punya event UserPromptSubmit: tool call pertama yang memulai timer
		// (start berikutnya diabaikan selama jendela masih menunggu/tayang).
		{"commandcode", cc, filepath.Join(cc, "settings.json"), map[string]string{
			"SessionStart": "warm", "PreToolUse": "start", "Stop": "stop",
		}},
		{"opencode", opencode, filepath.Join(opencode, "plugins", "brainrot.js"), nil},
	}
}

func exePath() string {
	exe, err := os.Executable()
	if err != nil {
		return "brainrot"
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return filepath.ToSlash(exe) // garis miring maju jalan di cmd, PowerShell, maupun bash
}

// hookCommand membungkus path executable sesuai shell yang dipakai hook agent.
// Hook command dieksekusi sebagai string oleh agent, jadi double-quote biasa tidak
// cukup: path dapat mengandung karakter shell seperti `"`, `$()` atau `;`.
func hookCommand(sub string) string {
	return fmt.Sprintf("%s %s", shellQuote(exePath()), sub)
}

func shellQuote(s string) string {
	if runtime.GOOS == "windows" {
		// Hook Windows dijalankan melalui command interpreter. Double quote pada
		// path harus di-escape agar tidak dapat mengakhiri quoted argument.
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	// Single-quoted POSIX arguments tidak melakukan command/parameter expansion.
	// Apostrophe di dalamnya ditutup sementara, di-escape, lalu dibuka kembali.
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func isOurs(cmd string) bool {
	if !strings.Contains(cmd, "brainrot") {
		return false
	}
	for _, sub := range []string{" start", " stop", " warm", " substart", " substop"} {
		if strings.HasSuffix(cmd, sub) {
			return true
		}
	}
	return false
}

func install(args []string) int {
	sel, err := selectAgents(args, true)
	if err != nil {
		fmt.Println(err)
		return 1
	}
	if len(sel) == 0 {
		fmt.Println("Tidak ada agent yang terdeteksi. Sebut manual, mis: brainrot install claude codex")
		return 1
	}
	if strings.Contains(exePath(), "go-build") {
		fmt.Println("brainrot sedang dijalankan lewat `go run`; build/install dulu supaya path hook permanen")
		return 1
	}
	code := 0
	for _, a := range sel {
		if err := setAgent(a, true); err != nil {
			fmt.Printf("gagal %-12s %v\n", a.Name, err)
			code = 1
			continue
		}
		fmt.Printf("ok    %-12s %s\n", a.Name, a.File)
	}
	if _, err := os.Stat(configPath()); err != nil {
		os.MkdirAll(confDir(), 0o755)
		os.WriteFile(configPath(), []byte(defaultConfigText), 0o644)
	}
	fmt.Println("config:", configPath())
	if len(playlist(Config{})) == 0 {
		spawnDetached("fetch")
		fmt.Println("Download video pertama berjalan di background (cek: brainrot doctor).")
	}
	for _, a := range sel {
		if a.Name == "codex" {
			fmt.Println("Codex: buka /hooks di Codex lalu trust hook brainrot (hook baru wajib di-review).")
		}
	}
	fmt.Println("Restart agent yang sedang terbuka supaya hook terbaca.")
	return code
}

func uninstall(args []string) int {
	purge := hasFlag(args, "--purge")
	var rest []string
	for _, a := range args {
		if a != "--purge" {
			rest = append(rest, a)
		}
	}
	sel, err := selectAgents(rest, false)
	if err != nil {
		fmt.Println(err)
		return 1
	}
	for _, a := range sel {
		if !installed(a) {
			continue
		}
		if err := setAgent(a, false); err != nil {
			fmt.Printf("gagal %-12s %v\n", a.Name, err)
			continue
		}
		fmt.Printf("hapus %-12s %s\n", a.Name, a.File)
	}
	for _, s := range allStates() {
		hookStop(s.Key)
	}
	if purge {
		if err := purgeDataDir(cacheDir()); err != nil {
			fmt.Println("cache tidak dihapus:", err)
			return 1
		}
		if err := purgeDataDir(confDir()); err != nil {
			fmt.Println("config tidak dihapus:", err)
			return 1
		}
		fmt.Println("cache & config dihapus")
	}
	return 0
}

// purgeDataDir mencegah --purge menghapus direktori arbitrer ketika lokasi data
// diarahkan melalui environment variable. Direktori data brainrot selalu berakhir
// dengan basename "brainrot" (mis. ~/.cache/brainrot atau /tmp/brainrot).
func purgeDataDir(path string) error {
	clean, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return err
	}
	home, err := filepath.Abs(filepath.Clean(homeDir()))
	if err != nil {
		return err
	}
	if clean == string(filepath.Separator) || clean == home || filepath.Base(clean) != "brainrot" {
		return fmt.Errorf("path tidak aman: %s (harus direktori bernama brainrot)", clean)
	}
	return os.RemoveAll(clean)
}

// selectAgents: nama yang disebut, atau (tanpa argumen) yang terdeteksi / semua.
func selectAgents(names []string, detectedOnly bool) ([]Agent, error) {
	all := agents()
	if len(names) == 0 || len(names) == 1 && names[0] == "all" {
		var out []Agent
		for _, a := range all {
			if !detectedOnly || dirExists(a.Dir) {
				out = append(out, a)
			}
		}
		return out, nil
	}
	var out []Agent
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		switch n {
		case "claude-code", "claudecode":
			n = "claude"
		case "command-code", "cmd":
			n = "commandcode"
		}
		found := false
		for _, a := range all {
			if a.Name == n {
				out, found = append(out, a), true
			}
		}
		if !found {
			return nil, fmt.Errorf("agent tidak dikenal: %s (pilihan: claude, codex, opencode, commandcode)", n)
		}
	}
	return out, nil
}

func setAgent(a Agent, add bool) error {
	if a.Events == nil {
		if !add {
			return os.Remove(a.File)
		}
		os.MkdirAll(filepath.Dir(a.File), 0o755)
		return os.WriteFile(a.File, []byte(opencodePlugin()), 0o644)
	}
	return mergeHooks(a.File, a.Events, add)
}

// mergeHooks menambah/menghapus hook brainrot di file JSON berformat
// {"hooks": {"Event": [{"hooks": [{"type": "command", "command": "..."}]}]}}.
// Hook lain dan key lain di file tidak disentuh; isi lama dibackup ke <file>.bak.
func mergeHooks(path string, events map[string]string, add bool) error {
	root := map[string]any{}
	old, err := os.ReadFile(path)
	if err == nil && len(bytes.TrimSpace(old)) > 0 {
		if err := json.Unmarshal(old, &root); err != nil {
			return fmt.Errorf("%s bukan JSON valid, tidak diubah: %v", path, err)
		}
	}
	hooks, _ := root["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	for ev := range hooks {
		groups, _ := hooks[ev].([]any)
		var keep []any
		for _, g := range groups {
			if !groupIsOurs(g) {
				keep = append(keep, g)
			}
		}
		if len(keep) == 0 {
			delete(hooks, ev)
		} else {
			hooks[ev] = keep
		}
	}
	if add {
		for ev, sub := range events {
			groups, _ := hooks[ev].([]any)
			hooks[ev] = append(groups, map[string]any{
				"hooks": []any{map[string]any{"type": "command", "command": hookCommand(sub), "timeout": 10}},
			})
		}
	}
	if len(hooks) == 0 {
		delete(root, "hooks")
	} else {
		root["hooks"] = hooks
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if len(old) > 0 {
		os.WriteFile(path+".bak", old, 0o644)
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

func groupIsOurs(g any) bool {
	m, _ := g.(map[string]any)
	hs, _ := m["hooks"].([]any)
	for _, h := range hs {
		hm, _ := h.(map[string]any)
		if c, _ := hm["command"].(string); isOurs(c) {
			return true
		}
	}
	return false
}

func installed(a Agent) bool {
	b, err := os.ReadFile(a.File)
	if err != nil {
		return false
	}
	if a.Events == nil {
		return bytes.Contains(b, []byte("brainrot"))
	}
	var root map[string]any
	json.Unmarshal(b, &root)
	hooks, _ := root["hooks"].(map[string]any)
	for _, gs := range hooks {
		groups, _ := gs.([]any)
		for _, g := range groups {
			if groupIsOurs(g) {
				return true
			}
		}
	}
	return false
}

func opencodePlugin() string {
	bin, _ := json.Marshal(exePath())
	return `// brainrot: dipasang oleh "brainrot install". Hapus dengan "brainrot uninstall opencode".
// Mendukung OpenCode v1 (server) dan v2 (setup + event stream).
import { spawn } from "node:child_process"

const BIN = ` + string(bin) + `
const STOP = new Set(["session.idle", "session.error", "permission.updated", "permission.asked", "question.asked"])
// v2: agent mulai/selesai kerja, atau butuh jawaban kamu (izin, form pertanyaan).
const V2_START = new Set(["session.execution.started"])
const V2_STOP = new Set([
  "session.execution.succeeded", "session.execution.failed", "session.execution.interrupted",
  "session.idle", "session.error", "permission.asked", "form.created",
])

function run(cmd, sessionID) {
  try {
    spawn(BIN, [cmd, "--session", "opencode-" + (sessionID || "default")], {
      stdio: "ignore", detached: true, windowsHide: true,
    }).unref()
  } catch {}
}

async function server() {
  run("warm")
  return {
    "chat.message": async (input) => run("start", input?.sessionID),
    event: async ({ event }) => {
      const p = event?.properties ?? {}
      const idle = event?.type === "session.status" && p.status?.type === "idle"
      if (idle || STOP.has(event?.type)) run("stop", p.sessionID ?? p.info?.sessionID)
    },
  }
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

export default {
  id: "brainrot",
  server,
  async setup(ctx) {
    // Loader v1 juga memanggil setup() tanpa API v2; v1 jalan lewat server().
    if (typeof ctx?.event?.subscribe !== "function" || typeof ctx?.session?.get !== "function") return
    run("warm")
    const dir = ctx.location?.directory
    const roots = new Map() // sessionID -> {root, dir}: subagent (child session) ikut jendela induknya
    const kids = new Map() // rootID -> Set(childID) yang masih jalan
    const parentDone = new Set() // rootID yang gilirannya selesai selagi child masih jalan
    const addKid = (root, id) => {
      let set = kids.get(root)
      if (!set) kids.set(root, set = new Set())
      set.add(id)
    }
    const removeKid = (root, id) => {
      const set = kids.get(root)
      if (set) {
        set.delete(id)
        if (!set.size) kids.delete(root)
      }
      return !kids.has(root)
    }
    const info = async (id) => {
      if (roots.has(id)) return roots.get(id)
      try {
        const r = await ctx.session.get({ sessionID: id })
        const s = r?.data ?? r ?? {}
        if (s?.id === id) {
          const res = s.parentID ? { ...(await info(s.parentID)) } : { root: id, dir: s.location?.directory ?? s.directory }
          roots.set(id, res)
          return res
        }
      } catch {}
      return { root: id, dir: undefined }
    }
    const ctrl = new AbortController()
    ;(async () => {
      while (!ctrl.signal.aborted) {
        try {
          for await (const ev of ctx.event.subscribe({ signal: ctrl.signal })) {
            try {
              const type = ev?.type ?? ""
              const start = V2_START.has(type)
              if (!start && !V2_STOP.has(type)) continue
              const d = ev.data ?? ev.properties ?? {}
              const id = d.sessionID ?? d.info?.id ?? d.session?.id
              if (typeof id !== "string") continue
              const s = await info(id)
              // Event stream berlaku untuk semua folder; tiap instance plugin hanya mengurus foldernya.
              const evDir = ev.location?.directory ?? s.dir
              if (dir && evDir && evDir !== dir) continue
              const root = s.root
              const isChild = root !== id
              if (V2_START.has(type)) {
                if (isChild) addKid(root, id)
                else parentDone.delete(root)
                run("start", root)
                continue
              }
              // Minta izin/jawaban user selalu menutup; catatan child tidak dihapus.
              if (type === "permission.asked" || type === "form.created") {
                run("stop", root)
                continue
              }
              // session.idle child bukan akhir giliran induk.
              if (type === "session.idle" && isChild) continue
              // Akhir giliran induk / akhir execution child: tunggu semua child selesai dulu.
              if (isChild) {
                const empty = removeKid(root, id)
                if (empty && parentDone.has(root)) {
                  parentDone.delete(root)
                  run("stop", root)
                }
              } else if (kids.get(root)?.size) {
                parentDone.add(root)
              } else {
                parentDone.delete(root)
                run("stop", root)
              }
            } catch {}
          }
        } catch {}
        if (!ctrl.signal.aborted) await sleep(2000)
      }
    })()
    return () => ctrl.abort()
  },
}
`
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func doctor() int {
	code := 0
	hint := map[string]string{
		"darwin":  "brew install mpv yt-dlp",
		"windows": "scoop install mpv yt-dlp   (atau winget)",
	}[runtime.GOOS]
	if hint == "" {
		hint = "sudo apt install mpv yt-dlp   (Arch: sudo pacman -S mpv yt-dlp)"
	}
	mpv, err := mpvPath()
	for _, dep := range []struct {
		name string
		err  error
	}{{"mpv", err}, {"yt-dlp", lookErr("yt-dlp")}} {
		if dep.err != nil {
			fmt.Printf("MISS  %-12s install: %s\n", dep.name, hint)
			code = 1
		} else {
			fmt.Printf("ok    %s\n", dep.name)
		}
	}
	if mpv != "" && len(platformMpvArgs(mpv)) == 0 && runtime.GOOS != "darwin" {
		fmt.Println("info  mpv lama: jendela mungkin mengambil fokus saat muncul (update mpv ke 0.38+)")
	}
	for _, a := range agents() {
		switch {
		case installed(a):
			fmt.Printf("ok    %-12s hook terpasang\n", a.Name)
		case dirExists(a.Dir):
			fmt.Printf("MISS  %-12s terdeteksi tapi hook belum dipasang: brainrot install %s\n", a.Name, a.Name)
		default:
			fmt.Printf("-     %-12s tidak terdeteksi\n", a.Name)
		}
	}
	if until, off := pausedUntil(); off {
		when := "tanpa batas waktu"
		if !until.IsZero() {
			when = "sampai " + until.Format("2006-01-02 15:04:05")
		}
		fmt.Printf("info  sedang dinonaktifkan %s (aktifkan: brainrot start)\n", when)
	}
	list := playlist(loadConfig())
	if unseen := unseenCount(list); unseen == 0 {
		fmt.Printf("MISS  tidak ada video yang belum ditonton (%d di cache): jalankan brainrot fetch\n", len(list))
		code = 1
	} else {
		fmt.Printf("ok    cache %d video belum ditonton (%s)\n", unseen, videosDir())
	}
	if specs := cookieSpecs(loadConfig()); len(specs) > 0 {
		fmt.Printf("info  feed pribadi: cookies dicoba dari %s (+%d profil lain)\n", specs[0], len(specs)-1)
	} else {
		fmt.Println("info  feed pribadi: tidak ada cookies browser, pakai source dari config/default")
	}
	fmt.Println("info  config:", configPath())
	return code
}

func lookErr(name string) error {
	_, err := exec.LookPath(name)
	return err
}

func showConfig() {
	if _, err := os.Stat(configPath()); err != nil {
		os.MkdirAll(confDir(), 0o755)
		os.WriteFile(configPath(), []byte(defaultConfigText), 0o644)
		fmt.Println("config baru dibuat:")
	}
	fmt.Println(configPath())
}
