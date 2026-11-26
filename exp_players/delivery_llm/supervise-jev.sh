#!/bin/sh
# supervise-jev.sh MODEL LOG [ID [TOKEN]] — keep a Jev session playing to TARGET.
#
# Same contract as supervise.sh; the Jev player differs in one way that matters
# here: its turns are fast, so a run mostly ends on the -cycles budget or a
# transient provider error.
#
# ID and TOKEN are optional: omit them and they are read from LOG the same way
# supervise.sh reads them, i.e. from the "created session …" line and the
# PLAY_TOKEN=… pair the player prints once when it creates a session.
set -eu
model=$1 log=$2
id="${3:-}"
tok="${4:-}"
TARGET="${TARGET:-10000}"
url="${URL:-http://127.0.0.1:8181/graphql}"
bin="${JEV_BIN:-../delivery_jev/jevplayer}"
cd "$(dirname "$0")"

if [ -z "$id" ]; then
	id=$(grep -o 'created session [0-9a-f]*' "$log" | head -1 | awk '{print $3}')
	[ -n "$id" ] || { echo "$model: no session id in $log; pass ID TOKEN explicitly"; exit 1; }
fi
if [ -z "$tok" ]; then
	tok=$(grep -o 'PLAY_TOKEN=[^ ]*' "$log" | head -1 | cut -d= -f2)
	[ -n "$tok" ] || { echo "$model: no PLAY_TOKEN in $log; pass TOKEN explicitly"; exit 1; }
fi

state() {
	curl -s -m 15 -X POST "$url" -H 'content-type: application/json' \
		-d "{\"query\":\"{delivery{session(id:\\\"$id\\\"){tick runOver}}}\"}" |
		python3 -c 'import json,sys
try:
    s = json.load(sys.stdin)["data"]["delivery"]["session"]
    print(s["tick"], s["runOver"])
except Exception:
    print(-1, "False")'
}

# alive reports whether a jevplayer for exactly this model is running. The model
# id is compared as a whole argv token, not as a substring: "jevplayer -model
# jev-1.13" also matches the command line of "-model jev-1.13-free" under a
# plain pgrep -f, which would let a sibling model's process look like ours and
# stall the resume loop forever. $bin may hold a path, so the basename is what
# identifies the player.
alive() {
	ps -eo command= | awk -v bin="${bin##*/}" -v model="$model" '
		{
			ours = 0
			for (i = 1; i <= NF; i++) {
				t = $i
				n = length(bin)
				if (t == bin || (length(t) > n && substr(t, length(t) - n) == "/" bin)) ours = 1
			}
			if (!ours) next
			for (i = 1; i < NF; i++) if ($i == "-model" && $(i + 1) == model) { found = 1; exit }
		}
		END { exit found ? 0 : 1 }'
}

while :; do
	set -- $(state)
	tick=$1 over=$2
	[ "$tick" -lt 0 ] && { sleep 30; continue; }
	[ "$over" = "True" ] && { echo "$model: run ended at tick $tick"; exit 0; }
	[ "$tick" -ge "$TARGET" ] && { echo "$model: reached tick $tick"; exit 0; }
	# A live jevplayer on this session already owns the clock.
	if alive; then
		sleep 30
		continue
	fi
	echo "$model: resuming $id at tick $tick -> $TARGET"
	PLAY_ID=$id PLAY_TOKEN=$tok "$bin" -model "$model" -until "$TARGET" -cycles 5000 -ticks 10 >> "$log" 2>&1 || true
	sleep 20
done
