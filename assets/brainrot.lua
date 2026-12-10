-- brainrot: hitung reels yang ditonton + scroll = ganti video.
local opts = { count = "", seen = "" }
require("mp.options").read_options(opts, "brainrot")

local n = 0
mp.register_event("file-loaded", function()
  n = n + 1
  if n == 1 then mp.osd_message("brainrot · scroll = ganti video", 2) end
  local f = opts.count ~= "" and io.open(opts.count, "w")
  if f then
    f:write(n)
    f:close()
  end
  -- riwayat tontonan, dibaca brainrot untuk mendahulukan video yang belum ditonton
  local path = mp.get_property("path")
  local s = path and opts.seen ~= "" and io.open(opts.seen, "a")
  if s then
    s:write(path, "\n")
    s:close()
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
