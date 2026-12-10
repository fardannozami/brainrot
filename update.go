package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// Repo rilis brainrot di GitHub. Pengecekan update memakai endpoint "latest release".
const (
	updateRepo      = "fardannozami/brainrot"
	updateAPI       = "https://api.github.com/repos/" + updateRepo + "/releases/latest"
	updateRetry     = 6 * time.Hour  // jeda minimal antar percobaan (termasuk yang gagal)
	updateNotifyTTL = 24 * time.Hour // jeda sebelum mengingatkan ulang versi yang sama
)

// updateState disimpan di cache supaya pengecekan versi tidak memblokir command.
// Pengecekan dilakukan proses detached `_updatecheck`; command interaktif hanya
// membaca cache ini dan menampilkan pemberitahuan kalau ada versi yang lebih baru.
type updateState struct {
	Latest          string `json:"latest,omitempty"`           // versi terbaru, tanpa "v"
	URL             string `json:"url,omitempty"`              // halaman rilis
	CheckedAt       int64  `json:"checked_at,omitempty"`       // terakhir cek sukses
	LastTry         int64  `json:"last_try,omitempty"`         // terakhir mencoba (sukses/gagal)
	NotifiedVersion string `json:"notified_version,omitempty"` // versi yang sudah diberitahukan
	NotifiedAt      int64  `json:"notified_at,omitempty"`      // kapan terakhir diberitahukan
}

func updateStatePath() string { return filepath.Join(cacheDir(), "update.json") }

func readUpdateState() updateState {
	var st updateState
	if b, err := os.ReadFile(updateStatePath()); err == nil {
		json.Unmarshal(b, &st)
	}
	return st
}

func writeUpdateState(st updateState) {
	os.MkdirAll(cacheDir(), 0o755)
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	p := updateStatePath()
	tmp := p + "." + strconv.Itoa(os.Getpid()) + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		os.Rename(tmp, p)
	}
}

// resolveVersion mengembalikan versi yang sedang berjalan. Build rilis diisi
// GoReleaser lewat -ldflags "-X main.version=..."; `go install module@versi`
// menyimpan versi di build info. Build lokal dianggap "dev" (tidak ikut cek update,
// karena tidak ada versi pembanding): Go menandai working tree yang belum di-commit
// dengan sufiks "+dirty" di build info, dan itu bukan rilis.
func resolveVersion() string {
	if v := strings.TrimSpace(version); v != "" && v != "dev" {
		return strings.TrimPrefix(v, "v")
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		v := bi.Main.Version
		if v != "" && v != "(devel)" && !strings.Contains(v, "+") {
			return strings.TrimPrefix(v, "v")
		}
	}
	return "dev"
}

// updateCheckEnabled: bisa dimatikan lewat config `update_check = no` atau env
// BRAINROT_NO_UPDATE_CHECK=1.
func updateCheckEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("BRAINROT_NO_UPDATE_CHECK"))) {
	case "1", "true", "yes", "on":
		return false
	}
	return loadConfig().UpdateCheck
}

// notifyUpdate dipanggil untuk command interaktif (bukan hook). Tidak melakukan
// HTTP request: membaca cache, menampilkan pemberitahuan kalau ada versi baru, lalu
// memicu proses latar `_updatecheck` kalau cache sudah basi.
func notifyUpdate() {
	if !updateCheckEnabled() {
		return
	}
	cur := resolveVersion()
	if cur == "dev" {
		return // build dev: tidak ada versi pembanding
	}
	now := time.Now()
	st := readUpdateState()
	if now.Unix()-st.LastTry >= int64(updateRetry.Seconds()) {
		spawnDetached("_updatecheck")
	}
	if st.Latest == "" || compareVersions(cur, st.Latest) >= 0 {
		return // belum ada data, atau sudah versi terbaru
	}
	if st.NotifiedVersion == st.Latest && now.Unix()-st.NotifiedAt < int64(updateNotifyTTL.Seconds()) {
		return // sudah diberi tahu untuk versi ini dan belum lewat sehari
	}
	printUpdateNotice(cur, st.Latest, st.URL)
	// Tulis ulang dari state terbaru supaya hasil _updatecheck yang selesai bersamaan
	// tidak tertimpa; cukup perbarui penanda pemberitahuan.
	notified := readUpdateState()
	notified.NotifiedVersion, notified.NotifiedAt = st.Latest, now.Unix()
	writeUpdateState(notified)
}

func printUpdateNotice(cur, latest, url string) {
	upd := "curl -fsSL https://raw.githubusercontent.com/" + updateRepo + "/main/install.sh | sh"
	if runtime.GOOS == "windows" {
		upd = "irm https://raw.githubusercontent.com/" + updateRepo + "/main/install.ps1 | iex"
	}
	fmt.Fprintf(os.Stderr, "\nUpdate brainrot tersedia: %s -> %s\n", cur, latest)
	fmt.Fprintf(os.Stderr, "  Update: %s\n", upd)
	fmt.Fprintf(os.Stderr, "  Alternatif: go install github.com/%s@latest\n", updateRepo)
	if url != "" {
		fmt.Fprintf(os.Stderr, "  Detail: %s\n", url)
	}
	fmt.Fprintln(os.Stderr, "  Matikan cek otomatis: update_check = no")
}

// runUpdateCheck dijalankan sebagai proses detached `_updatecheck`: ambil rilis
// terbaru dari GitHub lalu simpan ke cache. Selalu diam (tidak menulis stdout/stderr)
// supaya bisa dipanggil dari hook maupun background.
func runUpdateCheck() {
	if !updateCheckEnabled() {
		return
	}
	st := readUpdateState()
	now := time.Now().Unix()
	if now-st.LastTry < int64(updateRetry.Seconds()) {
		return // sudah ada percobaan baru-baru ini (mis. dua proses barengan)
	}
	st.LastTry = now
	writeUpdateState(st) // catat lebih dulu supaya percobaan gagal tidak diulang terus

	tag, url, err := fetchLatestRelease()
	if err != nil {
		return
	}
	st.Latest = strings.TrimPrefix(tag, "v")
	st.URL = url
	st.CheckedAt = now
	writeUpdateState(st)
}

func fetchLatestRelease() (tag, url string, err error) {
	req, err := http.NewRequest(http.MethodGet, updateAPI, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "brainrot/"+resolveVersion())
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("github: %s", resp.Status)
	}
	var rel struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", "", err
	}
	if rel.TagName == "" {
		return "", "", fmt.Errorf("github: tag kosong")
	}
	return rel.TagName, rel.HTMLURL, nil
}

// compareVersions membandingkan dua versi (major.minor.patch), mengabaikan awalan
// "v" dan sufiks pre-release/build. Hasil: -1 kalau a<b, 0 kalau sama, 1 kalau a>b.
func compareVersions(a, b string) int {
	pa, pb := parseVersion(a), parseVersion(b)
	for i := 0; i < 3; i++ {
		switch {
		case pa[i] < pb[i]:
			return -1
		case pa[i] > pb[i]:
			return 1
		}
	}
	return 0
}

func parseVersion(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	var out [3]int
	for i, part := range strings.Split(v, ".") {
		if i >= 3 {
			break
		}
		n := 0
		for _, r := range part {
			if r < '0' || r > '9' {
				break
			}
			n = n*10 + int(r-'0')
		}
		out[i] = n
	}
	return out
}
