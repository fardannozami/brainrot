-- brainrot: hitung reels yang ditonton + scroll = ganti video.
local opts = { count = "", seen = "", idle = "" }
require("mp.options").read_options(opts, "brainrot")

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
  if path and not played[path] and seenBefore(path) then
    mp.command("playlist-remove current")
  end
end)

local n = 0
mp.register_event("file-loaded", function()
  n = n + 1
  if n == 1 then mp.osd_message("brainrot · scroll = ganti video", 2) end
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
