#!/bin/sh
# supervise.sh MODEL LOG — keep one model's session playing to TARGET.
#
# A run ends for three honest reasons: it used its -turns budget, the provider
# rate-limited it, or the model stopped answering. None of them should end the
# experiment, so this resumes the same session (same PLAY_ID/PLAY_TOKEN, same
# save) whenever no player process for that model is alive and the session is
# short of the target. It never runs two players on one session.
#
# The session name is set once, at creation, by the player itself; resuming
# leaves it alone rather than renaming the save on every restart.
set -eu
model=$1
log=$2
TARGET="${TARGET:-10000}"
url="${URL:-http://127.0.0.1:8181/graphql}"
cd "$(dirname "$0")"

# alive reports whether a player for exactly this model is running. The model id
# is compared as a whole argv token, not as a substring: "llmplayer -model
# jev-1.13" also matches the command line of "-model jev-1.13-free" under a
# plain pgrep -f, which would let a sibling model's process look like ours and
# stall the resume loop forever.
alive() {
	ps -eo command= | awk -v bin=llmplayer -v model="$model" '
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

id=$(grep -o 'created session [0-9a-f]*' "$log" | head -1 | awk '{print $3}')
tok=$(grep -o 'PLAY_TOKEN=[^ ]*' "$log" | head -1 | cut -d= -f2)
[ -n "$id" ] || { echo "$model: no session id in $log"; exit 1; }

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

while :; do
	set -- $(state)
	tick=$1 over=$2
	[ "$tick" -lt 0 ] && { sleep 30; continue; }
	[ "$over" = "True" ] && { echo "$model: run ended at tick $tick"; exit 0; }
	[ "$tick" -ge "$TARGET" ] && { echo "$model: reached tick $tick"; exit 0; }
	if alive; then
		sleep 30
		continue
	fi
	echo "$model: resuming $id at tick $tick -> $TARGET"
	PLAY_ID=$id PLAY_TOKEN=$tok LLM_TIMEOUT_SECONDS=420 LLM_RETRIES=6 \
		./llmplayer -model "$model" -until "$TARGET" -turns 2000 \
		>> "$log" 2>&1 || true
	sleep 20
done
