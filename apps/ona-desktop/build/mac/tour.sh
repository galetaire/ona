#!/bin/sh
# Opens Ona.app in the offline test world with -tour, first the classic
# window (-newui=false) and then the one it opens with, and takes a screenshot of the screen at each
# view it announces: how CI's Mac, which nobody watches, shows us the window.
# Fails unless every view was taken.
#
#   sh build/mac/tour.sh dist/Ona.app shots
set -eu
app=$1 out=$2
mkdir -p "$out"
tour() {
  log=$1
  shift
  "$app/Contents/MacOS/Ona" -offline -tour "$@" 2>"$out/$log" | while read -r line; do
    case "$line" in
      "tour: done") echo "$line" ;;
      "tour: "*)
        name=${line#tour: }
        screencapture -x "$out/$name.png"
        echo "took $name"
        ;;
    esac
  done
}
data="${TMPDIR:-/tmp}/ona-tour-$$"
tour ona.log -data "$data" -newui=false
# The new window (docs/ona-desktop-ui.md)
tour ona-new.log -data "$data-new"
for view in inbox message write settings notifications appearance switched hidden new-inbox new-message new-table new-dark new-reply new-draft new-people new-settings new-signature new-welcome; do
  [ -s "$out/$view.png" ] || { echo "no screenshot of $view" >&2; cat "$out"/*.log >&2; exit 1; }
done
