package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestParseConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	os.WriteFile(p, []byte("delay = 3\nmute = no\nwindow=\"400x700+0+0\"\n# source = x\nsource = ytsearch5:cats\nmpv_opts = --volume=60 --speed=1.2\n"), 0o644)
	f, _ := os.Open(p)
	defer f.Close()
	c := defaultConfig()
	parseConfig(f, &c)
	if c.Delay != 3 || c.Mute || c.Window != "400x700+0+0" || len(c.Sources) != 1 || len(c.MpvOpts) != 2 {
		t.Fatalf("config salah: %+v", c)
	}
}

func TestSessionKey(t *testing.T) {
	t.Setenv("COMMANDCODE_SESSION_ID", "")
	cases := []struct {
		args []string
		in   map[string]any
		want string
	}{
		{nil, nil, "default"},
		{nil, map[string]any{"session_id": "abc-123"}, "abc-123"},
		{[]string{"--session", "opencode-x/../y"}, nil, "opencode-x..y"},
	}
	for _, c := range cases {
		if got := sessionKey(c.args, c.in); got != c.want {
			t.Errorf("sessionKey(%v, %v) = %q, mau %q", c.args, c.in, got, c.want)
		}
	}
}

func TestMergeHooksKeepsOtherHooks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	orig := `{"model":"x","hooks":{"Stop":[{"hooks":[{"type":"command","command":"notify-send done"}]}]}}`
	os.WriteFile(p, []byte(orig), 0o644)
	ev := map[string]string{"UserPromptSubmit": "start", "Stop": "stop"}

	for i := 0; i < 2; i++ { // dua kali: harus idempotent
		if err := mergeHooks(p, ev, true); err != nil {
			t.Fatal(err)
		}
	}
	var root map[string]any
	b, _ := os.ReadFile(p)
	json.Unmarshal(b, &root)
	hooks := root["hooks"].(map[string]any)
	if root["model"] != "x" || len(hooks["Stop"].([]any)) != 2 || len(hooks["UserPromptSubmit"].([]any)) != 1 {
		t.Fatalf("hasil merge salah: %s", b)
	}
	if !installed(Agent{File: p, Events: ev}) {
		t.Fatal("installed() harus true")
	}

	if err := mergeHooks(p, ev, false); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p)
	if strings.Contains(string(b), "brainrot") || !strings.Contains(string(b), "notify-send") {
		t.Fatalf("uninstall salah: %s", b)
	}
}

func TestMergeHooksRefusesInvalidJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(p, []byte("{ // komentar"), 0o644)
	if err := mergeHooks(p, map[string]string{"Stop": "stop"}, true); err == nil {
		t.Fatal("harus menolak JSON tidak valid")
	}
	if b, _ := os.ReadFile(p); string(b) != "{ // komentar" {
		t.Fatal("file tidak boleh diubah")
	}
}

func TestShellQuote(t *testing.T) {
	if got, want := shellQuote(`/tmp/brainrot agent/$(touch /tmp/pwned);'x`), `'/tmp/brainrot agent/$(touch /tmp/pwned);'\''x'`; got != want {
		t.Fatalf("shellQuote() = %q, want %q", got, want)
	}
}

func TestPurgeDataDirRefusesBroadPaths(t *testing.T) {
	for _, path := range []string{"/", t.TempDir(), filepath.Dir(t.TempDir())} {
		if err := purgeDataDir(path); err == nil {
			t.Fatalf("purgeDataDir(%q) harus ditolak", path)
		}
	}
}

func TestPurgeDataDirAllowsBrainrotDir(t *testing.T) {
	parent := t.TempDir()
	path := filepath.Join(parent, "brainrot")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "marker"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := purgeDataDir(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("direktori brainrot belum dihapus: %v", err)
	}
}

