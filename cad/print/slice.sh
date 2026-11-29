#!/bin/sh
# Slices one STL for the Elegoo Mars 3 Pro: tilts it, adds supports and a
# raft with PrusaSlicer, converts to .ctb with UVtools, and copies the
# proven print settings from settings_reference.ctb.
# Usage: ./slice.sh <name of a file in ../out, without .stl> [tilt about x, default 30] [tilt about y, default 0]
set -e
cd "$(dirname "$0")"
NAME="$1"
TILT="${2:-30}"
TILT_Y="${3:-0}"
# Supports: 40 % of the slicer's usual number. The usual number was far more
# than needed and a lot of work to remove.
SUPPORTS=40
UV="$HOME/Applications/UVtools.app/Contents/MacOS"
PRUSA=/Applications/PrusaSlicer.app/Contents/MacOS/PrusaSlicer
rm -f "$NAME.sl1" "$NAME.ctb" "$NAME.encrypted.ctb"
"$PRUSA" --export-sla \
  --load "$UV/Assets/PrusaSlicer/printer/Elegoo Mars 3.ini" \
  --load "$UV/Assets/PrusaSlicer/sla_print/Universal 0.05 - Medium Supports.ini" \
  --load resin_standard.ini \
  --material-ow-support-points-density-relative "$SUPPORTS" \
  --rotate-y "$TILT_Y" --rotate-x "$TILT" --output "$NAME.sl1" "../out/$NAME.stl" | tail -1
"$UV/UVtoolsCmd" --no-progress convert "$NAME.sl1" auto "$NAME.ctb" --version 4 | tail -1
mv "$NAME.encrypted.ctb" "$NAME.ctb"
"$UV/UVtoolsCmd" --no-progress copy-parameters settings_reference.ctb "$NAME.ctb" | tail -1
# The settings the servo fit test printed well with: 0.05 mm layers, 4 s per
# layer, 35 s for the first layers. The resin maker's much shorter times
# (2 s at 0.1 mm) left the layers too soft on this printer: the print tore.
"$UV/UVtoolsCmd" --no-progress set-properties "$NAME.ctb" ExposureTime=4 BottomExposureTime=35 | tail -1
"$UV/UVtoolsCmd" --no-progress print-properties "$NAME.ctb" | grep -E "^(LayerHeight|PrintHeight|LayerCount|ExposureTime|BottomExposureTime|PrintTime|MaterialMilliliters|BoundingRectangleMillimeters):"
"$UV/UVtoolsCmd" --no-progress print-issues "$NAME.ctb" -i -t -e | tail -1
rm -f "$NAME.sl1"
