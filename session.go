package main

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// State satu sesi agent. File-nya dibuat oleh `start` dan dihapus oleh `stop`;
// proses runner memantau file ini dan menutup jendela begitu file hilang.
type State struct {
	Key       string `json:"key"`
	Token     string `json:"token"`
	Manual    bool   `json:"manual,omitempty"`
	Created   int64  `json:"created"`
	RunnerPid int    `json:"runner_pid,omitempty"`
	MpvPid    int    `json:"mpv_pid,omitempty"`
	Started   int64  `json:"started,omitempty"` // saat jendela benar-benar terbuka
	IPC       string `json:"ipc,omitempty"`
	// Snoozed: jendela ditutup user (q/ESC) atau max_minutes habis. Start dari tool
	// call berikutnya diabaikan sampai ada prompt baru atau stop.
	Snoozed bool `json:"snoozed,omitempty"`
}

func fileID(key string) string {
	h := sha1.Sum([]byte(key))
	return hex.EncodeToString(h[:6])
}

func statePath(key string) string { return filepath.Join(stateDir(), fileID(key)+".json") }

func readStateFile(p string) (State, bool) {
	var s State
	b, err := os.ReadFile(p)
	if err != nil || json.Unmarshal(b, &s) != nil {
		return s, false
	}
	return s, true
}

func readState(key string) (State, bool) { return readStateFile(statePath(key)) }

func writeState(s State) error {
	if err := os.MkdirAll(stateDir(), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(stateDir(), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(s)
	p := statePath(s.Key)
	tmp := p + "." + strconv.Itoa(os.Getpid()) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// stateValid: state key masih ada dan masih milik token ini (belum di-stop / di-start ulang).
func stateValid(key, token string) bool {
	s, ok := readState(key)
	return ok && s.Token == token
}

func removeStateIf(key, token string) {
	if stateValid(key, token) {
		os.Remove(statePath(key))
	}
}

// cleanStaleSockets: socket mpv tertinggal kalau runner mati mendadak. Yang masih
// dirujuk state sesi aktif tidak disentuh.
func cleanStaleSockets() {
	if runtime.GOOS == "windows" {
		return
	}
	active := map[string]bool{}
	for _, s := range allStates() {
		if s.IPC != "" {
			active[s.IPC] = true
		}
	}
	files, _ := filepath.Glob(filepath.Join(stateDir(), "*.sock"))
	for _, f := range files {
		if active[f] {
			continue
		}
		if fi, err := os.Stat(f); err == nil && time.Since(fi.ModTime()) > time.Hour {
			os.Remove(f)
		}
	}
}

func allStates() []State {
	files, _ := filepath.Glob(filepath.Join(stateDir(), "*.json"))
	var out []State
	for _, f := range files {
		if s, ok := readStateFile(f); ok {
			out = append(out, s)
		}
	}
	return out
}

// active: runner-nya masih hidup, atau baru saja dibuat dan runner belum sempat mendaftar.
func (s State) active() bool {
	if s.RunnerPid == 0 {
		return time.Since(time.Unix(s.Created, 0)) < 5*time.Second
	}
	return pidAlive(s.RunnerPid)
}

// hookStdinWait: agent menulis JSON segera setelah hook dijalankan, jadi batas ini hanya
// tercapai kalau stdin terbuka tapi memang tidak ada isinya (mis. shell milik agent).
const hookStdinWait = 2 * time.Second

// readHookInput membaca JSON yang dikirim agent lewat stdin. Tidak pernah memblokir
// lebih dari sebentar, karena tidak semua pemanggil menutup stdin.
func readHookInput() map[string]any {
	in, _ := readHookStdin(os.Stdin, hookStdinWait)
	return in
}

// readHookStdin: empty = tidak ada data sama sekali (terminal, /dev/null, EOF, atau
// stdin terbuka yang diam), artinya bukan panggilan hook.
func readHookStdin(f *os.File, wait time.Duration) (in map[string]any, empty bool) {
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice != 0 {
		return nil, true
	}
	type result struct {
		in    map[string]any
		empty bool
	}
	ch := make(chan result, 1)
	go func() {
		var m map[string]any
		// Decoder berhenti di akhir objek JSON, tidak menunggu stdin ditutup.
		err := json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&m)
		ch <- result{m, err == io.EOF}
	}()
	select {
	case r := <-ch:
		return r.in, r.empty
	case <-time.After(wait):
		return nil, true
	}
}

func sessionKey(args []string, in map[string]any) string {
	k := flagValue(args, "--session")
	if k == "" {
		k, _ = in["session_id"].(string)
	}
	if k == "" {
		k = os.Getenv("COMMANDCODE_SESSION_ID")
	}
	k = strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return -1
	}, k)
	if k == "" {
		return "default"
	}
	if len(k) > 64 {
		k = k[:64]
	}
	return k
}