func TestIPCPathUsesSessionToken(t *testing.T) {
	if a, b := ipcPath("session", "token-a"), ipcPath("session", "token-b"); a == b {
		t.Fatalf("IPC path tidak boleh sama untuk token berbeda: %q", a)
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.0", "1.2.0", 0},
		{"v1.2.0", "1.2.1", -1},
		{"1.3.0", "1.2.9", 1},
		{"1.2", "1.2.0", 0},
		{"1.2.0-rc1", "1.2.0", 0},
		{"2.0.0", "10.0.0", -1}, // harus numerik, bukan perbandingan string
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q, %q) = %d, mau %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseVersion(t *testing.T) {
	for in, want := range map[string][3]int{
		"v1.2.3":      {1, 2, 3},
		"1.2":         {1, 2, 0},
		"dev":         {0, 0, 0},
		"2.0.0-beta1": {2, 0, 0},
	} {
		if got := parseVersion(in); got != want {
			t.Errorf("parseVersion(%q) = %v, mau %v", in, got, want)
		}
	}
}

func TestResolveVersionLDOverridesDev(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "v1.2.3"
	if got := resolveVersion(); got != "1.2.3" {
		t.Fatalf("resolveVersion() = %q, mau %q", got, "1.2.3")
	}
}

func TestUpdateStateRoundTrip(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	want := updateState{
		Latest: "1.4.0", URL: "https://example.test/rel",
		CheckedAt: 100, LastTry: 200, NotifiedVersion: "1.4.0", NotifiedAt: 300,
	}
	writeUpdateState(want)
	if got := readUpdateState(); got != want {
		t.Fatalf("update state = %+v, mau %+v", got, want)
	}
}

func TestUpdateCheckEnabled(t *testing.T) {
	t.Setenv("BRAINROT_CONFIG", t.TempDir()) // tanpa file config -> default aktif
	t.Setenv("BRAINROT_NO_UPDATE_CHECK", "")
	if !updateCheckEnabled() {
		t.Fatal("cek update harus aktif secara default")
	}
	t.Setenv("BRAINROT_NO_UPDATE_CHECK", "1")
	if updateCheckEnabled() {
		t.Fatal("BRAINROT_NO_UPDATE_CHECK harus mematikan cek update")
	}
}

func TestStopWaitsForSubagents(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	t.Setenv("BRAINROT_CONFIG", t.TempDir())
	key := "sess"
	writeState(State{Key: key, Token: "t", RunnerPid: os.Getpid()})
	trackSubagent(key, map[string]any{"agent_id": "a1"}, true)

	hookStopEvent(key, map[string]any{"hook_event_name": "Stop"})
	if _, ok := readState(key); !ok {
		t.Fatal("Stop menutup jendela padahal subagent masih jalan")
	}
	trackSubagent(key, map[string]any{"agent_id": "a1"}, false)
	hookStopEvent(key, map[string]any{"hook_event_name": "Stop"})
	if _, ok := readState(key); ok {
		t.Fatal("Stop tidak menutup jendela setelah subagent selesai")
	}

	writeState(State{Key: key, Token: "t", RunnerPid: os.Getpid()})
	trackSubagent(key, map[string]any{"agent_id": "a2"}, true)
	hookStopEvent(key, map[string]any{"hook_event_name": "Notification", "notification_type": "permission_prompt"})
	if _, ok := readState(key); ok {
		t.Fatal("permintaan izin harus selalu menutup jendela")
	}
}

func TestUnseenPlaylistNeverReplays(t *testing.T) {
	got := unseenPlaylist([]string{"a", "b", "c", "d", "e"}, map[string]int{"a": 3, "c": 1, "e": 2})
	if len(got) != 2 || got[0] == got[1] || (got[0] != "b" && got[0] != "d") || (got[1] != "b" && got[1] != "d") {
		t.Fatalf("hanya video yang belum ditonton yang boleh masuk: %v", got)
	}
	if got := unseenPlaylist([]string{"a"}, map[string]int{"a": 1}); len(got) != 0 {
		t.Fatalf("semua sudah ditonton harus kosong: %v", got)
	}
}

func TestDropSeenKeepsLocalDir(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	local := t.TempDir()
	os.MkdirAll(videosDir(), 0o755)
	seenVid, newVid, localVid := filepath.Join(videosDir(), "s.mp4"), filepath.Join(videosDir(), "n.mp4"), filepath.Join(local, "l.mp4")
	for _, p := range []string{seenVid, newVid, localVid} {
		os.WriteFile(p, []byte("x"), 0o644)
	}
	os.WriteFile(seenLog(), []byte(seenVid+"\n"+localVid+"\n"), 0o644)
	dropSeen()
	if _, err := os.Stat(seenVid); err == nil {
		t.Fatal("video download yang sudah ditonton harus dihapus")
	}
	for _, p := range []string{newVid, localVid} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s tidak boleh dihapus", p)
		}
	}
}

