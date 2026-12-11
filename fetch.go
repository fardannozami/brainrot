package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// fetchAll mengunduh short video dari semua source ke cache, lalu memangkas cache.
func fetchAll(cfg Config, verbose bool) int {
	ytdlp, err := exec.LookPath("yt-dlp")
	if err != nil {
		compactSeen(playlist(cfg)) // tetap rapikan riwayat walau fetch tidak bisa jalan
		if verbose {
			fmt.Println("yt-dlp belum terpasang. Lihat: brainrot doctor")
		}
		return 1
	}
	os.MkdirAll(videosDir(), 0o755)
	unlock, ok := lockFetch()
	if !ok {
		if verbose {
			fmt.Println("fetch lain masih jalan")
		}
		return 0
	}
	defer unlock()
	touch(fetchTry())
	// yt-dlp yang macet (mis. jaringan putus) dihentikan sebelum lock dianggap basi,
	// supaya tidak ada dua fetch yang menulis ke cache bersamaan.
	ctx, cancel := context.WithTimeout(context.Background(), fetchLockStale-5*time.Minute)
	defer cancel()

	// Feed pribadi dulu; kalau tidak ada browser yang login, pakai source dari config/default.
	// Stok sudah penuh: tidak perlu menebak feed, jadi hemat satu proses yt-dlp.
	var chans []string
	if cacheNeed(cfg) > 0 {
		spec, ch := personalChannels(ctx, ytdlp, cookieSpecs(cfg), verbose)
		chans = ch
		if len(chans) > 0 {
			if verbose {
				fmt.Printf("feed pribadi: %d channel dari %s\n", len(chans), spec)
			}
			if len(chans) > 8 {
				chans = chans[:8]
			}
			for _, ch := range chans {
				need := cacheNeed(cfg)
				if need == 0 {
					break
				}
				download(ctx, ytdlp, cfg, ch+"/shorts", minInt(need, 10), verbose)
			}
		}
	}
	sources := cfg.Sources
	if len(sources) == 0 && len(chans) == 0 {
		sources = defaultSources
	}
	for _, src := range sources {
		need := cacheNeed(cfg)
		if need == 0 {
			break
		}
		download(ctx, ytdlp, cfg, src, minInt(need, 15), verbose)
	}
	dropSeen()
	dropBlocked()
	pruneCache(cfg.MaxCacheMB)
	compactSeen(playlist(cfg))
	n := len(playlist(Config{}))
	if n > 0 {
		touch(filepath.Join(cacheDir(), "last-fetch"))
	}
	if verbose {
		fmt.Printf("cache: %d video di %s\n", n, videosDir())
	}
	return 0
}

const (
	fetchLockStale = 30 * time.Minute // lock lebih tua dari ini dianggap sisa fetch yang di-kill
	fetchRetryGap  = 5 * time.Minute  // jeda minimal antar fetch yang dipicu stok video habis
)

func fetchLock() string { return filepath.Join(cacheDir(), "fetch.lock") }
func fetchTry() string  { return filepath.Join(cacheDir(), "fetch-try") }

// fetchRunning: ada fetch yang sedang jalan.
func fetchRunning() bool {
	_, err := os.Stat(fetchLock())
	return err == nil && !lockStale(fetchLock())
}

// lockStale: lock sisa fetch yang sudah mati. fetch.lock berisi PID pemiliknya, jadi
// fetch yang di-kill (Ctrl+C, binary diganti) tidak memblokir fetch berikutnya sampai
// fetchLockStale lewat; lock tanpa PID tetap memakai batas umur.
func lockStale(lock string) bool {
	fi, err := os.Stat(lock)
	if err != nil {
		return false
	}
	if time.Since(fi.ModTime()) > fetchLockStale {
		return true
	}
	b, _ := os.ReadFile(lock)
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	return err == nil && !pidAlive(pid)
}

// fetchTarget: banyaknya video yang dicari per fetch. Cukup untuk belasan menit
// menonton; tanpa batas ini yt-dlp dijalankan untuk semua channel dan source
// (proses Python yang berat) walau cache sudah penuh.
func fetchTarget(cfg Config) int {
	t := cfg.MaxCacheMB / 3 // ±3 MB per video (perkiraan longgar; H.264 360p biasanya lebih kecil)
	if t < minUnseen {
		t = minUnseen
	}
	if t > 60 {
		t = 60
	}
	return t
}

