# Ona's logo (ona.svg) as an adaptive-icon foreground VectorDrawable: every
# path but the first (the navy rounded square, which becomes the icon's
# background colour), centred on the disc, scaled so the disc fills the
# launcher's safe zone.
import re, sys
svg = open(sys.argv[1], encoding="utf-8").read()
out = sys.argv[2]
paths = re.findall(r"<path ([^>]*?)/>", svg)
assert len(paths) > 3, len(paths)
cx, cy = 3361, 1097          # the disc's centre, in the SVG's coordinates
disc = 2 * (812 + 89)        # its diameter with the orange ring
side = disc * 108 / 70       # the disc takes 70 of the icon's 108 units
tx, ty = side / 2 - cx, side / 2 - cy

def attr(a, name):
    m = re.search(name + r'="([^"]*)"', a)
    return m.group(1) if m else None

def moved(d, transform):
    """A path's points through its transform="matrix(...)": VectorDrawable
    has no matrix, and leaving it out puts the line at the corner. Only
    straight lines (M and L) are moved, which is what the logo has."""
    m = list(map(float, re.match(r"matrix\(([^)]*)\)", transform).group(1).replace(",", " ").split()))
    assert re.fullmatch(r"[ML0-9.\s-]+", d), d
    nums = list(map(float, re.findall(r"-?[\d.]+", d)))
    pts = [(m[0] * x + m[2] * y + m[4], m[1] * x + m[3] * y + m[5]) for x, y in zip(nums[::2], nums[1::2])]
    return "M" + " ".join(f"{x:.3f} {y:.3f}" for x, y in pts)

items = []
for a in paths[1:]:
    d = attr(a, "d")
    if attr(a, "transform"):
        d = moved(d, attr(a, "transform"))
    fill, stroke = attr(a, "fill"), attr(a, "stroke")
    props = [f'android:pathData="{d}"']
    props.append(f'android:fillColor="{fill if fill and fill != "none" else "#00000000"}"')
    if stroke and stroke != "none":
        props.append(f'android:strokeColor="{stroke}"')
        props.append(f'android:strokeWidth="{attr(a, "stroke-width")}"')
        props.append(f'android:strokeMiterLimit="{attr(a, "stroke-miterlimit") or 4}"')
        if attr(a, "stroke-linecap"):
            props.append(f'android:strokeLineCap="{attr(a, "stroke-linecap")}"')
    if attr(a, "fill-rule") == "evenodd":
        props.append('android:fillType="evenOdd"')
    items.append("        <path\n            " + "\n            ".join(props) + " />")

xml = f'''<?xml version="1.0" encoding="utf-8"?>
<!-- Made from ona-inbox/ona.svg by scripts/svg2vector.py: the logo's disc,
     centred, for the adaptive icon (the navy square is its background) -->
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    android:width="108dp"
    android:height="108dp"
    android:viewportWidth="{side:.1f}"
    android:viewportHeight="{side:.1f}">
    <group
        android:translateX="{tx:.1f}"
        android:translateY="{ty:.1f}">
{chr(10).join(items)}
    </group>
</vector>
'''
open(out, "w", encoding="utf-8", newline="\n").write(xml)
print(len(items), "paths")
