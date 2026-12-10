package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// stats.log: waktu,sesi,jumlah_video,durasi_detik
func statsPath() string { return filepath.Join(cacheDir(), "stats.log") }

func recordStats(key, count string, dur time.Duration) {
	if count == "" {
		count = "0"
	}
	f, err := os.OpenFile(statsPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s,%s,%s,%d\n", time.Now().Format("2006-01-02T15:04:05"), key, count, int(dur.Seconds()))
}

func showStats() {
	f, err := os.Open(statsPath())
	if err != nil {
		fmt.Println("Belum ada video yang ditonton. Produktif amat.")
		return
	}
	defer f.Close()
	today := time.Now().Format("2006-01-02")
	var reels, secs, sessions int
	var rows []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Split(sc.Text(), ",")
		if len(p) != 4 || !strings.HasPrefix(p[0], today) {
			continue
		}
		n, _ := strconv.Atoi(p[2])
		s, _ := strconv.Atoi(p[3])
		reels, secs, sessions = reels+n, secs+s, sessions+1
		key := p[1]
		if len(key) > 12 {
			key = key[:12]
		}
		rows = append(rows, fmt.Sprintf("  %s  %-12s %4d video  %s", p[0][11:16], key, n, mmss(s)))
	}
	if sessions == 0 {
		fmt.Println("Hari ini belum nonton. Produktif amat.")
		return
	}
	fmt.Printf("Hari ini: %d video, %d sesi, %s nunggu agent\n", reels, sessions, mmss(secs))
	for _, r := range rows {
		fmt.Println(r)
	}
}

func mmss(s int) string { return fmt.Sprintf("%dm%02ds", s/60, s%60) }
