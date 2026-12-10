package main

import (
	"bufio"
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
	seen := map[string]int{}
	f, err := os.Open(seenLog())
	if err != nil {
		return seen
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for i := 1; sc.Scan(); i++ {
		if p := strings.TrimSpace(sc.Text()); p != "" {
			seen[p] = i
		}
	}
	return seen
}

// orderPlaylist: video yang belum ditonton (diacak) di depan, lalu yang sudah
// ditonton dari yang paling lama tidak diputar.
func orderPlaylist(list []string, seen map[string]int) []string {
	var fresh, old []string
	for _, p := range list {
		if seen[p] == 0 {
			fresh = append(fresh, p)
		} else {
			old = append(old, p)
		}
	}
	rand.Shuffle(len(fresh), func(i, j int) { fresh[i], fresh[j] = fresh[j], fresh[i] })
	sort.SliceStable(old, func(i, j int) bool { return seen[old[i]] < seen[old[j]] })
	return append(fresh, old...)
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
func compactSeen(list []string) {
	seen := readSeen()
	var keep []string
	for _, p := range list {
		if seen[p] > 0 {
			keep = append(keep, p)
		}
	}
	sort.Slice(keep, func(i, j int) bool { return seen[keep[i]] < seen[keep[j]] })
	tmp := seenLog() + ".tmp"
	if os.WriteFile(tmp, []byte(strings.Join(keep, "\n")+"\n"), 0o644) == nil {
		os.Rename(tmp, seenLog())
	}
}