func newToken() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// hookStart: ev adalah hook_event_name; kosong (OpenCode, toggle) dianggap giliran baru.
func hookStart(key string, delay int, ev string) {
	// Sudah menunggu / sudah tayang: start berulang (mis. tiap tool call) tidak membuka
	// jendela baru. Ditutup user di giliran ini: tool call berikutnya tidak membukanya lagi.
	if s, ok := readState(key); ok && (s.active() || s.Snoozed && strings.HasSuffix(ev, "ToolUse")) {
		return
	}
	s := State{Key: key, Token: newToken(), Manual: key == "manual", Created: time.Now().Unix()}
	if writeState(s) != nil {
		return
	}
	if spawnDetached("_run", key, s.Token, strconv.Itoa(delay)) != nil {
		os.Remove(statePath(key))
	}
}

func hookStop(key string) {
	s, ok := readState(key)
	if !ok {
		return
	}
	os.Remove(statePath(key))
	if s.IPC != "" {
		ipcSend(s.IPC, "quit") // runner juga akan menutup mpv, ini hanya supaya lebih cepat
	}
}

func agentsDir(key string) string { return filepath.Join(stateDir(), fileID(key)+".agents") }

// trackSubagent mencatat subagent yang sedang jalan sebagai satu file per agent_id
// (bukan field di State, karena beberapa subagent bisa mulai bersamaan).
func trackSubagent(key string, in map[string]any, running bool) {
	id, _ := in["agent_id"].(string)
	id = sessionKey(nil, map[string]any{"session_id": id}) // sanitasi nama file
	if id == "default" {
		return
	}
	p := filepath.Join(agentsDir(key), id)
	if !running {
		os.Remove(p)
		return
	}
	if os.MkdirAll(agentsDir(key), 0o755) == nil {
		os.WriteFile(p, nil, 0o644)
	}
}

// subagentsBusy: masih ada subagent yang jalan. Catatan yang lebih tua dari max_minutes
// dianggap basi (SubagentStop tidak datang, mis. agent dibunuh) dan dihapus.
func subagentsBusy(key string, maxMinutes int) bool {
	entries, _ := os.ReadDir(agentsDir(key))
	busy := false
	for _, e := range entries {
		fi, err := e.Info()
		if err == nil && (maxMinutes == 0 || time.Since(fi.ModTime()) < time.Duration(maxMinutes)*time.Minute) {
			busy = true
		} else {
			os.Remove(filepath.Join(agentsDir(key), e.Name()))
		}
	}
	return busy
}

// hookStopEvent: Stop saat subagent background masih jalan tidak menutup jendela; Stop
// berikutnya (setelah agent utama menerima hasil subagent) yang menutupnya. Permintaan
// izin/input selalu menutup, dan SessionEnd membuang semua catatan subagent.
func hookStopEvent(key string, in map[string]any) {
	ev, _ := in["hook_event_name"].(string)
	nt, _ := in["notification_type"].(string)
	switch {
	case ev == "SessionEnd":
		os.RemoveAll(agentsDir(key))
	case ev == "Notification" && nt != "idle_prompt":
	case subagentsBusy(key, loadConfig().MaxMinutes):
		return
	}
	hookStop(key)
}

func toggle() {
	closed := false
	for _, s := range allStates() {
		if s.active() {
			hookStop(s.Key)
			closed = true
		}
	}
	if closed {
		fmt.Println("brainrot ditutup")
		return
	}
	if unseenCount(playlist(loadConfig())) == 0 && len(favoritesList()) == 0 {
		fmt.Println("Belum ada video baru (yang sudah ditonton tidak diputar lagi).")
		if maybeFetch() || fetchRunning() {
			fmt.Println("Download berjalan di background, coba lagi sebentar lagi.")
		} else {
			fmt.Printf("Fetch baru saja dicoba; tunggu %s atau jalankan: brainrot fetch\n", fetchRetryGap)
		}
		return
	}
	hookStart("manual", 0, "")
	fmt.Println("brainrot dibuka (tutup: brainrot toggle, atau q di jendela)")
}