// cacheNeed: berapa video lagi yang perlu dicari; 0 berarti stok sudah cukup.
func cacheNeed(cfg Config) int {
	if n := len(playlist(cfg)); n < fetchTarget(cfg) {
		return fetchTarget(cfg) - n
	}
	return 0
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// maybeFetch memicu fetch di background saat stok video yang belum ditonton menipis,
// paling sering tiap fetchRetryGap supaya tidak membanjiri YouTube (hook start bisa
// datang tiap tool call).
func maybeFetch() bool {
	if fetchRunning() {
		return false
	}
	if fi, err := os.Stat(fetchTry()); err == nil && time.Since(fi.ModTime()) < fetchRetryGap {
		return false
	}
	touch(fetchTry())
	return spawnDetached("fetch") == nil
}

// lockFetch mengambil fetch.lock supaya hanya satu fetch (atau clear) yang jalan.
func lockFetch() (unlock func(), ok bool) {
	os.MkdirAll(cacheDir(), 0o755)
	lock := fetchLock()
	if lockStale(lock) {
		os.Remove(lock) // lock basi dari fetch yang di-kill
	}
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, false
	}
	f.WriteString(strconv.Itoa(os.Getpid()))
	f.Close()
	return func() { os.Remove(lock) }, true
}

// clearCache menghapus video di cache beserta riwayat tontonannya. archive.txt tetap
// disimpan supaya video yang sama tidak didownload ulang; --all ikut menghapusnya.
// stats.log tidak disentuh.
func clearCache(args []string) int {
	all := false
	for _, a := range args {
		if a != "--all" {
			fmt.Println("pakai: brainrot clear [--all]")
			return 1
		}
		all = true
	}
	for _, s := range allStates() {
		if s.active() {
			fmt.Println("jendela brainrot masih terbuka; tutup dulu: brainrot toggle")
			return 1
		}
	}
	unlock, ok := lockFetch() // fetch tidak boleh menulis ke folder yang sedang dihapus
	if !ok {
		fmt.Println("fetch masih jalan; coba lagi setelah selesai")
		return 1
	}
	defer unlock()

	var freed int64
	filepath.WalkDir(videosDir(), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			freed += fi.Size()
		}
		return nil
	})
	// last-fetch ikut dihapus supaya sesi agent berikutnya langsung fetch ulang.
	targets := []string{videosDir(), filepath.Join(cacheDir(), "tmp"), seenLog(), filepath.Join(cacheDir(), "last-fetch"), fetchTry()}
	if all {
		targets = append(targets, filepath.Join(cacheDir(), "archive.txt"))
	}
	for _, p := range targets {
		if err := os.RemoveAll(p); err != nil {
			fmt.Println("gagal menghapus:", err)
			return 1
		}
	}
	fmt.Printf("cache dibersihkan (%.1f MB)\n", float64(freed)/(1<<20))
	if all {
		fmt.Println("archive ikut dihapus: video lama bisa didownload ulang")
	}
	fmt.Println("isi ulang sekarang: brainrot fetch")
	return 0
}

// download mengunduh maksimal max short video dari src.
func download(ctx context.Context, ytdlp string, cfg Config, src string, max int, verbose bool) {
	if verbose {
		fmt.Println("fetch:", src)
	}
	cmd := exec.CommandContext(ctx, ytdlp, "--quiet", "--no-warnings",
		"-f", "bv*+ba/b", "-S", formatSort(cfg.MaxHeight),
		"--merge-output-format", "mp4", "--embed-metadata", "--no-mtime", // no-mtime: pruneCache memakai mtime = waktu download
		"--match-filter", matchFilter(readBlocks()),
		"--download-archive", filepath.Join(cacheDir(), "archive.txt"),
		"--max-downloads", strconv.Itoa(max),
		"-P", "temp:"+filepath.Join(cacheDir(), "tmp"),
		// channel_id di nama file dipakai script Lua untuk memblokir channel dan
		// --embed-metadata menulis judul/channel yang dibaca mpv untuk OSD.
		"-o", filepath.Join(videosDir(), "%(id)s [%(channel_id|NA)s].%(ext)s"),
		src)
	if verbose {
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	}
	cmd.Run() // --max-downloads keluar dengan kode 101; source gagal tidak menghentikan yang lain
}

