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

type statsRow struct {
	at     time.Time
	key    string
	videos int
	secs   int
}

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

func loadStats() []statsRow {
	f, err := os.Open(statsPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var rows []statsRow
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Split(sc.Text(), ",")
		if len(p) != 4 {
			continue
		}
		at, err := time.ParseInLocation("2006-01-02T15:04:05", p[0], time.Local)
		if err != nil {
			continue
		}
		n, _ := strconv.Atoi(p[2])
		s, _ := strconv.Atoi(p[3])
		rows = append(rows, statsRow{at: at, key: p[1], videos: n, secs: s})
	}
	return rows
}

func showStats(args []string) {
	rows := loadStats()
	if len(rows) == 0 {
		fmt.Println("Belum ada video yang ditonton. Produktif amat.")
		return
	}
	if hasFlag(args, "--week") {
		showWeek(rows)
		return
	}
	today := time.Now().Format("2006-01-02")
	var reels, secs, sessions int
	var out []string
	for _, r := range rows {
		if r.at.Format("2006-01-02") != today {
			continue
		}
		reels, secs, sessions = reels+r.videos, secs+r.secs, sessions+1
		key := r.key
		if len(key) > 12 {
			key = key[:12]
		}
		out = append(out, fmt.Sprintf("  %s  %-12s %4d video  %s", r.at.Format("15:04"), key, r.videos, humanDur(r.secs)))
	}
	if sessions == 0 {
		fmt.Println("Hari ini belum nonton. Produktif amat.")
		return
	}
	fmt.Printf("Hari ini: %d video, %d sesi, %s nunggu agent\n", reels, sessions, humanDur(secs))
	for _, r := range out {
		fmt.Println(r)
	}
}

// showWeek: 7 hari terakhir (termasuk hari ini), dirangkum per hari.
func showWeek(rows []statsRow) {
	today := time.Now()
	start := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location()).AddDate(0, 0, -6)
	type day struct{ videos, secs, sessions int }
	days := map[string]*day{}
	var reels, secs, sessions int
	for _, r := range rows {
		if r.at.Before(start) {
			continue
		}
		d := r.at.Format("2006-01-02")
		if days[d] == nil {
			days[d] = &day{}
		}
		days[d].videos += r.videos
		days[d].secs += r.secs
		days[d].sessions++
		reels, secs, sessions = reels+r.videos, secs+r.secs, sessions+1
	}
	if sessions == 0 {
		fmt.Println("Tujuh hari terakhir belum nonton. Produktif amat.")
		return
	}
	fmt.Printf("7 hari terakhir: %d video, %d sesi, %s nunggu agent\n", reels, sessions, humanDur(secs))
	for d := start; !d.After(today); d = d.AddDate(0, 0, 1) {
		k := d.Format("2006-01-02")
		s := days[k]
		if s == nil {
			fmt.Printf("  %s    0 video\n", d.Format("2006-01-02"))
			continue
		}
		fmt.Printf("  %s %4d video  %d sesi  %s\n", d.Format("2006-01-02"), s.videos, s.sessions, humanDur(s.secs))
	}
}

func humanDur(s int) string {
	if s < 3600 {
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	}
	return fmt.Sprintf("%dj%02dm", s/3600, s%3600/60)
}