func ipcLatest(cmd ...string) { ipcLatestAll(cmd) }

// ipcLatestAll mengirim beberapa perintah ke jendela yang paling baru dibuka.
func ipcLatestAll(cmds ...[]string) {
	var best State
	for _, s := range allStates() {
		if s.IPC != "" && s.MpvPid != 0 && pidAlive(s.MpvPid) && s.Started > best.Started {
			best = s
		}
	}
	if best.IPC == "" {
		fmt.Println("tidak ada jendela brainrot yang terbuka")
		return
	}
	for _, c := range cmds {
		ipcSend(best.IPC, c...)
	}
}

// setVolume: "40" set langsung, "+10"/"-10" relatif; suara otomatis di-unmute.
func setVolume(args []string) {
	if len(args) != 1 {
		fmt.Println("pakai: brainrot volume <0-100 | +n | -n>")
		return
	}
	v := args[0]
	n, err := strconv.Atoi(strings.TrimPrefix(v, "+"))
	if err != nil {
		fmt.Println("volume harus angka, mis. 40, +10, -10")
		return
	}
	vol := []string{"set", "volume", strconv.Itoa(min(max(n, 0), 100))}
	if strings.HasPrefix(v, "+") || strings.HasPrefix(v, "-") {
		vol = []string{"add", "volume", strconv.Itoa(n)}
	}
	ipcLatestAll(vol, []string{"set", "mute", "no"})
}

func ipcSend(path string, cmd ...string) {
	b, _ := json.Marshal(map[string][]string{"command": cmd})
	w, err := ipcDial(path)
	if err != nil {
		return
	}
	defer w.Close()
	w.Write(append(b, '\n'))
}

// ipcGet membaca satu property mpv; "" kalau gagal (mis. Windows, pipe write-only).
func ipcGet(path, prop string) string {
	w, err := ipcDial(path)
	if err != nil {
		return ""
	}
	defer w.Close()
	r, ok := w.(io.Reader)
	if !ok {
		return ""
	}
	if c, ok := w.(interface{ SetDeadline(time.Time) error }); ok {
		c.SetDeadline(time.Now().Add(time.Second))
	}
	b, _ := json.Marshal(map[string][]string{"command": {"get_property", prop}})
	if _, err := w.Write(append(b, '\n')); err != nil {
		return ""
	}
	dec := json.NewDecoder(r)
	for {
		var m map[string]any
		if dec.Decode(&m) != nil {
			return ""
		}
		if _, ok := m["error"]; ok { // baris lain adalah event mpv
			return fmt.Sprint(m["data"])
		}
	}
}

// ipcPath memakai token sesi sebagai capability token. Nama socket tidak lagi
// dapat ditebak hanya dari session key.
func ipcPath(key, token string) string {
	id := fileID(key + "\x00" + token)
	if runtime.GOOS == "windows" {
		return `\\.\pipe\brainrot-` + id
	}
	p := filepath.Join(stateDir(), id+".sock")
	if len(p) > 100 { // batas path unix socket (104 di macOS, 108 di Linux)
		p = filepath.Join(os.TempDir(), "brainrot-"+id+".sock")
	}
	return p
}

func favoritesDir() string { return filepath.Join(cacheDir(), "favorites") }
func favQueueFile() string { return filepath.Join(cacheDir(), "favorites.queue") }
func blocksFile() string   { return filepath.Join(cacheDir(), "blocks.txt") }

// openerCmd: perintah pembuka browser yang dipakai script Lua (satu binary, argumen
// URL ditambahkan di sana). Windows memakai "cmd" karena rundll32 butuh koma.
func openerCmd() string {
	switch runtime.GOOS {
	case "darwin":
		return "open"
	case "windows":
		return "cmd"
	}
	return "xdg-open"
}

func isVideoExt(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".mp4", ".webm", ".mkv", ".mov":
		return true
	}
	return false
}

