# Ona's Android launcher icon and startup logo, from icons/launcher.png
# (needs Pillow):
#
#   python scripts/png2icons.py icons/launcher.png app/src/main/res/drawable-nodpi
#
# ic_launcher_foreground.png: the drawing without its rounded square (whose
#   colour is the adaptive icon's background, launcher_background), centred
#   and scaled so all of it stays inside the 66dp circle that every launcher
#   shape keeps, of the icon's 108.
# ic_logo.png: the whole drawing, rounded square too, for the screen Ona
#   shows while it starts (160dp).
import math, os, sys

from PIL import Image

src, out = sys.argv[1:3]
SQUARE = (244, 177, 131)  # launcher_background, in colors.xml
FG = 432  # 108dp at xxxhdpi
LOGO = 640  # 160dp at xxxhdpi

whole = Image.open(src).convert("RGBA")
w, h = whole.size

# The drawing alone: the square's colour, and the corners outside it, go
drawing = whole.copy()
px = drawing.load()
for y in range(h):
    for x in range(w):
        r, g, b, a = px[x, y]
        if a and abs(r - SQUARE[0]) + abs(g - SQUARE[1]) + abs(b - SQUARE[2]) < 40:
            px[x, y] = (0, 0, 0, 0)
box = drawing.getchannel("A").point(lambda v: 255 if v > 8 else 0).getbbox()
cx, cy = (box[0] + box[2]) / 2, (box[1] + box[3]) / 2
alpha = drawing.getchannel("A").load()
reach = max(math.hypot(x - cx, y - cy) for y in range(h) for x in range(w) if alpha[x, y] > 8)

scale = 33 / 108 * FG / reach
small = drawing.resize((round(w * scale), round(h * scale)), Image.LANCZOS)
fg = Image.new("RGBA", (FG, FG), (0, 0, 0, 0))
fg.alpha_composite(small, (round(FG / 2 - cx * scale), round(FG / 2 - cy * scale)))
os.makedirs(out, exist_ok=True)
fg.save(os.path.join(out, "ic_launcher_foreground.png"), optimize=True)

side = max(w, h)
square = Image.new("RGBA", (side, side), (0, 0, 0, 0))
square.alpha_composite(whole, ((side - w) // 2, (side - h) // 2))
square.resize((LOGO, LOGO), Image.LANCZOS).save(os.path.join(out, "ic_logo.png"), optimize=True)
print("ic_launcher_foreground.png, ic_logo.png in", out)
