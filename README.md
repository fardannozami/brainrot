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

   Versi tertentu: `curl -fsSL .../install.sh | BRAINROT_VERSION=v0.4.0 sh`
   (PowerShell: `$env:BRAINROT_VERSION = "v0.4.0"` sebelum `irm ... | iex`).

   Tag rilis dicari lewat API GitHub. Kalau API sedang kena batas (60 request/jam
   per IP), installer otomatis memakai redirect `releases/latest/download`.

   Atau lewat Go: `go install github.com/fardannozami/brainrot@latest && brainrot install`

`brainrot install` mendeteksi agent yang terpasang dan menambahkan hook-nya. Hook lain tidak disentuh, dan file lama dibackup ke `<file>.bak`. Mau pilih sendiri? `brainrot install claude codex`.

Restart agent yang sedang terbuka. **Codex:** buka `/hooks` lalu trust hook brainrot, karena Codex mewajibkan review untuk hook baru.

Cek semuanya dengan `brainrot doctor`.

## Cara kerja

| Agent | Mulai (timer `delay` detik) | Tutup | File |
| --- | --- | --- | --- |
| Claude Code | `UserPromptSubmit`, `PostToolUse` | `Stop`\*\*, `StopFailure`, `Notification`, `SessionEnd` | `~/.claude/settings.json` |
| Codex | `UserPromptSubmit`, `PostToolUse` | `Stop`, `PermissionRequest` | `~/.codex/hooks.json` |
| Command Code | `PreToolUse` pertama* | `Stop` | `~/.commandcode/settings.json` |
| OpenCode | `chat.message` | `session.idle`, `session.error`, permintaan izin | `~/.config/opencode/plugins/brainrot.js` |

\* Command Code belum punya event saat prompt dikirim, jadi timer mulai di tool call pertama.

\*\* Selama subagent background masih jalan (`SubagentStart`/`SubagentStop`), `Stop` diabaikan; jendela baru tutup di `Stop` berikutnya. Permintaan izin tetap langsung menutup jendela.

- Setelah kamu menyetujui izin, agent lanjut kerja dan `PostToolUse` memulai timer lagi, jadi jendela muncul kembali.
- Jawaban yang cepat tidak memunculkan apa-apa. Jendela baru muncul kalau agent masih kerja setelah `delay` detik (default 8).
- Tiap sesi agent punya state sendiri, jadi beberapa sesi tidak saling ganggu.
- Hook selalu diam dan langsung exit 0. Proses player jalan terpisah, jadi agent tidak pernah menunggu.
- Jaga-jaga kalau hook tutup tidak datang (misalnya kamu tekan Esc), jendela tutup sendiri setelah `max_minutes`. Kamu juga bisa menutupnya dengan `q`.
- Saat sesi dimulai, cache video di-refresh di background paling sering sekali sehari.
- Video yang belum ditonton diputar duluan. Kalau stoknya habis, favorit diputar ulang (tidak pernah memutar ulang video biasa).
- Folder favorit (`favorites` di folder cache, mis. `~/.cache/brainrot/favorites`) tidak pernah disentuh `dropSeen`, `pruneCache`, atau `clear`.
- Channel yang diblokir dicatat di `blocks.txt` (satu ID per baris) dan dipakai saat fetch berikutnya: videonya tidak didownload lagi, dan yang sudah ada di cache ikut dihapus. Hapus barisnya untuk membatalkan blokir.

## Struktur kode

Brainrot sengaja dibuat sebagai satu binary Go tanpa framework. Semua file berada di
package `main`, sedangkan `assets/` berisi script mpv yang di-embed ke dalam binary
saat build.

```text
.
├── main.go             # entry point, routing command, lokasi config/cache
├── config.go           # Config, default, dan parser file config
├── install.go          # deteksi agent, install/uninstall/merge hook, doctor
├── session.go          # state sesi, lifecycle hook, runner mpv, IPC, playlist
├── fetch.go            # yt-dlp, feed pribadi, download, dan pruning cache
├── cookies.go          # pencarian profil browser dan cookies YouTube
├── pause.go            # stop/start manual: nonaktifkan sementara
├── stats.go            # pencatatan dan tampilan statistik tontonan
├── proc_unix.go        # proses detached, PID, dan Unix socket untuk Unix
├── proc_windows.go     # implementasi proses/PID/IPC untuk Windows
├── brainrot_test.go    # unit test parser, hook, session, dan subagent
├── assets/
│   ├── brainrot.lua    # script mpv untuk playlist, overlay, dan event player
│   └── input.conf      # mapping keyboard/scroll di mpv
├── install.sh          # installer Linux/macOS
└── install.ps1         # installer Windows
```