// favoritesList: video di folder favorit, tidak pernah dipangkas dropSeen/pruneCache.
func favoritesList() []string {
	var out []string
	filepath.WalkDir(favoritesDir(), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && isVideoExt(p) {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// processFavQueue menjalankan permintaan dari script Lua: "A\t<path>" menyalin video ke
// folder favorit (hardlink, jadi tidak makan disk), "D\t<path>" menghapusnya. File
// antrean di-rename dulu supaya dua jendela tidak memproses baris yang sama.
func processFavQueue() {
	q := favQueueFile()
	tmp := q + "." + strconv.Itoa(os.Getpid()) + ".tmp"
	if os.Rename(q, tmp) != nil {
		return
	}
	defer os.Remove(tmp)
	b, err := os.ReadFile(tmp)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		action, path, ok := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		if !ok || path == "" {
			continue
		}
		dst := filepath.Join(favoritesDir(), filepath.Base(path))
		switch action {
		case "A":
			if _, err := os.Stat(dst); err == nil {
				continue
			}
			if os.MkdirAll(favoritesDir(), 0o755) != nil {
				continue
			}
			if os.Link(path, dst) == nil {
				continue
			}
			copyFile(path, dst) // filesystem tanpa hardlink (mis. FAT/exFAT)
		case "D":
			os.Remove(dst)
		}
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

// sessionList: video baru dulu. Kalau stok baru habis, favorit diputar ulang sebagai
// gantinya (favorit sudah ada di seen.log, jadi tidak akan masuk lewat unseenPlaylist).
func sessionList(cfg Config) []string {
	if list := unseenPlaylist(cachedPlaylist(cfg), cachedSeen()); len(list) > 0 {
		return list
	}
	return shuffleList(favoritesList())
}

// playlistCache: topUp dipanggil tiap 3 detik, tapi folder video hanya perlu dipindai
// ulang kalau isinya berubah (mtime folder berubah saat file ditambah/dihapus).
var playlistCache struct {
	mu    sync.Mutex
	valid bool
	video time.Time
	local time.Time
	files []string
}

func cachedPlaylist(cfg Config) []string {
	video, _ := dirModTime(videosDir())
	local, _ := dirModTime(cfg.LocalDir)
	playlistCache.mu.Lock()
	defer playlistCache.mu.Unlock()
	if playlistCache.valid && playlistCache.video.Equal(video) && playlistCache.local.Equal(local) {
		return playlistCache.files
	}
	playlistCache.valid, playlistCache.video, playlistCache.local = true, video, local
	playlistCache.files = playlist(cfg)
	return playlistCache.files
}

func dirModTime(dir string) (time.Time, bool) {
	if dir == "" {
		return time.Time{}, false
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return time.Time{}, false
	}
	return fi.ModTime(), true
}

// runPlayer berjalan sebagai proses detached: tunggu delay, buka mpv, lalu tutup
// mpv begitu state hilang (hook stop) atau max_minutes habis.
func runPlayer(key, token string, delay int) {
	s, ok := readState(key)
	if !ok || s.Token != token {
		return
	}
	s.RunnerPid = os.Getpid()
	writeState(s)

	for end := time.Now().Add(time.Duration(delay) * time.Second); time.Now().Before(end); {
		time.Sleep(250 * time.Millisecond)
		if !stateValid(key, token) {
			return
		}
	}

	cfg := loadConfig()
	mpv, err := mpvPath()
	processFavQueue() // permintaan favorit yang tertinggal dari sesi sebelumnya
	list := sessionList(cfg)
	if err != nil || len(list) == 0 {
		removeStateIf(key, token)
		if len(list) == 0 {
			maybeFetch() // stok habis: isi diam-diam, jendela muncul di giliran berikutnya
		}
		return
	}

	id := fileID(key)
	m3u := filepath.Join(stateDir(), id+".m3u")
	count := filepath.Join(stateDir(), id+".count")
	idle := filepath.Join(stateDir(), id+".idle") // ada selama mpv kehabisan video
	os.WriteFile(m3u, []byte(strings.Join(list, "\n")+"\n"), 0o644)
	os.Remove(count)
	os.Remove(idle)
	defer os.Remove(m3u)
	defer os.Remove(count)
	defer os.Remove(idle)
	lua, inputConf := writeAssets()

	ipc := ipcPath(key, token)
	cleanStaleSockets()
	if runtime.GOOS != "windows" {
		defer os.Remove(ipc) // mpv tidak selalu menghapus socket-nya saat keluar
	}
	env, x11 := mpvEnv()
	args := []string{
		"--no-terminal", "--ytdl=no", "--title=brainrot",
		"--ontop", "--on-all-workspaces", "--keepaspect-window=no",
		"--geometry=" + cfg.Window, "--force-window=yes",
		// tanpa loop: video yang sudah ditonton tidak diulang. Saat playlist habis mpv
		// menunggu (idle) sampai topUp menambahkan video baru hasil fetch.
		"--idle=yes", "--keep-open=no",
		"--mute=" + yesNo(cfg.Mute), "--volume=" + strconv.Itoa(cfg.Volume), "--osd-font-size=22",
		"--input-ipc-server=" + ipc,
		"--input-conf=" + inputConf,
		"--script=" + lua,
		// satu opsi per flag: --script-opts memisah dengan koma, path bisa mengandung koma
		"--script-opts-append=brainrot-count=" + count,
		"--script-opts-append=brainrot-seen=" + seenLog(),
		"--script-opts-append=brainrot-idle=" + idle,
		"--script-opts-append=brainrot-favdir=" + favoritesDir(),
		"--script-opts-append=brainrot-favqueue=" + favQueueFile(),
		"--script-opts-append=brainrot-blocks=" + blocksFile(),
		"--script-opts-append=brainrot-opener=" + openerCmd(),
		"--playlist=" + m3u,
	}
	if !x11 {
		args = append(args, "--no-border")
	}
	args = append(args, platformMpvArgs(mpv)...)
	if vo := defaultVoArgs(cfg.MpvOpts); len(vo) > 0 {
		args = append(args, vo...)
	}
	args = append(args, cfg.MpvOpts...)

	cmd := exec.Command(mpv, args...)
	cmd.Env = env
	if cmd.Start() != nil {
		removeStateIf(key, token)
		return
	}
	if !secureIPCPath(ipc) {
		cmd.Process.Kill()
		cmd.Wait()
		removeStateIf(key, token)
		return
	}
	if x11 {
		go func() { // border dimatikan setelah jendela tampil; sebelum itu mpv ikut hang
			for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(150 * time.Millisecond) {
				if ipcGet(ipc, "vo-configured") == "true" {
					ipcSend(ipc, "set", "border", "no")
					return
				}
			}
		}()
	}
	started := time.Now()
	if s, ok := readState(key); ok && s.Token == token {
		s.MpvPid, s.IPC, s.Started = cmd.Process.Pid, ipc, started.Unix()
		writeState(s)
	}

	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	limit := time.Duration(cfg.MaxMinutes) * time.Minute
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	refill := time.NewTicker(3 * time.Second)
	defer refill.Stop()
	queued := map[string]bool{}
	for _, p := range list {
		queued[p] = true
	}
	var fetched time.Time
	exhausted, snooze := false, false
loop:
	for {
		select {
		case <-done:
			snooze = true // mpv keluar sendiri: ditutup user (q/ESC)
			break loop
		case <-refill.C:
			exhausted = !topUp(cfg, ipc, count, idle, queued, &fetched)
		case <-tick.C:
			processFavQueue()
			expired := !s.Manual && cfg.MaxMinutes > 0 && time.Since(started) > limit
			if expired || exhausted || !stateValid(key, token) {
				snooze = expired
				ipcSend(ipc, "quit")
				select {
				case <-done:
				case <-time.After(1500 * time.Millisecond):
					cmd.Process.Kill()
					<-done
				}
				break loop
			}
		}
	}
	n, _ := os.ReadFile(count)
	recordStats(key, strings.TrimSpace(string(n)), time.Since(started))
	if snooze {
		snoozeState(key, token)
	} else {
		removeStateIf(key, token)
	}
}

// snoozeState mengganti state sesi dengan penanda snooze (tanpa pid, jadi tidak pernah
// dianggap aktif). Prompt baru menimpanya, stop menghapusnya.
func snoozeState(key, token string) {
	if s, ok := readState(key); ok && s.Token == token {
		writeState(State{Key: key, Token: token, Manual: s.Manual, Snoozed: true})
	}
}

// topUp menambahkan video yang baru selesai didownload (dan belum ditonton) ke playlist
// mpv yang sedang tayang, lalu memicu fetch kalau stok menipis. Hasil false: mpv sudah
// kehabisan video, tidak ada fetch yang ditunggu, dan tidak ada video baru, jadi
// jendela ditutup (jendela hitam kosong lebih mengganggu daripada tidak ada jendela).
func topUp(cfg Config, ipc, count, idle string, queued map[string]bool, fetched *time.Time) bool {
	added := false
	for _, p := range unseenPlaylist(cachedPlaylist(cfg), cachedSeen()) {
		if !queued[p] {
			queued[p] = true
			ipcSend(ipc, "loadfile", p, "append-play")
			added = true
		}
	}
	b, _ := os.ReadFile(count)
	played, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if len(queued)-played < minUnseen && maybeFetch() {
		*fetched = time.Now()
	}
	_, err := os.Stat(idle)
	// fetch yang baru dipicu butuh sebentar sebelum fetch.lock-nya terlihat
	return added || err != nil || fetchRunning() || time.Since(*fetched) < 15*time.Second
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func writeAssets() (lua, inputConf string) {
	dir := filepath.Join(cacheDir(), "mpv")
	os.MkdirAll(dir, 0o755)
	lua, inputConf = filepath.Join(dir, "brainrot.lua"), filepath.Join(dir, "input.conf")
	for src, dst := range map[string]string{"assets/brainrot.lua": lua, "assets/input.conf": inputConf} {
		b, _ := assets.ReadFile(src)
		os.WriteFile(dst, b, 0o644)
	}
	return
}

// platformMpvArgs: jangan curi fokus keyboard dari terminal agent.
// --focus-on hanya ada di mpv baru, jadi dicek dulu (mpv menolak opsi yang tidak dikenal).
// defaultVoArgs: mpv --vo=gpu memakai Vulkan (libplacebo). Di Linux dengan
// XWayland itu memakan ~470 MB RAM dan 8x CPU dibanding XVideo untuk jendela
// sekecil ini (pengukuran 300x533: 16% vs 2% satu core, 474 MB vs 109 MB).
// "xv,gpu" = pakai XVideo dulu, tetap jatuh ke gpu kalau XVideo tidak ada.
// Bisa ditimpa lewat mpv_opts (mis. --vo=gpu).
func defaultVoArgs(user []string) []string {
	if runtime.GOOS != "linux" || os.Getenv("DISPLAY") == "" {
		return nil
	}
	for _, o := range user {
		if strings.HasPrefix(o, "--vo") || strings.HasPrefix(o, "--gpu-api") || strings.HasPrefix(o, "--gpu-context") {
			return nil
		}
	}
	return []string{"--vo=xv,gpu"}
}

func platformMpvArgs(mpv string) []string {
	var a []string
	if out, err := exec.Command(mpv, "--list-options").Output(); err == nil && strings.Contains(string(out), "--focus-on") {
		a = append(a, "--focus-on=never")
	}
	if runtime.GOOS == "darwin" {
		a = append(a, "--macos-app-activation-policy=accessory")
	}
	return a
}

// mpvEnv: di Wayland, --ontop dan posisi --geometry diabaikan compositor (tidak ada
// protokolnya). Kalau XWayland tersedia, mpv dipaksa ke X11 dengan menyembunyikan
// WAYLAND_DISPLAY, supaya jendela tetap di atas dan nempel di pojok. x11 = true berarti
// --no-border tidak boleh dipakai saat start: di XWayland (KWin) mpv 0.42 jadi hang
// (IPC dan input tidak dilayani), jadi border dimatikan lewat IPC setelah mpv jalan.
func mpvEnv() (env []string, x11 bool) {
	env = os.Environ()
	if runtime.GOOS != "linux" || os.Getenv("WAYLAND_DISPLAY") == "" || os.Getenv("DISPLAY") == "" {
		return env, false
	}
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "WAYLAND_DISPLAY=") {
			out = append(out, kv)
		}
	}
	return out, true
}

func playlist(cfg Config) []string {
	var out []string
	for _, dir := range []string{videosDir(), cfg.LocalDir} {
		if dir == "" {
			continue
		}
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && isVideoExt(p) {
				out = append(out, p)
			}
			return nil
		})
	}
	return out
}

// mpvPath: di Windows pilih mpv.exe secara eksplisit, karena mpv.com (wrapper console,
// didahulukan oleh PATHEXT) akan memunculkan jendela console.
func mpvPath() (string, error) {
	if runtime.GOOS == "windows" {
		return exec.LookPath("mpv.exe")
	}
	return exec.LookPath("mpv")
}