func TestMaybeFetchThrottled(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	touch(fetchTry())
	if maybeFetch() {
		t.Fatal("fetch baru saja dicoba: tidak boleh dipicu lagi")
	}
	os.Remove(fetchTry())
	os.WriteFile(fetchLock(), nil, 0o644)
	if maybeFetch() {
		t.Fatal("fetch masih jalan: tidak boleh dipicu lagi")
	}
}

func TestFetchLockDeadOwner(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	os.WriteFile(fetchLock(), []byte("999999999"), 0o644) // PID yang tidak ada
	if fetchRunning() {
		t.Fatal("lock dari proses yang sudah mati harus dianggap basi")
	}
	unlock, ok := lockFetch()
	if !ok {
		t.Fatal("lock basi harus bisa diambil alih")
	}
	if !fetchRunning() {
		t.Fatal("lock milik proses ini harus terlihat jalan")
	}
	unlock()
}

func TestTopUp(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	os.MkdirAll(videosDir(), 0o755)
	touch(fetchTry()) // jangan sampai test memicu fetch sungguhan
	dir := t.TempDir()
	ipc, count, idle := filepath.Join(dir, "x.sock"), filepath.Join(dir, "count"), filepath.Join(dir, "idle")
	old, fresh, watched := filepath.Join(videosDir(), "old.mp4"), filepath.Join(videosDir(), "new.mp4"), filepath.Join(videosDir(), "w.mp4")
	for _, p := range []string{old, fresh, watched} {
		os.WriteFile(p, []byte("x"), 0o644)
	}
	os.WriteFile(seenLog(), []byte(watched+"\n"), 0o644)
	queued := map[string]bool{old: true}
	var fetched time.Time

	if !topUp(Config{}, ipc, count, idle, queued, &fetched) || !queued[fresh] || queued[watched] {
		t.Fatalf("video baru harus ditambahkan, yang sudah ditonton tidak: %v", queued)
	}
	os.WriteFile(idle, nil, 0o644)
	if topUp(Config{}, ipc, count, idle, queued, &fetched) {
		t.Fatal("stok habis, tidak ada fetch, tidak ada video baru: jendela harus ditutup")
	}
	os.WriteFile(fetchLock(), nil, 0o644)
	if !topUp(Config{}, ipc, count, idle, queued, &fetched) {
		t.Fatal("fetch masih jalan: jendela harus menunggu")
	}
}

func TestCompactSeen(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	os.WriteFile(seenLog(), []byte("a\nb\ngone\na\n"), 0o644)
	compactSeen([]string{"a", "b", "c"})
	b, _ := os.ReadFile(seenLog())
	if string(b) != "b\na\n" {
		t.Fatalf("seen.log salah: %q", b)
	}
	if n := unseenCount([]string{"a", "b", "c"}); n != 1 {
		t.Fatalf("unseen = %d, mau 1", n)
	}
}

func TestCompactSeenEmpty(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	os.WriteFile(seenLog(), []byte("gone\n"), 0o644)
	compactSeen([]string{"a"})
	if b, _ := os.ReadFile(seenLog()); string(b) != "" {
		t.Fatalf("seen.log harus kosong: %q", b)
	}
}

