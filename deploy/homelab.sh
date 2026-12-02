#!/usr/bin/env bash
# Deploy the Bankshot server to the homelab Mac mini as a per-user launchd agent.
#
#   deploy/homelab.sh install [binary]   copy the binary, (re)start the agent
#   deploy/homelab.sh status             agent state, port owner, last log lines
#   deploy/homelab.sh logs [lines]       tail ~/bankshot/logs/server.log
#   deploy/homelab.sh fetch              copy run CSVs to ./logs/homelab/
#   deploy/homelab.sh uninstall          stop the agent and remove its plist
#
# Everything lives in ~/bankshot on the Mac (bin/, logs/, the filled-in plist).
# The only file outside it is ~/Library/LaunchAgents/com.bankshot.server.plist,
# which launchd needs to start the agent at login. Only the label
# com.bankshot.server is ever loaded or unloaded; install refuses to run if any
# other process holds the port. Nothing else on the Mac is touched.
#
# Settings (environment): HOMELAB_HOST (default homelab, an ssh alias),
# HOMELAB_PORT (default 8090; 8080 is taken there), HOMELAB_DEBUG (default 1:
# also write the -debug delivery CSV).
set -euo pipefail

HOST=${HOMELAB_HOST:-homelab}
PORT=${HOMELAB_PORT:-8090}
DEBUG=${HOMELAB_DEBUG:-1}
LABEL=com.bankshot.server
HERE=$(cd "$(dirname "$0")" && pwd)

die() { echo "homelab: $*" >&2; exit 1; }

# remote ARGS... < script: run a bash script on the Mac with positional args.
remote() { ssh -o BatchMode=yes "$HOST" bash -s -- "$@"; }

install() {
	local bin=${1:-dist/bankshot-darwin-arm64}
	[[ -f $bin ]] || die "no binary at $bin (run: make homelab)"
	[[ $PORT =~ ^[0-9]+$ ]] || die "HOMELAB_PORT must be a number"

	echo "homelab: preflight on $HOST"
	remote "$PORT" "$LABEL" <<'EOF'
set -eu
PORT=$1 LABEL=$2
[ "$(uname -m)" = arm64 ] || { echo "expected an arm64 Mac, got $(uname -m)"; exit 1; }
launchctl print "gui/$(id -u)" >/dev/null 2>&1 ||
	{ echo "no GUI login session for $(id -un): log in on the Mac mini first"; exit 1; }
pid=$(lsof -nP -t -iTCP:"$PORT" -sTCP:LISTEN 2>/dev/null | head -1 || true)
if [ -n "$pid" ]; then
	ours=$(launchctl print "gui/$(id -u)/$LABEL" 2>/dev/null | awk '$1 == "pid" {print $3}')
	if [ "$pid" != "$ours" ]; then
		echo "port $PORT is held by another process (pid $pid, $(ps -o comm= -p "$pid")); not touching it"
		exit 1
	fi
fi
mkdir -p ~/bankshot/bin ~/bankshot/logs
EOF

	echo "homelab: copying $bin"
	scp -q "$bin" "$HOST:bankshot/bin/bankshot.new"
	scp -q "$HERE/$LABEL.plist" "$HOST:bankshot/$LABEL.plist.in"

	echo "homelab: (re)starting $LABEL on :$PORT"
	remote "$PORT" "$LABEL" "$DEBUG" <<'EOF'
set -eu
PORT=$1 LABEL=$2 DEBUG=$3
cd ~/bankshot
debug=""
[ "$DEBUG" = 1 ] && debug="<string>-debug</string>"
# Fill in the template; the __DEBUG__ line becomes -debug or is dropped.
awk -v home="$HOME" -v port="$PORT" -v debug="$debug" '
	/__DEBUG__/ { if (debug != "") { sub(/__DEBUG__/, debug); print }; next }
	{ gsub(/__HOME__/, home); gsub(/__PORT__/, port); print }
' "$LABEL.plist.in" > "$LABEL.plist"
rm -f "$LABEL.plist.in"
plutil -lint "$LABEL.plist" >/dev/null

domain="gui/$(id -u)"
launchctl bootout "$domain/$LABEL" 2>/dev/null || true  # only our label; absent on first install
chmod 755 bin/bankshot.new
mv -f bin/bankshot.new bin/bankshot
mkdir -p ~/Library/LaunchAgents
cp "$LABEL.plist" ~/Library/LaunchAgents/"$LABEL.plist"

# bootstrap can briefly fail while the old instance is still unloading.
for i in 1 2 3 4 5 6 7 8 9 10; do
	launchctl bootstrap "$domain" ~/Library/LaunchAgents/"$LABEL.plist" 2>/dev/null && break
	[ "$i" = 10 ] && { echo "launchctl bootstrap failed"; exit 1; }
	sleep 1
done
for i in $(seq 1 20); do
	if curl -fs -o /dev/null "http://127.0.0.1:$PORT/" 2>/dev/null; then
		echo "serving on :$PORT (pid $(launchctl print "$domain/$LABEL" | awk '$1 == "pid" {print $3}'))"
		exit 0
	fi
	sleep 0.5
done
echo "the agent did not start serving; last log lines:"
tail -n 20 logs/server.log 2>/dev/null || true
exit 1
EOF
	echo "homelab: join at http://$(ssh -o BatchMode=yes "$HOST" ipconfig getifaddr en1 2>/dev/null || echo '<homelab-LAN-IP>'):$PORT"
}

status() {
	remote "$PORT" "$LABEL" <<'EOF'
set -u
PORT=$1 LABEL=$2
echo "== agent $LABEL"
launchctl print "gui/$(id -u)/$LABEL" 2>/dev/null |
	awk '$1 == "state" || $1 == "pid" || $1 == "runs" || /last exit code/' || echo "not loaded"
echo "== port $PORT"
lsof -nP -iTCP:"$PORT" -sTCP:LISTEN 2>/dev/null | awk 'NR > 1 {print $1, "pid", $2, $9}' || true
echo "== last log lines"
tail -n 8 ~/bankshot/logs/server.log 2>/dev/null || echo "(no log yet)"
echo "== newest run logs"
ls -1t ~/bankshot/logs/*.csv 2>/dev/null | head -5 || echo "(none)"
EOF
}

logs() {
	local n=${1:-40}
	[[ $n =~ ^[0-9]+$ ]] || die "lines must be a number"
	remote "$n" <<'EOF'
tail -n "$1" ~/bankshot/logs/server.log
EOF
}

fetch() {
	mkdir -p logs/homelab
	# Copies only; nothing on the Mac is deleted.
	scp -q "$HOST:bankshot/logs/*.csv" logs/homelab/ || die "no CSVs to fetch yet"
	echo "homelab: copied to logs/homelab/:"
	ls -1t logs/homelab | head -10
}

uninstall() {
	remote "$LABEL" <<'EOF'
set -u
LABEL=$1
launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null && echo "stopped $LABEL" || echo "$LABEL was not loaded"
rm -f ~/Library/LaunchAgents/"$LABEL.plist"
echo "removed ~/Library/LaunchAgents/$LABEL.plist"
echo "kept ~/bankshot (binary and logs); delete it by hand once the logs are saved"
EOF
}

case ${1:-} in
install) install "${2:-}" ;;
status) status ;;
logs) logs "${2:-40}" ;;
fetch) fetch ;;
uninstall) uninstall ;;
*) sed -n '2,8p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac
