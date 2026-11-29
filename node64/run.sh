#!/bin/sh
# Startet Node64 und den Ingress-Proxy.
#
# Node64 laeuft als Benutzer 65532; der Supervisor legt /data als root an,
# deshalb uebergibt dieses Skript das Verzeichnis und wechselt dann den Benutzer.
# Der Proxy setzt das Pfadpraefix von Home Assistant vor Node64s absolute Links
# (siehe ingress/main.go).
set -eu

OPTS=/data/options.json

opt() { # opt <jq-ausdruck> <standard>
	if [ -r "$OPTS" ]; then
		v=$(jq -r "$1 // empty" "$OPTS" 2>/dev/null || true)
		[ -n "$v" ] && { printf '%s' "$v"; return; }
	fi
	printf '%s' "$2"
}

LOG_LEVEL=$(opt '.log_level' 'info')
ADMIN_USER=$(opt '.admin_user' '')
ADMIN_PASSWORD=$(opt '.admin_password' '')
HTTP_PORT=$(opt '.http_port' '8080')
HTTPS_PORT=$(opt '.https_port' '0')
DIRECT_ACCESS=$(opt '.direct_access' 'false')

export NODE64_LOG_LEVEL="$LOG_LEVEL"
[ -n "$ADMIN_USER" ] && export NODE64_ADMIN_USER="$ADMIN_USER"
[ -n "$ADMIN_PASSWORD" ] && export NODE64_ADMIN_PASSWORD="$ADMIN_PASSWORD"
export NODE64_HTTP_PORT="$HTTP_PORT"
export NODE64_HTTPS_PORT="$HTTPS_PORT"

# Ohne direkten Zugriff lauscht die Oberfläche nur auf Loopback; dann ist sie
# ausschließlich über den Ingress-Proxy und damit über Home Assistant erreichbar.
# Die Module (DNS64, PROXY64, DoT/DoQ) sind davon nicht betroffen.
if [ "$DIRECT_ACCESS" = "false" ]; then
	export NODE64_BIND_ADDR=127.0.0.1
	echo "Direkter Zugriff aus: Oberfläche nur über Home Assistant (Ingress)."
fi

# Fester Ingress-Port: er steht so in der config.yaml (ingress_port) und im
# Watchdog; ein vom Supervisor vergebener Port waere dort nicht eintragbar.
INGRESS_PORT="${INGRESS_PORT:-8099}"

mkdir -p "$NODE64_DATA_DIR"
chown 65532:65532 "$NODE64_DATA_DIR"

# Selbst-Update bleibt aus (Standard von Node64): das Image gehoert dem Supervisor.
su-exec 65532:65532 /usr/local/bin/node64 &
NODE_PID=$!

/usr/local/bin/ingress --listen "0.0.0.0:${INGRESS_PORT}" \
	--upstream "127.0.0.1:${HTTP_PORT}" &
INGRESS_PID=$!

# Stopp: beide Prozesse beenden, auf sie warten und mit 0 zurueckmelden. Sonst
# endet das Skript mit dem Signal-Rueckgabewert (143) und der Supervisor
# protokolliert den Stopp als Fehler.
stop() {
	kill -TERM "$NODE_PID" "$INGRESS_PID" 2>/dev/null || true
	wait "$NODE_PID" 2>/dev/null || true
	wait "$INGRESS_PID" 2>/dev/null || true
	exit 0
}
trap stop TERM INT

# Beide Prozesse bewachen: stirbt einer, endet das Add-on (der Supervisor
# startet es neu). Stirbt Node64, wird sein Status uebernommen.
while :; do
	if ! kill -0 "$NODE_PID" 2>/dev/null; then
		wait "$NODE_PID" 2>/dev/null
		STATUS=$?
		echo "Node64 beendet mit Status ${STATUS}."
		kill -TERM "$INGRESS_PID" 2>/dev/null || true
		[ "$STATUS" -eq 0 ] && exit 0
		exit "$STATUS"
	fi
	if ! kill -0 "$INGRESS_PID" 2>/dev/null; then
		echo "Ingress-Proxy beendet - Add-on endet mit Fehler (Port ${INGRESS_PORT} belegt?)."
		kill -TERM "$NODE_PID" 2>/dev/null || true
		wait "$NODE_PID" 2>/dev/null || true
		exit 1
	fi
	sleep 2
done