func TestPruneCacheSeenFirst(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	os.MkdirAll(videosDir(), 0o755)
	mb := make([]byte, 1<<20)
	now := time.Now()
	for i, name := range []string{"old-unseen", "seen-recent", "seen-long-ago", "new-unseen"} {
		p := filepath.Join(videosDir(), name+".mp4")
		os.WriteFile(p, mb, 0o644)
		os.Chtimes(p, now, now.Add(time.Duration(i)*time.Minute))
	}
	v := func(n string) string { return filepath.Join(videosDir(), n+".mp4") }
	os.WriteFile(seenLog(), []byte(v("seen-long-ago")+"\n"+v("seen-recent")+"\n"), 0o644)
	pruneCache(2)
	for _, n := range []string{"seen-long-ago", "seen-recent"} {
		if _, err := os.Stat(v(n)); err == nil {
			t.Fatalf("%s harus dihapus duluan", n)
		}
	}
	for _, n := range []string{"old-unseen", "new-unseen"} {
		if _, err := os.Stat(v(n)); err != nil {
			t.Fatalf("%s yang belum ditonton tidak boleh dihapus", n)
		}
	}
}

// Template config yang ditulis `install`/`config` harus sama dengan default di kode,
// supaya user dengan dan tanpa file config mendapat perilaku yang sama.
func TestDefaultConfigMatchesTemplate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	os.WriteFile(p, []byte(defaultConfigText), 0o644)
	f, _ := os.Open(p)
	defer f.Close()
	var c Config
	parseConfig(f, &c)
	d := defaultConfig()
	if d.Volume != 60 || c.Volume != d.Volume {
		t.Fatalf("volume default %d, template %d, mau 60", d.Volume, c.Volume)
	}
	if c.Delay != d.Delay || c.Window != d.Window || c.Mute != d.Mute || c.MaxMinutes != d.MaxMinutes ||
		c.MaxCacheMB != d.MaxCacheMB || c.MaxHeight != d.MaxHeight || c.UpdateCheck != d.UpdateCheck {
		t.Fatalf("template beda dari default:\ntemplate %+v\ndefault  %+v", c, d)
	}
}

func TestClearCache(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	c := func(n string) string { return filepath.Join(cacheDir(), n) }
	setup := func() {
		os.MkdirAll(videosDir(), 0o755)
		os.WriteFile(filepath.Join(videosDir(), "a.mp4"), []byte("x"), 0o644)
		for _, n := range []string{"seen.log", "archive.txt", "stats.log", "last-fetch"} {
			os.WriteFile(c(n), []byte("x\n"), 0o644)
		}
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }

	setup()
	if clearCache(nil) != 0 {
		t.Fatal("clear gagal")
	}
	for _, p := range []string{videosDir(), seenLog(), c("last-fetch"), c("fetch.lock")} {
		if exists(p) {
			t.Fatalf("%s harus terhapus", p)
		}
	}
	if !exists(c("archive.txt")) || !exists(c("stats.log")) {
		t.Fatal("archive.txt dan stats.log harus tetap ada")
	}

	setup()
	if clearCache([]string{"--all"}) != 0 || exists(c("archive.txt")) || !exists(c("stats.log")) {
		t.Fatal("--all harus ikut menghapus archive.txt tapi tidak stats.log")
	}

	setup()
	os.WriteFile(c("fetch.lock"), nil, 0o644)
	if clearCache(nil) == 0 || !exists(filepath.Join(videosDir(), "a.mp4")) {
		t.Fatal("clear harus menolak saat fetch masih jalan")
	}
	os.Remove(c("fetch.lock"))

	if clearCache([]string{"--al"}) == 0 {
		t.Fatal("flag tidak dikenal harus ditolak")
	}

	writeState(State{Key: "k", Token: "t", Created: time.Now().Unix()})
	if clearCache(nil) == 0 || !exists(filepath.Join(videosDir(), "a.mp4")) {
		t.Fatal("clear harus menolak saat jendela masih terbuka")
	}
}

