#!/bin/sh
# Makes icons/menubar.png, the Mac's menu bar icon, from icons/icon.svg: the
# outline and the dot in black, the fills left out, the strokes thicker to
# read at menu bar size. macOS draws it as a template, in the menu bar's
# own colour. 44 pixels square (22 points on a Retina screen). Needs
# rsvg-convert and Python with Pillow; in the Linux build image:
#
#   docker run --rm -v "$PWD:/w" -w /w ona-linux-build sh -c \
#     'apt-get update -qq && apt-get install -y -qq librsvg2-bin python3-pil >/dev/null && sh build/mac/menubar-icon.sh'
set -eu
tmp=$(mktemp -d)
sed -e 's/fill="#F4F7FB"/fill="none"/g; s/fill="#7FB1DB"/fill="none"/g; s/fill="#ED7D31"/fill="#000000"/g' \
    -e 's/stroke="#14264A"/stroke="#000000"/g; s/stroke-width="45.8333"/stroke-width="80"/g; s/stroke-width="4.58333"/stroke-width="0"/g' \
    icons/icon.svg > "$tmp/menubar.svg"
rsvg-convert -w 880 "$tmp/menubar.svg" -o "$tmp/menubar.png"
python3 - "$tmp/menubar.png" <<'PY'
import sys
from PIL import Image
art = Image.open(sys.argv[1]).convert("RGBA")
art = art.crop(art.getbbox())
scale = 40 / max(art.size)
art = art.resize((round(art.width * scale), round(art.height * scale)), Image.LANCZOS)
out = Image.new("RGBA", (44, 44), (0, 0, 0, 0))
out.paste(art, ((44 - art.width) // 2, (44 - art.height) // 2), art)
out.save("icons/menubar.png", optimize=True)
print("icons/menubar.png", art.size)
PY
rm -rf "$tmp"
