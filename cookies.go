package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// browserProfile: satu profil browser yang punya file cookies, dalam format --cookies-from-browser.
type browserProfile struct {
	Spec string // mis. "firefox:/home/x/.mozilla/firefox/abc.default"
	Mod  time.Time
}

// browserRoots: folder profil per browser untuk Linux (termasuk snap/flatpak), macOS, dan Windows.
// Folder yang tidak ada dilewati, jadi satu daftar cukup untuk semua OS.
func browserRoots() map[string][]string {
	home := homeDir()
	cfg, _ := os.UserConfigDir() // ~/.config, ~/Library/Application Support, %APPDATA%
	local := os.Getenv("LOCALAPPDATA")
	j := filepath.Join
	flat := func(app string, p ...string) string { return j(append([]string{home, ".var", "app", app}, p...)...) }
	return map[string][]string{
		"firefox": {
			j(home, ".mozilla", "firefox"), j(cfg, "mozilla", "firefox"), j(cfg, "Firefox", "Profiles"),
			j(cfg, "Mozilla", "Firefox", "Profiles"), j(home, "snap", "firefox", "common", ".mozilla", "firefox"),
			flat("org.mozilla.firefox", ".mozilla", "firefox"), flat("org.mozilla.firefox", "config", "mozilla", "firefox"),
			j(home, ".librewolf"), flat("io.gitlab.librewolf-community", ".librewolf"),
			j(home, ".waterfox"), flat("net.waterfox.waterfox", ".waterfox"),
		},
		"chrome": {
			j(cfg, "google-chrome"), j(cfg, "Google", "Chrome"), j(local, "Google", "Chrome", "User Data"),
			flat("com.google.Chrome", "config", "google-chrome"),
		},
		"chromium": {
			j(cfg, "chromium"), j(cfg, "Chromium"), j(local, "Chromium", "User Data"),
			flat("org.chromium.Chromium", "config", "chromium"), j(home, "snap", "chromium", "common", "chromium"),
			flat("io.github.ungoogled_software.ungoogled_chromium", "config", "chromium"),
		},
		"brave": {
			j(cfg, "BraveSoftware", "Brave-Browser"), j(local, "BraveSoftware", "Brave-Browser", "User Data"),
			flat("com.brave.Browser", "config", "BraveSoftware", "Brave-Browser"),
		},
		"edge": {
			j(cfg, "microsoft-edge"), j(cfg, "Microsoft Edge"), j(local, "Microsoft", "Edge", "User Data"),
			flat("com.microsoft.Edge", "config", "microsoft-edge"),
		},
		"vivaldi": {j(cfg, "vivaldi"), j(cfg, "Vivaldi"), j(local, "Vivaldi", "User Data")},
		"opera":   {j(cfg, "opera"), j(cfg, "com.operasoftware.Opera"), j(cfg, "Opera Software", "Opera Stable")},
		"safari": {
			j(home, "Library", "Containers", "com.apple.Safari", "Data", "Library", "Cookies"),
			j(home, "Library", "Cookies"),
		},
	}
}

// browserProfiles mencari semua profil browser yang punya file cookies, urut dari yang
// paling baru dipakai: browser yang sedang kamu pakai dicoba duluan.
func browserProfiles() []browserProfile {
	var out []browserProfile
	seen := map[string]bool{}
	for browser, roots := range browserRoots() {
		for _, root := range roots {
			if !filepath.IsAbs(root) || !dirExists(root) {
				continue
			}
			filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				rel, _ := filepath.Rel(root, p)
				if d.IsDir() && strings.Count(rel, string(filepath.Separator)) >= 2 {
					return filepath.SkipDir // profil/cookies.sqlite atau profil/Network/Cookies
				}
				var profile string
				switch {
				case browser == "firefox" && d.Name() == "cookies.sqlite":
					profile = filepath.Dir(p)
				case browser == "safari" && d.Name() == "Cookies.binarycookies":
					profile = "" // safari tidak punya profil
				case browser != "firefox" && browser != "safari" && d.Name() == "Cookies":
					profile = strings.TrimSuffix(filepath.Dir(p), string(filepath.Separator)+"Network")
				default:
					return nil
				}
				spec := browser
				if profile != "" {
					spec += ":" + profile
				}
				fi, err := d.Info()
				if err == nil && !seen[spec] {
					seen[spec] = true
					out = append(out, browserProfile{spec, fi.ModTime()})
				}
				return nil
			})
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Mod.After(out[k].Mod) })
	return out
}

// cookieSpecs: profil yang dicoba untuk feed pribadi, sesuai config cookies_browser.
func cookieSpecs(cfg Config) []string {
	switch strings.ToLower(cfg.CookiesBrowser) {
	case "no", "off", "false", "0":
		return nil
	case "", "auto":
		var specs []string
		for _, p := range browserProfiles() {
			specs = append(specs, p.Spec)
		}
		if len(specs) > 6 {
			specs = specs[:6]
		}
		return specs
	default:
		return []string{cfg.CookiesBrowser}
	}
}

// personalChannels membaca feed rekomendasi YouTube kamu (butuh login di browser) dan
// mengembalikan channel-channel di dalamnya. Profil yang tidak login menghasilkan feed
// kosong, jadi profil berikutnya dicoba.
func personalChannels(ctx context.Context, ytdlp string, specs []string, verbose bool) (string, []string) {
	for _, spec := range specs {
		out, _ := exec.CommandContext(ctx, ytdlp, "--quiet", "--no-warnings", "--cookies-from-browser", spec,
			"--flat-playlist", "--playlist-end", "60", "--print", "%(channel_url)s", ":ytrec").Output()
		var chans []string
		seen := map[string]bool{}
		sc := bufio.NewScanner(strings.NewReader(string(out)))
		for sc.Scan() {
			c := strings.TrimSpace(sc.Text())
			if strings.HasPrefix(c, "https://") && !seen[c] {
				seen[c] = true
				chans = append(chans, c)
			}
		}
		if len(chans) > 0 {
			return spec, chans
		}
		if verbose {
			fmt.Println("cookies:", spec, "-> feed kosong (belum login YouTube?)")
		}
	}
	return "", nil
}