func TestSnoozeAfterUserClose(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	writeState(State{Key: "k", Token: "t", RunnerPid: os.Getpid(), MpvPid: 1, IPC: "x", Created: time.Now().Unix()})
	snoozeState("k", "t")
	s, ok := readState("k")
	if !ok || !s.Snoozed || s.active() || s.IPC != "" {
		t.Fatalf("state harus jadi penanda snooze yang tidak aktif: %+v", s)
	}
	for _, ev := range []string{"PostToolUse", "PreToolUse"} {
		hookStart("k", 0, ev)
		if s, _ := readState("k"); s.Token != "t" || !s.Snoozed {
			t.Fatalf("%s tidak boleh membuka jendela lagi setelah ditutup user", ev)
		}
	}
	hookStop("k")
	if _, ok := readState("k"); ok {
		t.Fatal("stop harus menghapus penanda snooze")
	}

	writeState(State{Key: "k", Token: "baru"})
	snoozeState("k", "t")
	if s, _ := readState("k"); s.Snoozed {
		t.Fatal("runner lama tidak boleh men-snooze sesi yang sudah di-start ulang")
	}
}

func TestParseBlocks(t *testing.T) {
	got := parseBlocks([]byte("# komentar\n\nUCabc_-123\nUCabc_-123\nUC two!\n"))
	want := []string{"UCabc_-123", "UCtwo"}
	if len(got) != len(want) {
		t.Fatalf("parseBlocks = %v, mau %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("parseBlocks = %v, mau %v", got, want)
		}
	}
}

func TestChannelIDFromName(t *testing.T) {
	cases := map[string]string{
		"dQw4w9WgXcQ [UCabc_-].mp4": "UCabc_-",
		"dQw4w9WgXcQ.mp4":           "",
		"lokal [bukan channel].mov": "", // bukan satu ID utuh: jangan dianggap channel
		"dQw4w9WgXcQ [NA].mp4":      "", // yt-dlp: channel_id tidak tersedia
	}
	for name, want := range cases {
		if got := channelIDFromName(name); got != want {
			t.Errorf("channelIDFromName(%q) = %q, mau %q", name, got, want)
		}
	}
}

func TestMatchFilterBlocks(t *testing.T) {
	base := matchFilter(nil)
	if strings.Contains(base, "channel_id") || !strings.Contains(base, "duration < 90") {
		t.Fatalf("filter dasar salah: %q", base)
	}
	with := matchFilter([]string{"UCa", "UCb"})
	if !strings.Contains(with, "& channel_id != UCa") || !strings.Contains(with, "& channel_id != UCb") {
		t.Fatalf("channel diblokir tidak masuk filter: %q", with)
	}
}

func TestFavQueue(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	src := filepath.Join(t.TempDir(), "dQw4w9WgXcQ [UCx].mp4")
	if err := os.WriteFile(src, []byte("isi video"), 0o644); err != nil {
		t.Fatal(err)
	}
	fav := filepath.Join(favoritesDir(), filepath.Base(src))

	os.WriteFile(favQueueFile(), []byte("A\t"+src+"\n"), 0o644)
	processFavQueue()
	if b, err := os.ReadFile(fav); err != nil || string(b) != "isi video" {
		t.Fatalf("favorit tidak tersimpan: %v %q", err, b)
	}
	if _, err := os.Stat(favQueueFile()); !os.IsNotExist(err) {
		t.Fatal("antrean seharusnya sudah diproses")
	}

	os.WriteFile(favQueueFile(), []byte("D\t"+src+"\n"), 0o644)
	processFavQueue()
	if _, err := os.Stat(fav); !os.IsNotExist(err) {
		t.Fatal("favorit tidak terhapus")
	}
}

