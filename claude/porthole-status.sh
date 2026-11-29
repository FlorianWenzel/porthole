#!/bin/sh
# Shows what a Claude Code session is doing on the porthole display.
# Meant to be run by Claude Code hooks; see claude/README.md.
#
# Usage: porthole-status.sh <working|waiting|done|error|idle> [title]
# Needs PORTHOLE_URL (e.g. https://porthole.example.com) and PORTHOLE_TOKEN.
state="$1"
title="$2"
[ -n "$PORTHOLE_URL" ] && [ -n "$PORTHOLE_TOKEN" ] || exit 0
case "$state" in
  working) : "${title:=Working}"; ttl=3600 ;;
  waiting) : "${title:=Your turn}"; ttl=3600 ;;
  done) : "${title:=Done}"; ttl=600 ;;
  error) : "${title:=Error}"; ttl=3600 ;;
  *) state=idle; : "${title:=Idle}"; ttl=60 ;;
esac
# The detail line is the project folder's name. Hooks get JSON on standard
# input, which is not needed here.
project=$(basename "$PWD" | tr -d '"\\')
title=$(printf '%s' "$title" | tr -d '"\\')
curl -s -m 3 -o /dev/null -X POST "$PORTHOLE_URL/api/show" \
  -H "Authorization: Bearer $PORTHOLE_TOKEN" -H "Content-Type: application/json" \
  -d "{\"kind\":\"status\",\"state\":\"$state\",\"title\":\"$title\",\"detail\":\"$project\",\"ttl_seconds\":$ttl}" || true
exit 0
