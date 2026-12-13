# Ona's Android icons, as VectorDrawables, from the drawings in icons/:
#
#   python scripts/svg2vector.py foreground icons/launcher.svg app/src/main/res/drawable/ic_launcher_foreground.xml
#   python scripts/svg2vector.py logo icons/launcher.svg app/src/main/res/drawable/ic_logo.xml
#   python scripts/svg2vector.py notification icons/notification.svg app/src/main/res/drawable/ic_notification.xml
#
# foreground: the launcher icon's drawing without its rounded square (whose
#   colour is the adaptive icon's background, launcher_background), centred
#   and scaled so all of it stays inside the 66dp circle that every launcher
#   shape keeps, of the icon's 108.
# logo: the whole drawing, rounded square too, for the screen Ona shows
#   while it starts.
# notification: the drawing in 24dp with 2dp around it. Android uses only
#   its shape.
#
# It reads what the drawings use: <path> and <rect>, M/L/C/Z with absolute
# coordinates, and transform="matrix(...)" on lines and curves. A clipPath in
# <defs> (PowerPoint adds one the size of the picture) is left out.
import math, re, sys

mode, src, out = sys.argv[1:4]
svg = open(src, encoding="utf-8").read()
w, h = (float(x) for x in re.match(r'<svg width="(\d+)" height="(\d+)"', svg).groups())
gx, gy = (float(x) for x in re.search(r'<g\b[^>]*\btransform="translate\(([-\d.]+) ([-\d.]+)\)"[^>]*>', svg).groups())
svg = re.sub(r"<defs>.*?</defs>", "", svg, flags=re.S)


def attr(a, name):
    m = re.search(r'\b' + name + r'="([^"]*)"', a)
    return m.group(1) if m else None


def tokens(d):
    return re.findall(r"[MLCZmlcz]|-?\d*\.?\d+(?:e-?\d+)?", d)


def points(d):
    """The points a path passes through, curves sampled, for its bounds"""
    pts, cmd, nums, cur = [], None, [], (0, 0)
    toks = tokens(d) + ["Z"]
    for t in toks:
        if t.isalpha():
            cmd, nums = t, []
            if t in "Zz":
                continue
        else:
            nums.append(float(t))
            if cmd in "ML" and len(nums) == 2:
                cur = tuple(nums); pts.append(cur); nums = []; cmd = "L"
            elif cmd == "C" and len(nums) == 6:
                (x1, y1, x2, y2, x3, y3), (x0, y0) = nums, cur
                for i in range(1, 25):
                    s = i / 24
                    pts.append(((1-s)**3*x0 + 3*(1-s)**2*s*x1 + 3*(1-s)*s*s*x2 + s**3*x3,
                                (1-s)**3*y0 + 3*(1-s)**2*s*y1 + 3*(1-s)*s*s*y2 + s**3*y3))
                cur = (x3, y3); nums = []
    assert all(c in "MLCZ" for c in re.findall(r"[A-Za-z]", d)), d
    return pts


def moved(d, transform):
    """A path's points through its matrix (VectorDrawable paths have none).
    With absolute M, L and C every number pair is a point, so each moves."""
    m = list(map(float, re.match(r"matrix\(([^)]*)\)", transform).group(1).replace(",", " ").split()))
    assert re.fullmatch(r"[MLCZ0-9.e\s-]+", d), d
    out, nums = [], []
    for t in tokens(d):
        if t.isalpha():
            out.append(t)
        else:
            nums.append(float(t))
            if len(nums) == 2:
                x, y = nums
                out.append(f"{m[0] * x + m[2] * y + m[4]:.2f} {m[1] * x + m[3] * y + m[5]:.2f}")
                nums = []
    return " ".join(out)


shapes = []  # (pathData, attributes), in the drawing's coordinates
for tag, a in re.findall(r"<(path|rect) ([^>]*?)/?>", svg):
    if tag == "rect":
        x, y, rw, rh = (float(attr(a, k)) for k in ("x", "y", "width", "height"))
        d = f"M{x} {y} L{x + rw} {y} L{x + rw} {y + rh} L{x} {y + rh} Z"
    else:
        d = attr(a, "d")
        if attr(a, "transform"):
            d = moved(d, attr(a, "transform"))
    shapes.append((d, a))

background = None
if mode == "foreground":
    # The first shape is the rounded square: it becomes the background colour
    background = attr(shapes[0][1], "fill")
    shapes = shapes[1:]

# The drawing's extent, strokes included
pts = []
for d, a in shapes:
    half = float(attr(a, "stroke-width") or 0) / 2 if (attr(a, "stroke") or "none") != "none" else 0
    for x, y in points(d):
        pts += [(x - half, y - half), (x + half, y + half), (x - half, y + half), (x + half, y - half)]
x0, x1 = min(p[0] for p in pts), max(p[0] for p in pts)
y0, y1 = min(p[1] for p in pts), max(p[1] for p in pts)
cx, cy = (x0 + x1) / 2, (y0 + y1) / 2

if mode == "foreground":
    size_dp = 108
    reach = max(math.hypot(x - cx, y - cy) for x, y in pts)
    units = reach * 108 / 33          # the drawing's reach fills 33dp of 54
elif mode == "logo":
    size_dp = 160
    units = max(w, h)
    cx, cy = w / 2 - gx, h / 2 - gy   # the picture's centre, inside its translate
elif mode == "notification":
    size_dp = 24
    units = max(x1 - x0, y1 - y0) * 24 / 20
else:
    sys.exit("mode: foreground, logo or notification")

items = []
for d, a in shapes:
    fill, stroke = attr(a, "fill"), attr(a, "stroke")
    props = [f'android:pathData="{d}"']
    if fill and fill != "none":
        props.append(f'android:fillColor="{fill}"')
    if stroke and stroke != "none":
        props += [f'android:strokeColor="{stroke}"', f'android:strokeWidth="{attr(a, "stroke-width")}"',
                  f'android:strokeMiterLimit="{attr(a, "stroke-miterlimit") or 4}"']
        if attr(a, "stroke-linecap"):
            props.append(f'android:strokeLineCap="{attr(a, "stroke-linecap")}"')
    if attr(a, "fill-rule") == "evenodd":
        props.append('android:fillType="evenOdd"')
    items.append("        <path\n            " + "\n            ".join(props) + " />")

note = {
    "foreground": f"the launcher icon's drawing, centred, inside the 66dp\n     circle every launcher shape keeps (its rounded square, {background}, is\n     the background colour)",
    "logo": "the whole launcher drawing, for the screen Ona shows\n     while it starts",
    "notification": "the notification icon (Android uses only its shape:\n     white in the status bar, Ona's orange in the shade)",
}[mode]
xml = f'''<?xml version="1.0" encoding="utf-8"?>
<!-- Made from {src} by scripts/svg2vector.py: {note} -->
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    android:width="{size_dp}dp"
    android:height="{size_dp}dp"
    android:viewportWidth="{units:.1f}"
    android:viewportHeight="{units:.1f}">
    <group
        android:translateX="{units / 2 - cx:.1f}"
        android:translateY="{units / 2 - cy:.1f}">
{chr(10).join(items)}
    </group>
</vector>
'''
open(out, "w", encoding="utf-8", newline="\n").write(xml)
print(out, len(items), "paths", f"background {background}" if background else "")
