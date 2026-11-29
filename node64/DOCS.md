# Node64

Node64 als Home-Assistant-App: Healthchecks und Statusseiten, DNS64 (Filter-DNS
mit DHCP), PROXY64/CDN64 (Reverse Proxy), DynDNS, Monitor64, IPAM64, Zertifikate
und Honeypot64. Ein Go-Binary, SQLite, eingebettete Weboberfläche – alles unter
`/data`.

## Netzwerk

Die App läuft im Host-Netz (`host_network`), weil die Module feste Ports binden:

| Port | Modul | Einstellbar |
| --- | --- | --- |
| 8080/tcp | Oberfläche, HTTP und HTTPS | Add-on-Konfiguration (`http_port`) oder *Einstellungen → Allgemein → Erreichbarkeit* |
| 8443/tcp | zusätzlicher HTTPS-Port | Add-on-Konfiguration (`https_port`, Standard 0 = aus) |
| 53/udp, 53/tcp | DNS64 | DNS64 → Einstellungen (`dns64.port`) |
| 853/tcp, 853/udp | DNS64 (DoT, DoQ) | DNS64 → Einstellungen (`dns64.dot_port`) |
| 80/tcp | gemeinsamer Eingang: PROXY64, Let's Encrypt (HTTP-01) | Einstellungen → Ports (`edge.http_port`) |
| 443/tcp, 443/udp | gemeinsamer Eingang: PROXY64, DoH, HTTP/3 | Einstellungen → Ports (`edge.https_port`) |
| 6466/tcp | Monitor64-Lauscher für Agenten im Push-Betrieb | Monitor64 (`monitor64.push_port`) |
| 162/udp | Monitor64 SNMP-Traps | Monitor64, Traps-Einstellung |
| 67/udp | DHCP in DNS64 | nicht einstellbar |

**Direkter Zugriff.** Die Option `direct_access` (Standard aus) entscheidet, ob
die Oberfläche zusätzlich im LAN unter `http://<host>:8080` erreichbar ist.
Ausgeschaltet lauscht sie nur im Container und ist ausschließlich über Home
Assistant erreichbar; „Öffnen" bleibt dann auf 8080 und läuft ins Leere. Die
Module sind nicht betroffen: DNS64, PROXY64 und DoT/DoQ binden ihre Ports
unabhängig davon.

**Ingress-Port 8099 und Watchdog.** Der Proxy lauscht fest auf 8099 (im
Host-Netz, muss auf dem Host frei sein) und nimmt nur Verbindungen aus dem
Supervisor-Netz an. Der Watchdog prüft `http://[HOST]:8099/api/health`; der
Proxy reicht das an Node64 weiter, geprüft werden also Proxy und Node64
zusammen.

**Nur 8080 und 8443 stehen in der Add-on-Konfiguration.** Alle übrigen Ports
gehören den Modulen, sind nur offen, solange das Modul läuft, und werden in der
Oberfläche geändert. 80/443 öffnet der gemeinsame Eingang erst, wenn PROXY64
oder Let's Encrypt sie brauchen; ohne diese Module bleiben sie zu. Alle Ports
müssen auf dem HAOS-Host frei sein.

Nach dem Start die Oberfläche unter `http://<haos-host>:8080` öffnen; der
Assistent legt das Admin-Konto an. Seit Node64 1.7.11 leitet sie Seitenaufrufe
auf HTTPS mit selbstsigniertem Zertifikat um – abschaltbar unter
*Einstellungen → Allgemein → Erreichbarkeit* („HTTP auf HTTPS umleiten“).

Wird `http_port` geändert, bleiben „Öffnen“ und der Watchdog des Add-ons auf
8080 stehen: die Oberfläche dann von Hand unter `http://<host>:<port>` aufrufen.
Ist 8080 belegt, startet Node64 nicht, sondern läuft in eine Neustartschleife –
im Add-on-Log steht „listen … address already in use“.

## In Home Assistant

Die Oberfläche läuft im Ingress: „Open Web UI" öffnet sie innerhalb von Home
Assistant, auch über die Cloud, ohne dass ein Port des Add-ons nach außen offen
sein muss. Ein kleiner Proxy davor setzt das Pfadpräfix, das Home Assistant
vorgibt, vor Node64s absolute Links; erlaubt sind nur Verbindungen aus dem
Supervisor-Netz.

- **Anmeldung:** die normale Node64-Anmeldung im Fenster — nicht die
  HA-Anmeldung. Home Assistant entscheidet nur, wer das Panel sehen darf.
- **Seitenleiste:** unter dem Add-on „In Seitenleiste anzeigen" einschalten,
  dann steht Node64 mit dem Symbol `mdi:server-network` links in der Leiste.
- **Direkter Zugriff:** die Option `direct_access` (Standard aus) entscheidet, ob
  die Oberfläche zusätzlich im LAN unter `http://<host>:8080` offen ist. Ist sie
  aus, lauscht Node64 nur auf Loopback und ist allein über Home Assistant
  erreichbar.
- **Watchdog:** prüft `http://[HOST]:8099/api/health`, also den Proxy, der an
  Node64 weiterreicht. Port 8099 ist fest, weil ein vom Supervisor vergebener
  Port in der config.yaml nicht eintragbar wäre.
- **Flackern:** Node64 setzt seinen Hintergrund erst über `design-new.css`, der
  Browser malt bis dahin seine eigene Fläche. Der Proxy bettet die
  Stylesheets deshalb direkt ins HTML ein, damit die Seite beim ersten
  Zeichnen schon fertig aussieht.

## Updates

Node64 bringt ein Selbst-Update mit; im Container ist es **aus** (Standard).
Bitte aus lassen – das Image gehört dem Supervisor, die Version kommt über das
Add-on-Update. Ein Selbst-Update im Container würde die Version im Image
überschreiben und beim nächsten Neustart verworfen.

## Daten und Sicherung

Alles liegt unter `/data` (Datenbank, Schlüssel, Zertifikate, Backups). Das
Verzeichnis ist in HA-Snapshots enthalten. Zum Umzug von einer bestehenden Node:
unter *Einstellungen → Daten & Sicherung* ein `.n64backup` ziehen und in der App
über dieselbe Seite wieder einspielen.

## Rechte

`NET_RAW` wird für ICMP-Checks gebraucht. Weitere Rechte werden nicht verlangt;
das Docker-Modul (Docker-Socket) ist in der App nicht verfügbar.