func TestSessionListFallsBackToFavorites(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	os.MkdirAll(favoritesDir(), 0o755)
	os.MkdirAll(videosDir(), 0o755)
	fav := filepath.Join(favoritesDir(), "dQw4w9WgXcQ [UCx].mp4")
	os.WriteFile(fav, []byte("x"), 0o644)
	os.WriteFile(seenLog(), []byte(fav+"\n"), 0o644)
	got := sessionList(Config{})
	if len(got) != 1 || got[0] != fav {
		t.Fatalf("favorit harus diputar saat tidak ada video baru: %v", got)
	}
}

func TestCachedPlaylistUpdates(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	os.MkdirAll(videosDir(), 0o755)
	a := filepath.Join(videosDir(), "a.mp4")
	os.WriteFile(a, []byte("x"), 0o644)
	if got := cachedPlaylist(Config{}); len(got) != 1 {
		t.Fatalf("playlist awal = %v", got)
	}
	b := filepath.Join(videosDir(), "b.mp4")
	os.WriteFile(b, []byte("x"), 0o644)
	if got := cachedPlaylist(Config{}); len(got) != 2 {
		t.Fatalf("video baru tidak terdeteksi: %v", got)
	}
}

func TestDropBlocked(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	os.MkdirAll(videosDir(), 0o755)
	blocked := filepath.Join(videosDir(), "dQw4w9WgXcQ [UCblok].mp4")
	kept := filepath.Join(videosDir(), "dQw4w9WgXcQ [UClain].mp4")
	plain := filepath.Join(videosDir(), "lokal.mp4")
	for _, p := range []string{blocked, kept, plain} {
		os.WriteFile(p, []byte("x"), 0o644)
	}
	os.WriteFile(blocksFile(), []byte("# channel tidak tertarik\nUCblok\n"), 0o644)
	dropBlocked()
	if _, err := os.Stat(blocked); !os.IsNotExist(err) {
		t.Fatal("video channel terblokir harus dihapus")
	}
	for _, p := range []string{kept, plain} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s tidak boleh dihapus", p)
		}
	}
}

func TestFetchBudget(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	os.MkdirAll(videosDir(), 0o755)
	cfg := Config{MaxCacheMB: 500}
	if got := fetchTarget(cfg); got != 60 {
		t.Fatalf("fetchTarget(500MB) = %d, mau 60", got)
	}
	if got := cacheNeed(cfg); got != 60 {
		t.Fatalf("cacheNeed saat kosong = %d, mau 60", got)
	}
	if got := fetchTarget(Config{MaxCacheMB: 30}); got != minUnseen {
		t.Fatalf("fetchTarget(30MB) = %d, mau %d", got, minUnseen)
	}
	for i := 0; i < 60; i++ {
		os.WriteFile(filepath.Join(videosDir(), fmt.Sprintf("v%02d.mp4", i)), []byte("x"), 0o644)
	}
	if got := cacheNeed(cfg); got != 0 {
		t.Fatalf("cacheNeed saat penuh = %d, mau 0", got)
	}
	if got := minInt(7, 10); got != 7 {
		t.Fatalf("minInt = %d", got)
	}
}

func TestCleanStaleSockets(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("socket unix saja")
	}
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	os.MkdirAll(stateDir(), 0o700)
	past := time.Now().Add(-2 * time.Hour)
	basi := filepath.Join(stateDir(), "basi.sock")
	aktif := filepath.Join(stateDir(), "aktif.sock")
	for _, p := range []string{basi, aktif} {
		os.WriteFile(p, nil, 0o600)
		os.Chtimes(p, past, past)
	}
	if err := writeState(State{Key: "uji", IPC: aktif}); err != nil {
		t.Fatal(err)
	}
	cleanStaleSockets()
	if _, err := os.Stat(basi); !os.IsNotExist(err) {
		t.Fatal("socket basi harus dihapus")
	}
	if _, err := os.Stat(aktif); err != nil {
		t.Fatal("socket milik sesi aktif tidak boleh dihapus")
	}
}

func TestFormatSort(t *testing.T) {
	if got := formatSort(480); got != "res:480,vcodec:h264,acodec:m4a" {
		t.Fatalf("formatSort(480) = %q", got)
	}
}

