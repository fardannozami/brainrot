-- brainrot: hitung reels yang ditonton + scroll = ganti video.
local opts = { count = "", seen = "", idle = "", favdir = "", favqueue = "", blocks = "", opener = "" }
require("mp.options").read_options(opts, "brainrot")

local function basename(p)
  return p and p:match("([^/\\]+)$")
end

-- Nama file tanpa ekstensi. Download baru: "<id> [<channel_id>].<ext>".
local function stem(p)
  local name = basename(p)
  return name and (name:gsub("%.[^%.]+$", ""))
end

local function youtubeID(p)
  local id = (stem(p) or ""):match("^(%w[%w_-]*)")
  if id and #id == 11 then return id end
  return nil
end

local function channelID(p)
  local id = (basename(p) or ""):match("%[([%w_-]+)%]")
  if id == "NA" then return nil end -- yt-dlp tidak punya channel_id untuk video ini
  return id
end

-- Video favorit tidak dihapus dari playlist walau path-nya sudah ada di seen.log:
-- favorit memang diputar ulang sebagai cadangan saat tidak ada video baru.
local function inFavorites(path)
  return opts.favdir ~= "" and path and path:sub(1, #opts.favdir) == opts.favdir
end

-- Video yang diputar di sesi ini boleh diputar lagi lewat prev; selain itu video yang
-- sudah ada di seen.log (mis. baru ditonton di jendela agent lain) dilewati.
local played = {}
local function seenBefore(path)
  local f = opts.seen ~= "" and io.open(opts.seen, "r")
  if not f then return false end
  for line in f:lines() do
    if line == path then
      f:close()
      return true
    end
  end
  f:close()
  return false
end

mp.register_event("start-file", function()
  local path = mp.get_property("path")
  if path and not played[path] and not inFavorites(path) and seenBefore(path) then
    mp.command("playlist-remove current")
  end
end)

local function truncate(s, n)
  if #s <= n then return s end
  return s:sub(1, n - 1) .. "…"
end

-- Judul & channel dibaca dari metadata yang ditanam yt-dlp (--embed-metadata).
-- Video lama tanpa metadata tidak menampilkan apa-apa.
local function infoMessage()
  local path = mp.get_property("path")
  local title = mp.get_property("media-title")
  -- mpv memakai nama file kalau tidak ada judul tertanam: jangan tampilkan itu.
  if path and (title == basename(path) or title == stem(path)) then title = nil end
  local channel = mp.get_property("metadata/by-key/artist") or mp.get_property("metadata/by-key/uploader")
  local lines = {}
  if title and title ~= "" then table.insert(lines, truncate(title, 70)) end
  if channel and channel ~= "" then table.insert(lines, truncate(channel, 40)) end
  return table.concat(lines, "\n")
end

local n = 0
mp.register_event("file-loaded", function()
  n = n + 1
  local msg = infoMessage()
  if n == 1 then
    if msg ~= "" then msg = msg .. "\n" end
    msg = msg .. "scroll ganti · o buka · s favorit · b blokir"
  end
  if msg ~= "" then mp.osd_message(msg, 3) end
  local f = opts.count ~= "" and io.open(opts.count, "w")
  if f then
    f:write(n)
    f:close()
  end
  -- riwayat tontonan: video di sini tidak akan diputar lagi di sesi berikutnya
  local path = mp.get_property("path")
  if path then played[path] = true end
  local s = path and opts.seen ~= "" and io.open(opts.seen, "a")
  if s then
    s:write(path, "\n")
    s:close()
  end
end)

-- Playlist habis: brainrot menambahkan video baru begitu fetch selesai, atau menutup
-- jendela kalau tidak ada lagi yang bisa ditunggu.
mp.observe_property("idle-active", "bool", function(_, idle)
  if opts.idle == "" then return end
  if idle then
    local f = io.open(opts.idle, "w")
    if f then f:close() end
    mp.osd_message("video baru habis · lagi cari video baru…", 600)
  else
    os.remove(opts.idle)
    mp.osd_message("", 0)
  end
end)

local function readAll(path)
  local f = path ~= "" and io.open(path, "r")
  if not f then return "" end
  local b = f:read("*a")
  f:close()
  return b or ""
end

local function appendLine(path, line)
  local f = path ~= "" and io.open(path, "a")
  if not f then return false end
  f:write(line, "\n")
  f:close()
  return true
end

-- o: buka video di browser. Nama file diawali ID YouTube, jadi URL shorts bisa
-- dibuat tanpa memanggil yt-dlp lagi.
local function openInBrowser()
  local id = youtubeID(mp.get_property("path"))
  if not id then
    mp.osd_message("video ini tidak punya ID YouTube", 2)
    return
  end
  if opts.opener == "" then
    mp.osd_message("pembuka browser tidak tersedia", 2)
    return
  end
  local url = "https://www.youtube.com/shorts/" .. id
  local args = { opts.opener, url }
  if opts.opener == "cmd" then args = { "cmd", "/c", "start", "", url } end
  mp.command_native_async({ name = "subprocess", args = args, playback_only = false })
  mp.osd_message("buka: youtube.com/shorts/" .. id, 2)
end
mp.add_key_binding(nil, "open", openInBrowser)

-- s: simpan/buang favorit. Penyalinan file dilakukan proses Go lewat antrean;
-- Lua cukup memeriksa apakah file favoritnya sudah ada.
local function toggleFavorite()
  local path = mp.get_property("path")
  if not path or opts.favdir == "" or opts.favqueue == "" then
    mp.osd_message("favorit tidak tersedia", 2)
    return
  end
  local exists = io.open(opts.favdir .. "/" .. basename(path), "r")
  if exists then
    exists:close()
    if appendLine(opts.favqueue, "D\t" .. path) then mp.osd_message("favorit dihapus", 2) end
  else
    if appendLine(opts.favqueue, "A\t" .. path) then mp.osd_message("favorit disimpan", 2) end
  end
end
mp.add_key_binding(nil, "save", toggleFavorite)

-- b: channel tidak tertarik. ID channel ditulis ke blocks.txt (dipakai saat fetch),
-- video lain dari channel itu dibuang dari playlist, lalu video ini dilewati.
local function blockChannel()
  local path = mp.get_property("path")
  local id = channelID(path)
  if not id then
    mp.osd_message("channel tidak dikenali di nama file", 2)
    return
  end
  if opts.blocks == "" then
    mp.osd_message("daftar blokir tidak tersedia", 2)
    return
  end
  local known = false
  for line in readAll(opts.blocks):gmatch("[^\n]+") do
    if line:match("^%s*(.-)%s*$") == id then known = true end
  end
  if not known and not appendLine(opts.blocks, id) then
    mp.osd_message("daftar blokir tidak tersedia", 2)
    return
  end
  -- nama channel dibaca sebelum playlist diubah, kalau tidak metadata sudah milik video berikutnya
  local name = mp.get_property("metadata/by-key/artist")
  local pl = mp.get_property_native("playlist") or {}
  for i = #pl, 1, -1 do
    local e = pl[i]
    if not e.current and e.filename and e.filename:find("[" .. id .. "]", 1, true) then
      mp.commandv("playlist-remove", i - 1)
    end
  end
  mp.commandv("playlist-remove", "current")
  if not name or name == "" then name = id end
  mp.osd_message("channel diblokir: " .. truncate(name, 40), 2)
end
mp.add_key_binding(nil, "block", blockChannel)

-- Satu gesture trackpad mengirim puluhan event wheel, jadi hanya event pertama
-- setelah jeda 0.4 detik yang dihitung: satu gesture = satu video.
local last = 0
local function swipe(cmd)
  return function()
    local now = mp.get_time()
    if now - last >= 0.4 then mp.command(cmd) end
    last = now
  end
end
mp.add_key_binding(nil, "next", swipe("playlist-next"))
mp.add_key_binding(nil, "prev", swipe("playlist-prev"))