### Alur runtime

1. `brainrot install` memakai daftar agent di `install.go` untuk memasang hook pada
   event yang tersedia. Hook milik pengguna tetap dipertahankan dan hanya hook
   brainrot yang dikelola.
2. Saat event mulai diterima, hook menjalankan `brainrot start`. `session.go`
   membuat file state berdasarkan session key lalu menyalakan runner detached.
3. Runner menunggu `delay` detik. Jika agent masih sibuk, runner menjalankan mpv
   dengan asset Lua dan playlist dari cache. Jika agent selesai sebelum timer habis,
   state dihapus sehingga tidak ada jendela yang muncul.
4. Event berhenti menjalankan `brainrot stop`. Runner memantau file state dan
   menutup mpv ketika file itu hilang. Perintah seperti `next`, `mute`, dan `pause`
   dikirim ke mpv melalui IPC.
5. `brainrot warm` memanggil `fetch.go` secara detached paling banyak sekali sehari.
   `yt-dlp` mengisi cache video, lalu cache dipangkas sesuai `max_cache_mb`.

### Pembagian tanggung jawab

- `main.go` hanya mengarahkan command CLI dan menyediakan path runtime.
- `install.go` menangani perbedaan format hook Claude Code, Codex, Command Code,
  dan OpenCode.
- `session.go` menangani isolasi antar-sesi, subagent background, timeout, dan
  komunikasi dengan player.
- `fetch.go` dan `cookies.go` menangani sumber video; pemutaran tetap didelegasikan
  ke executable `mpv` yang terpasang di sistem.
- `proc_unix.go` dan `proc_windows.go` memakai API platform masing-masing, sehingga
  logika utama tetap sama di Linux, macOS, dan Windows.

Untuk mulai membaca kode, urutan yang paling mudah adalah `main.go` → `install.go`
→ `session.go`, lalu lanjut ke `fetch.go` dan `config.go`.

## Kontrol

Scroll di atas jendela untuk ganti video (satu gesture = satu video, tanpa pindah fokus). Setelah jendela diklik: `j`/`k` next/prev, `m` mute, `spasi` pause, `q` tutup.

| Tombol | Fungsi |
| --- | --- |
| `o` | buka video ini di browser (`youtube.com/shorts/<id>`) |
| `s` | simpan/buang favorit: file disalin ke folder favorit dan tidak ikut terhapus `dropSeen` |
| `b` | tidak tertarik: blokir channel ini, video lain dari channel itu dibuang dari playlist |

Judul dan channel muncul di OSD selama beberapa detik tiap video. Datanya ditanam `yt-dlp` (`--embed-metadata`), jadi video lama yang sudah ada di cache sebelum fitur ini mungkin belum punya judul.

Dari terminal (di Claude Code bisa pakai `! brainrot next`):

```
brainrot next | prev      ganti video
brainrot mute | pause     toggle suara / pause
brainrot volume 40        atur volume (bisa juga +10 / -10)
brainrot toggle           buka/tutup manual
brainrot stop             nonaktifkan sementara di semua sesi, sampai brainrot start
brainrot stop 30m         nonaktifkan selama 30 menit, lalu aktif lagi sendiri (mis. 90s, 2h; angka saja = menit)
brainrot start            aktifkan lagi (sama dengan brainrot resume)
brainrot fetch            download video sekarang
brainrot clear            hapus video & riwayat tontonan (--all: ikut archive, video lama bisa didownload ulang; favorit tidak dihapus)
brainrot stats            berapa video yang kamu tonton hari ini
brainrot stats --week     rangkuman 7 hari terakhir, per hari
brainrot doctor           cek setup
brainrot version | -v     versi terpasang (sarankan update kalau ada)
brainrot uninstall        copot hook (--purge: ikut hapus cache & config)
```

`brainrot stop` menutup semua jendela dan membuat hook tidak membuka jendela baru; hook tidak dicopot, jadi agent tidak perlu di-restart. `brainrot toggle` tetap bisa membuka jendela secara manual. Status stop terlihat di `brainrot doctor`.

## Config

Jalankan `brainrot config` untuk membuat file config dan melihat lokasinya (`~/.config/brainrot/config`, atau `%USERPROFILE%\.config\brainrot\config` di Windows):

