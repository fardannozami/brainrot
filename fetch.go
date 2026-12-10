package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"time"
)

// fetchAll mengunduh short video dari semua source ke cache, lalu memangkas cache.
func fetchAll(cfg Config, verbose bool) int {
	ytdlp, err := exec.LookPath("yt-dlp")
	if err != nil {
		if verbose {
			fmt.Println("yt-dlp belum terpasang. Lihat: brainrot doctor")
		}
		return 1
	}
	os.MkdirAll(videosDir(), 0o755)
	lock := filepath.Join(cacheDir(), "fetch.lock")
	if fi, err := os.Stat(lock); err == nil && time.Since(fi.ModTime()) > 30*time.Minute {
		os.Remove(lock) // lock basi dari fetch yang di-kill
	}
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if verbose {
			fmt.Println("fetch lain masih jalan")
		}
		return 0
	}
	f.Close()
	defer os.Remove(lock)

	h := strconv.Itoa(cfg.MaxHeight)
	for _, src := range cfg.Sources {
		if verbose {
			fmt.Println("fetch:", src)
		}
		cmd := exec.Command(ytdlp, "--quiet", "--no-warnings",
			"-f", "b[height<="+h+"][ext=mp4]/bv*[height<="+h+"]+ba/b[height<="+h+"]",
			"--merge-output-format", "mp4",
			"--match-filter", "duration < 90 & !is_live & aspect_ratio <? 1",
			"--download-archive", filepath.Join(cacheDir(), "archive.txt"),
			"--max-downloads", "15",
			"-P", "temp:"+filepath.Join(cacheDir(), "tmp"),
			"-o", filepath.Join(videosDir(), "%(id)s.%(ext)s"),
			src)
		if verbose {
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		}
		cmd.Run() // --max-downloads keluar dengan kode 101; source gagal tidak menghentikan yang lain
	}
	pruneCache(cfg.MaxCacheMB)
	n := len(playlist(Config{}))
	if n > 0 {
		touch(filepath.Join(cacheDir(), "last-fetch"))
	}
	if verbose {
		fmt.Printf("cache: %d video di %s\n", n, videosDir())
	}
	return 0
}

// pruneCache menghapus video paling lama sampai ukuran cache di bawah batas.
func pruneCache(maxMB int) {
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
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files {
		if total <= int64(maxMB)<<20 {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

// warm (hook SessionStart): refresh cache di background, paling sering sekali sehari.
func warm() {
	if fi, err := os.Stat(filepath.Join(cacheDir(), "last-fetch")); err == nil && time.Since(fi.ModTime()) < 24*time.Hour {
		return
	}
	spawnDetached("fetch")
}

func touch(p string) {
	if f, err := os.Create(p); err == nil {
		io.WriteString(f, time.Now().Format(time.RFC3339))
		f.Close()
	}
}
