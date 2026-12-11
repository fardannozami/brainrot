package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Delay      int      // detik agent harus sibuk sebelum jendela muncul
	Window     string   // mpv --geometry
	Mute       bool     // mulai tanpa suara
	Volume     int      // volume awal 0-100
	MaxMinutes int      // jendela tutup sendiri setelah sekian menit (jaga-jaga hook stop tidak datang)
	MaxCacheMB int      // batas ukuran cache video
	MaxHeight  int      // resolusi download
	LocalDir   string   // folder video sendiri (opsional)
	MpvOpts    []string // opsi mpv tambahan
	Sources    []string // URL yt-dlp; kosong = feed pribadi, lalu defaultSources
	// browser untuk feed pribadi: auto (default) | no | spec --cookies-from-browser, mis. "firefox:Profile 1"
	CookiesBrowser string
	UpdateCheck    bool // cek versi terbaru di GitHub & sarankan update
}

var defaultSources = []string{
	"https://www.youtube.com/@Fireship/shorts",
	"https://www.youtube.com/@TheCodingSloth/shorts",
	"https://www.youtube.com/@ThePrimeTimeagen/shorts",
	"https://www.youtube.com/@PatrickAlphaC/shorts",
}

const defaultConfigText = `# brainrot config. Baris diawali # diabaikan, key yang tidak ditulis pakai default.

# detik agent harus sibuk sebelum jendela muncul
delay = 3
# ukuran & posisi jendela (format mpv --geometry). -24+64 = 24px dari kanan, 64px dari atas
window = 300x533-24+64
mute = yes
# volume awal 0-100 (ubah saat tayang: brainrot volume 40 / +10 / -10)
volume = 60
# jaga-jaga: jendela tutup sendiri setelah sekian menit
max_minutes = 30
max_cache_mb = 500
max_height = 480
# folder video lokal (opsional)
local_dir =
# opsi mpv tambahan, mis. --speed=1.2
mpv_opts =

# Feed pribadi: cookies login YouTube dibaca dari browser (Firefox, Chrome, Brave, Edge,
# Safari, dll.; profil yang paling baru dipakai dicoba duluan), lalu shorts diambil dari
# channel di rekomendasi YouTube kamu. auto | no | browser[:profil], mis. firefox:Profile 1
cookies_browser = auto

# Cek versi terbaru di GitHub saat menjalankan command (di latar, tidak memperlambat)
# dan tampilkan saran update kalau ada. yes | no (bisa juga: BRAINROT_NO_UPDATE_CHECK=1)
update_check = yes

# Sumber video tambahan (yt-dlp). Dipakai juga sebagai pengganti kalau feed pribadi gagal;
# tanpa baris "source" pengganti-nya channel default (Fireship, ThePrimeTimeagen, ...).
# Tab /shorts channel YouTube pasti vertikal. Bisa juga "ytsearch20:kata kunci".
# source = https://www.youtube.com/@Fireship/shorts
`

func defaultConfig() Config {
	return Config{
		Delay:       3,
		Window:      "300x533-24+64",
		Mute:        true,
		Volume:      60,
		MaxMinutes:  30,
		MaxCacheMB:  500,
		MaxHeight:   480,
		UpdateCheck: true,
	}
}

func configPath() string { return filepath.Join(confDir(), "config") }

func loadConfig() Config {
	c := defaultConfig()
	f, err := os.Open(configPath())
	if err != nil {
		return c
	}
	defer f.Close()
	parseConfig(f, &c)
	return c
}

func parseConfig(f *os.File, c *Config) {
	var sources []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.Trim(strings.TrimSpace(v), `"'`)
		atoi := func(dst *int) {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				*dst = n
			}
		}
		switch k {
		case "delay":
			atoi(&c.Delay)
		case "window":
			if v != "" {
				c.Window = v
			}
		case "mute":
			c.Mute = v == "yes" || v == "true" || v == "1" || v == "on"
		case "volume":
			atoi(&c.Volume)
			c.Volume = min(c.Volume, 100)
		case "max_minutes":
			atoi(&c.MaxMinutes)
		case "max_cache_mb":
			atoi(&c.MaxCacheMB)
		case "max_height":
			atoi(&c.MaxHeight)
		case "local_dir":
			c.LocalDir = expandHome(v)
		case "mpv_opts":
			c.MpvOpts = strings.Fields(v)
		case "cookies_browser":
			c.CookiesBrowser = v
		case "update_check":
			c.UpdateCheck = v == "yes" || v == "true" || v == "1" || v == "on"
		case "source":
			if v != "" {
				sources = append(sources, v)
			}
		}
	}
	if len(sources) > 0 {
		c.Sources = sources
	}
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[1:])
		}
	}
	return p
}