// formatSort: urutan pilihan format yt-dlp. H.264 didahulukan karena decode software-nya
// jauh lebih ringan daripada AV1 yang dipilih YouTube secara default (pengukuran 240p:
// 5% vs 10% satu core). "res" memakai sisi terpendek, jadi max_height 360 (default) pada shorts
// vertikal menghasilkan 360x640; filter height<= sebelumnya membatasi sisi panjang
// sehingga yang terdownload hanya 240x426. res harus di depan vcodec: kalau respons
// YouTube tidak memuat H.264 360p (terjadi acak), vcodec di depan membuat yt-dlp
// memilih H.264 144p alih-alih VP9/AV1 360p, dan teks/subtitle jadi pecah.
func formatSort(maxHeight int) string {
	return "res:" + strconv.Itoa(maxHeight) + ",vcodec:h264,acodec:m4a"
}

// blocks.txt: channel yang tidak tertarik, satu ID per baris. Ditulis script Lua
// (tombol b di jendela) dan dibaca saat fetch berikutnya.
func readBlocks() []string {
	b, _ := os.ReadFile(blocksFile())
	return parseBlocks(b)
}

func parseBlocks(b []byte) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id := strings.Map(func(r rune) rune {
			if r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
				return r
			}
			return -1
		}, line)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// matchFilter: filter yt-dlp; channel yang diblokir dilewati sebelum didownload.
// Clause channel_id butuh info YouTube; source non-YouTube tanpa field itu ikut
// tersaring saat ada blokir.
func matchFilter(blocks []string) string {
	f := "duration < 90 & !is_live & aspect_ratio <? 1"
	for _, id := range blocks {
		f += " & channel_id != " + id
	}
	return f
}

var channelIDPattern = regexp.MustCompile(`\[([A-Za-z0-9_-]+)\]`)

// channelIDFromName: nama file download berformat "<id> [<channel_id>].<ext>".
func channelIDFromName(name string) string {
	if m := channelIDPattern.FindStringSubmatch(name); m != nil && m[1] != "NA" {
		return m[1] // "NA" = yt-dlp tidak punya channel_id untuk video ini
	}
	return ""
}

// dropBlocked: buang video channel yang diblokir (termasuk yang sudah ada di cache).
func dropBlocked() {
	list := readBlocks()
	if len(list) == 0 {
		return
	}
	blocked := map[string]bool{}
	for _, id := range list {
		blocked[id] = true
	}
	entries, _ := os.ReadDir(videosDir())
	for _, e := range entries {
		if !e.IsDir() && blocked[channelIDFromName(e.Name())] {
			os.Remove(filepath.Join(videosDir(), e.Name()))
		}
	}
}

// pruneCache menghapus video sampai ukuran cache di bawah batas: yang sudah ditonton
// dulu (paling lama tidak diputar), baru yang belum ditonton (paling lama didownload).
func pruneCache(maxMB int) {
	seen := readSeen()
	entries, _ := os.ReadDir(videosDir())
	type file struct {
		path string
		size int64
		mod  time.Time
	}
	var files []file
	var total int64
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && !e.IsDir() {
			files = append(files, file{filepath.Join(videosDir(), e.Name()), fi.Size(), fi.ModTime()})
			total += fi.Size()
		}
	}
	sort.Slice(files, func(i, j int) bool {
		si, sj := seen[files[i].path], seen[files[j].path]
		if (si > 0) != (sj > 0) {
			return si > 0
		}
		if si != sj {
			return si < sj
		}
		return files[i].mod.Before(files[j].mod)
	})
	for _, f := range files {
		if total <= int64(maxMB)<<20 {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

const (
	fetchInterval = 6 * time.Hour // refresh rutin
	fetchMinGap   = time.Hour     // jeda minimal kalau stok video baru menipis
	minUnseen     = 15            // di bawah ini dianggap menipis
)

// warm (hook SessionStart): refresh cache di background tiap fetchInterval, atau lebih
// cepat (paling sering tiap fetchMinGap) kalau video yang belum ditonton tinggal sedikit.
// Sekalian cek versi terbaru (diam-diam) supaya cache update tetap segar walau user
// jarang menjalankan command interaktif.
func warm() {
	if updateCheckEnabled() {
		if st := readUpdateState(); time.Now().Unix()-st.LastTry >= int64(updateRetry.Seconds()) {
			spawnDetached("_updatecheck")
		}
	}
	if fi, err := os.Stat(filepath.Join(cacheDir(), "last-fetch")); err == nil {
		age := time.Since(fi.ModTime())
		if age < fetchMinGap || (age < fetchInterval && unseenCount(playlist(loadConfig())) >= minUnseen) {
			return
		}
	}
	spawnDetached("fetch")
}

func touch(p string) {
	if f, err := os.Create(p); err == nil {
		io.WriteString(f, time.Now().Format(time.RFC3339))
		f.Close()
	}
}