func TestOpencodePluginTracksSubagents(t *testing.T) {
	p := opencodePlugin()
	for _, marker := range []string{
		"const kids = new Map()",
		"const parentDone = new Set()",
		"addKid(root, id)",
		"removeKid(root, id)",
		`type === "session.idle" && isChild`,
	} {
		if !strings.Contains(p, marker) {
			t.Fatalf("plugin opencode tidak mengandung %q", marker)
		}
	}
}

func TestDefaultVoArgs(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("khusus Linux")
	}
	t.Setenv("DISPLAY", ":0")
	if got := defaultVoArgs(nil); len(got) != 1 || got[0] != "--vo=xv,gpu" {
		t.Fatalf("defaultVoArgs kosong = %v", got)
	}
	for _, o := range []string{"--vo=gpu", "--gpu-api=opengl", "--gpu-context=wayland"} {
		if got := defaultVoArgs([]string{o}); got != nil {
			t.Fatalf("mpv_opts %s harus menimpa default, dapat %v", o, got)
		}
	}
	t.Setenv("DISPLAY", "")
	if got := defaultVoArgs(nil); got != nil {
		t.Fatalf("tanpa DISPLAY jangan pasang xv: %v", got)
	}
}

func TestPauseResume(t *testing.T) {
	t.Setenv("BRAINROT_CACHE", t.TempDir())
	t.Setenv("COMMANDCODE_SESSION_ID", "")
	if _, off := pausedUntil(); off {
		t.Fatal("awalnya harus aktif")
	}
	writeState(State{Key: "a", Token: "t"})
	if pauseAll(nil) != 0 {
		t.Fatal("stop gagal")
	}
	if until, off := pausedUntil(); !off || !until.IsZero() {
		t.Fatal("stop tanpa durasi harus tanpa batas waktu")
	}
	if _, ok := readState("a"); ok {
		t.Fatal("stop harus menutup sesi yang berjalan")
	}
	resume()
	if _, off := pausedUntil(); off {
		t.Fatal("start harus mengaktifkan lagi")
	}
	if pauseAll([]string{"30"}) != 0 {
		t.Fatal("stop 30 gagal")
	}
	if until, off := pausedUntil(); !off || time.Until(until) < 29*time.Minute || time.Until(until) > 30*time.Minute {
		t.Fatalf("durasi salah: %v", until)
	}
	os.WriteFile(pauseFile(), []byte("1"), 0o644)
	if _, off := pausedUntil(); off {
		t.Fatal("harus aktif sendiri setelah durasi habis")
	}
	for _, bad := range []string{"x", "-5m", "0"} {
		if pauseAll([]string{bad}) == 0 {
			t.Errorf("durasi %q harus ditolak", bad)
		}
	}
}

func TestManualCall(t *testing.T) {
	t.Setenv("COMMANDCODE_SESSION_ID", "")
	if !manualCall(nil, true) || manualCall(nil, false) || manualCall([]string{"--session", "opencode-x"}, true) {
		t.Fatal("panggilan hook dan manual tertukar")
	}
	t.Setenv("COMMANDCODE_SESSION_ID", "x")
	if manualCall(nil, true) {
		t.Fatal("hook Command Code dianggap manual")
	}
}

func TestReadHookStdin(t *testing.T) {
	for _, c := range []struct {
		name, data string
		closed     bool
		empty      bool
	}{
		{"json tanpa EOF", `{"session_id":"a"}`, false, false},
		{"json", `{"session_id":"a"}`, true, false},
		{"EOF", "", true, true},
		{"terbuka tapi diam", "", false, true},
	} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		w.WriteString(c.data)
		if c.closed {
			w.Close()
		}
		in, empty := readHookStdin(r, 200*time.Millisecond)
		if empty != c.empty || !empty && in["session_id"] != "a" {
			t.Errorf("%s: in=%v empty=%v", c.name, in, empty)
		}
		w.Close()
		r.Close()
	}
}
