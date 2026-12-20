#!/bin/sh
# Run the card binary in place so the Vault can identify it. Q2 Pod stops the
# launcher and its child before USB storage unmounts the card.
tmp=${Q2_PLEX_TMP:-/tmp}
pid=$tmp/q2-plex
if [ "${1:-}" != "--loop" ]; then
  if [ -f "$pid" ] && kill -0 "$(cat "$pid")" 2>/dev/null; then exit 0; fi
  # Q2 Pod sets Q2_APP_DIR (.plex or .q2/apps/plex); older firmware: from $0.
  dir=${Q2_APP_DIR:-}
  [ -n "$dir" ] || dir=$(CDPATH= cd -- "$(dirname "$0")" && pwd) || exit 1
  cp -f "$0" "$tmp/q2-plex.run" || exit 1
  /bin/sh "$tmp/q2-plex.run" --loop "$dir" </dev/null >/dev/null 2>&1 &
  echo $! > "$pid"
  exit 0
fi
dir=$2
child=
trap '[ -n "$child" ] && kill -TERM "$child" 2>/dev/null && { (sleep 2; kill -KILL "$child") 2>/dev/null & guard=$!; wait "$child"; kill "$guard" 2>/dev/null; }; rm -f "$pid" "$tmp/q2-plex.run"; exit 0' TERM INT
"$dir/q2-plex" -dir "$dir" >"$tmp/q2-plex.log" 2>&1 &
child=$!
wait "$child"
rm -f "$pid" "$tmp/q2-plex.run"
