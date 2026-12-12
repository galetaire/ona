# Makes icons/icon256.png (the window, notifications, the .exe and the
# installer) and icons/icon32.png (the tray) from icons/icon.svg.
#
# Microsoft Edge draws the SVG, headless, onto a transparent 1024-pixel
# square; Pillow shrinks it. Run from apps/ona-desktop:
#
#   python build/icons.py
import os, re, subprocess, sys, tempfile
from PIL import Image

EDGE = next((p for p in (
    r"C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe",
    r"C:\Program Files\Microsoft\Edge\Application\msedge.exe",
) if os.path.exists(p)), None)
if not EDGE:
    sys.exit("Microsoft Edge isn't installed where expected")

svg = open("icons/icon.svg", encoding="utf-8").read()
m = re.match(r'<svg width="(\d+)" height="(\d+)"', svg)
w, h = int(m.group(1)), int(m.group(2))
side = max(w, h)
# Centred in a square, drawn at 1024 pixels
square = re.sub(r'<svg width="\d+" height="\d+"',
                f'<svg width="1024" height="1024" viewBox="{-(side - w) / 2} {-(side - h) / 2} {side} {side}"',
                svg, count=1)

with tempfile.TemporaryDirectory() as tmp:
    src, png = os.path.join(tmp, "icon.svg"), os.path.join(tmp, "icon.png")
    open(src, "w", encoding="utf-8").write(square)
    subprocess.run([EDGE, "--headless", "--disable-gpu", "--no-first-run", "--hide-scrollbars",
                    f"--user-data-dir={os.path.join(tmp, 'edge')}", "--default-background-color=00000000",
                    "--window-size=1024,1024", f"--screenshot={png}", "file:///" + src.replace("\\", "/")],
                   check=True, capture_output=True)
    big = Image.open(png).convert("RGBA")
    big.load()

if big.size != (1024, 1024) or big.getpixel((0, 0))[3] != 0:
    sys.exit("Edge didn't draw a transparent 1024-pixel square")
for size in (256, 32):
    big.resize((size, size), Image.LANCZOS).save(f"icons/icon{size}.png", optimize=True)
    print(f"icons/icon{size}.png")
