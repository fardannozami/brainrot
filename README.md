# brainrot 🧠

Jendela short video kecil yang mengambang di pojok layar selama coding agent kamu lagi mikir, dan tertutup sendiri begitu agent selesai atau butuh input. Jendelanya tidak mencuri fokus, jadi kamu tetap bisa mengetik.

- **Agent:** Claude Code, Codex, OpenCode, Command Code
- **OS:** Linux, macOS, Windows
- **Ringan:** satu binary Go tanpa dependency, video diputar `mpv`, diunduh `yt-dlp`

## Install

1. Pasang `mpv` dan `yt-dlp`:

   | OS | Perintah |
   | --- | --- |
   | macOS | `brew install mpv yt-dlp` |
   | Debian/Ubuntu | `sudo apt install mpv yt-dlp` |
   | Arch | `sudo pacman -S mpv yt-dlp` |
   | Windows | `scoop install mpv yt-dlp` |

2. Pasang brainrot:

   ```sh
   # Linux / macOS
   curl -fsSL https://raw.githubusercontent.com/fardannozami/brainrot/main/install.sh | sh
   ```

   ```powershell
   # Windows (PowerShell)
   irm https://raw.githubusercontent.com/fardannozami/brainrot/main/install.ps1 | iex
   ```

   Atau lewat Go: `go install github.com/fardannozami/brainrot@latest && brainrot install`

`brainrot install` mendeteksi agent yang terpasang dan menambahkan hook-nya. Hook lain tidak disentuh, dan file lama dibackup ke `<file>.bak`. Mau pilih sendiri? `brainrot install claude codex`.

Restart agent yang sedang terbuka. **Codex:** buka `/hooks` lalu trust hook brainrot, karena Codex mewajibkan review untuk hook baru.

Cek semuanya dengan `brainrot doctor`.

## Cara kerja

| Agent | Mulai (timer `delay` detik) | Tutup | File |
| --- | --- | --- | --- |
| Claude Code | `UserPromptSubmit` | `Stop`\*\*, `StopFailure`, `Notification`, `SessionEnd` | `~/.claude/settings.json` |
| Codex | `UserPromptSubmit` | `Stop`, `PermissionRequest` | `~/.codex/hooks.json` |
| Command Code | `PreToolUse` pertama* | `Stop` | `~/.commandcode/settings.json` |
| OpenCode | `chat.message` | `session.idle`, `session.error`, permintaan izin | `~/.config/opencode/plugins/brainrot.js` |

\* Command Code belum punya event saat prompt dikirim, jadi timer mulai di tool call pertama.

\*\* Selama subagent background masih jalan (`SubagentStart`/`SubagentStop`), `Stop` diabaikan; jendela baru tutup di `Stop` berikutnya. Permintaan izin tetap langsung menutup jendela.

- Jawaban yang cepat tidak memunculkan apa-apa. Jendela baru muncul kalau agent masih kerja setelah `delay` detik (default 8).
- Tiap sesi agent punya state sendiri, jadi beberapa sesi tidak saling ganggu.
- Hook selalu diam dan langsung exit 0. Proses player jalan terpisah, jadi agent tidak pernah menunggu.
- Jaga-jaga kalau hook tutup tidak datang (misalnya kamu tekan Esc), jendela tutup sendiri setelah `max_minutes`. Kamu juga bisa menutupnya dengan `q`.
- Saat sesi dimulai, cache video di-refresh di background paling sering sekali sehari.

## Kontrol

Scroll di atas jendela untuk ganti video (satu gesture = satu video, tanpa pindah fokus). Setelah jendela diklik: `j`/`k` next/prev, `m` mute, `spasi` pause, `q` tutup.

Dari terminal (di Claude Code bisa pakai `! brainrot next`):

```
brainrot next | prev      ganti video
brainrot mute | pause     toggle suara / pause
brainrot toggle           buka/tutup manual
brainrot fetch            download video sekarang
brainrot stats            berapa video yang kamu tonton hari ini
brainrot doctor           cek setup
brainrot uninstall        copot hook (--purge: ikut hapus cache & config)
```

## Config

Jalankan `brainrot config` untuk membuat file config dan melihat lokasinya (`~/.config/brainrot/config`, atau `%USERPROFILE%\.config\brainrot\config` di Windows):

```ini
delay = 8                  # detik sebelum jendela muncul
window = 300x533-24+64     # ukuran & posisi (mpv --geometry): pojok kanan atas
mute = yes
max_minutes = 30
max_cache_mb = 500
max_height = 480
local_dir =                # folder video sendiri (opsional)
mpv_opts = --volume=60

source = https://www.youtube.com/@Fireship/shorts
source = ytsearch20:funny cat shorts
```

Kalau ada baris `source`, daftar default diganti. Setelah mengubah source, jalankan `brainrot fetch`.

## Development

```sh
go test ./...
go build -o brainrot . && ./brainrot doctor
```

Untuk rilis, push tag `v*`. GitHub Actions + GoReleaser akan membuat binary untuk Linux, macOS, dan Windows (amd64/arm64).

## Disclaimer

Sumber video adalah YouTube lewat `yt-dlp` dan folder lokal kamu, tanpa scraping TikTok atau Instagram. Isi video milik pembuatnya. Tanggung jawab penggunaan, termasuk soal ToS YouTube, ada di kamu.

Terinspirasi dari [reelwait](https://github.com/yeheskieltame/reelwait).
