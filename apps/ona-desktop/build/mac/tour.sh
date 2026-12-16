#!/bin/sh
# Opens Ona.app in the offline test world with -tour and takes a screenshot
# of the screen at each view it announces: how CI's Mac, which nobody
# watches, shows us the window. Fails unless every view was taken.
#
#   sh build/mac/tour.sh dist/Ona.app shots
set -eu
app=$1 out=$2
mkdir -p "$out"
data="${TMPDIR:-/tmp}/ona-tour-$$"
"$app/Contents/MacOS/Ona" -offline -tour -data "$data" 2>"$out/ona.log" | while read -r line; do
  case "$line" in
    "tour: done") echo "$line" ;;
    "tour: "*)
      name=${line#tour: }
      screencapture -x "$out/$name.png"
      echo "took $name"
      ;;
  esac
done
for view in inbox message write settings notifications hidden; do
  [ -s "$out/$view.png" ] || { echo "no screenshot of $view" >&2; cat "$out/ona.log" >&2; exit 1; }
done
