package main

import (
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Riwayat tontonan: script Lua menambahkan path tiap video yang diputar ke seen.log
// (satu baris per putar, baris terakhir = paling baru). Dipakai supaya video yang
// belum ditonton diputar duluan, bukan diacak ulang dari nol tiap sesi.
func seenLog() string { return filepath.Join(cacheDir(), "seen.log") }

// readSeen: path -> urutan terakhir diputar (makin besar makin baru).
func readSeen() map[string]int {
	b, _ := os.ReadFile(seenLog())
	return parseSeen(b)
}

func parseSeen(b []byte) map[string]int {
	seen := map[string]int{}
	for i, line := range strings.Split(string(b), "\n") {
		if p := strings.TrimSpace(line); p != "" {
			seen[p] = i + 1
		}
	}
	return seen
}

// unseenPlaylist: hanya video yang belum pernah ditonton, diacak. Video yang sudah
// ditonton tidak pernah diputar lagi, seperti scroll feed sungguhan.
func unseenPlaylist(list []string, seen map[string]int) []string {
	var out []string
	for _, p := range list {
		if seen[p] == 0 {
			out = append(out, p)
		}
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// dropSeen menghapus video download yang sudah ditonton: tidak akan diputar lagi, dan
// archive.txt mencegahnya didownload ulang. Video di local_dir tidak disentuh.
func dropSeen() {
	seen := readSeen()
	entries, _ := os.ReadDir(videosDir())
	for _, e := range entries {
		if p := filepath.Join(videosDir(), e.Name()); !e.IsDir() && seen[p] > 0 {
			os.Remove(p)
		}
	}
}

// unseenCount: jumlah video di playlist yang belum pernah diputar.
func unseenCount(list []string) int {
	seen, n := readSeen(), 0
	for _, p := range list {
		if seen[p] == 0 {
			n++
		}
	}
	return n
}

// compactSeen menulis ulang seen.log: satu baris per video yang masih ada, urut lama -> baru.
// mpv sesi lain bisa menambah baris selama proses ini; baris itu disalin ke file baru
// sebelum rename supaya tidak hilang.
func compactSeen(list []string) {
	old, _ := os.ReadFile(seenLog())
	seen := parseSeen(old)
	var keep []string
	for _, p := range list {
		if seen[p] > 0 {
			keep = append(keep, p)
		}
	}
	sort.Slice(keep, func(i, j int) bool { return seen[keep[i]] < seen[keep[j]] })
	out := ""
	if len(keep) > 0 {
		out = strings.Join(keep, "\n") + "\n"
	}
	if cur, err := os.ReadFile(seenLog()); err == nil && len(cur) > len(old) {
		out += string(cur[len(old):])
	}
	tmp := seenLog() + ".tmp"
	if os.WriteFile(tmp, []byte(out), 0o644) == nil {
		os.Rename(tmp, seenLog())
	}
}
