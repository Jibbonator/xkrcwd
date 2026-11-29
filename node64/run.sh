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

# Ingress-Port: mit "ingress_port: 0" vergibt der Supervisor im Host-Netz einen
# freien Port und nennt ihn unter /addons/self/info.
INGRESS_PORT=""
if [ -n "${SUPERVISOR_TOKEN:-}" ]; then
	info=$(wget -qO- --timeout=5 \
		--header="Authorization: Bearer ${SUPERVISOR_TOKEN}" \
		http://supervisor/addons/self/info 2>/dev/null || true)
	INGRESS_PORT=$(printf '%s' "$info" | jq -r '.data.ingress_port // empty' 2>/dev/null || true)
fi
if [ -z "$INGRESS_PORT" ] || [ "$INGRESS_PORT" = "0" ]; then
	INGRESS_PORT=8099
	echo "Ingress-Port vom Supervisor nicht ermittelt, nehme ${INGRESS_PORT}."
fi

mkdir -p "$NODE64_DATA_DIR"
chown 65532:65532 "$NODE64_DATA_DIR"

# Selbst-Update bleibt aus (Standard von Node64): das Image gehoert dem Supervisor.
su-exec 65532:65532 /usr/local/bin/node64 &
NODE_PID=$!

/usr/local/bin/ingress --listen "0.0.0.0:${INGRESS_PORT}" \
	--upstream "127.0.0.1:${HTTP_PORT}" &
INGRESS_PID=$!

trap 'kill -TERM "$NODE_PID" "$INGRESS_PID" 2>/dev/null || true' TERM INT

# Stirbt Node64, endet auch das Add-on (der Supervisor startet es neu).
wait "$NODE_PID"