```ini
delay = 8                  # detik sebelum jendela muncul
window = 300x533-24+64     # ukuran & posisi (mpv --geometry): pojok kanan atas
mute = yes
volume = 60                # 0-100
max_minutes = 30
max_cache_mb = 500
max_height = 360
local_dir =                # folder video sendiri (opsional)
mpv_opts = --speed=1.2
cookies_browser = auto     # auto | no | browser[:profil], mis. firefox:Profile 1
update_check = yes         # cek versi terbaru di GitHub & sarankan update

source = https://www.youtube.com/@Fireship/shorts
source = ytsearch20:funny cat shorts
```

**Feed pribadi (default).** brainrot membaca cookies login YouTube dari browser kamu (Firefox, Chrome, Chromium, Brave, Edge, Vivaldi, Opera, Safari, termasuk versi snap/flatpak), dimulai dari profil yang paling baru dipakai. Dari rekomendasi YouTube kamu diambil 8 channel, lalu diunduh shorts dari tab `/shorts` masing-masing. Kalau tidak ada profil yang login YouTube, brainrot pakai channel default. `brainrot doctor` menampilkan profil yang akan dicoba. Matikan dengan `cookies_browser = no`.

Baris `source` selalu ikut diunduh dan menggantikan channel default. Setelah mengubah source, jalankan `brainrot fetch`.

**Hemat RAM/CPU.** mpv default memakai Vulkan (`--vo=gpu`), dan di Linux + XWayland itu bisa memakan ~470 MB RAM dengan CPU 8x lebih tinggi. brainrot karena itu memakai `--vo=xv,gpu` (XVideo dulu, fallback ke gpu): pengukuran di jendela 300x533 turun jadi ~110 MB dan ~2% CPU. Mau kembali ke Vulkan/hardware decode? Set `mpv_opts = --vo=gpu` (atau `--gpu-api=opengl`) di config; opsi `--vo`/`--gpu-api` dari `mpv_opts` selalu menang. Video didownload sebagai H.264 (bukan AV1/VP9 bawaan YouTube) karena decode software-nya paling ringan; `--hwdec` sengaja tidak diaktifkan karena di jendela sekecil ini malah menaikkan RAM ~3x tanpa menghemat CPU.

**Fetch tidak rakus.** Satu fetch berhenti mencari begitu stok video cukup (target 60 video, lebih kecil kalau `max_cache_mb` kecil), jadi yt-dlp tidak dijalankan untuk semua channel padahal cache sudah penuh.

## Update

brainrot mengecek versi terbaru di GitHub saat kamu menjalankan command interaktif (mis. `brainrot doctor`, `brainrot -v`). Pengecekan berjalan di latar dan disimpan di cache, jadi tidak memperlambat command. Kalau ada versi baru, muncul saran update (di stderr, jadi output command tetap bersih):

```text
Update brainrot tersedia: 0.2.0 -> 0.3.0
  Update: curl -fsSL https://raw.githubusercontent.com/fardannozami/brainrot/main/install.sh | sh
  Alternatif: go install github.com/fardannozami/brainrot@latest
  Detail: https://github.com/fardannozami/brainrot/releases/tag/v0.3.0
  Matikan cek otomatis: update_check = no
```

- Pengecekan jalan paling sering tiap 6 jam; pengingat untuk versi yang sama muncul paling sering sekali sehari.
- `brainrot -v` menampilkan versi terpasang (diambil dari build info untuk `go install`).
- Build `dev`/dirty (dari source tanpa tag rilis) tidak ikut mengecek karena tidak ada versi pembanding.
- Hook agent (`start`, `stop`, `warm`, dst.) selalu diam dan tidak pernah menampilkan pemberitahuan ini.
- Matikan lewat config `update_check = no` atau environment `BRAINROT_NO_UPDATE_CHECK=1`.

## Development

```sh
go test ./...
go build -o brainrot . && ./brainrot doctor
```

Untuk rilis, push tag `v*`. GitHub Actions + GoReleaser akan membuat binary untuk Linux, macOS, dan Windows (amd64/arm64).

## Disclaimer

Sumber video adalah YouTube lewat `yt-dlp` dan folder lokal kamu. Cookies browser hanya dibaca lokal oleh `yt-dlp` dan dikirim ke YouTube, tidak disimpan brainrot, tanpa scraping TikTok atau Instagram. Isi video milik pembuatnya. Tanggung jawab penggunaan, termasuk soal ToS YouTube, ada di kamu.

Terinspirasi dari [reelwait](https://github.com/yeheskieltame/reelwait).
