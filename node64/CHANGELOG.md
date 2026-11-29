# Changelog

## 1.7.14.3

- Der Proxy bettet die Stylesheets ins HTML ein. Die Seite kommt damit samt
  Farben und Aufbau in einem Stück an; kein Umspringen mehr beim Seitenwechsel.
- Fester Ingress-Port 8099 und wieder ein Watchdog auf
  `http://[HOST]:8099/api/health`, der Proxy und Node64 zusammen prüft.
- Sauberes Beenden: das Startskript beendet beide Prozesse und meldet 0 zurück;
  vorher stand beim Stoppen ein Fehler im Protokoll.

## 1.7.14.2

- Kein weißes Aufblitzen mehr beim Seitenwechsel: der Ingress-Proxy setzt die
  Hintergrundfarbe direkt am `html`-Element (dunkel `#0d1014`, hell `#f5f6f8`),
  bevor Node64s Stylesheet geladen ist. Node64 selbst setzt die Farbe nur auf
  `body` und erst über `design-new.css`.

## 1.7.14.1

- Oberfläche im Ingress: „Open Web UI" öffnet Node64 innerhalb von Home
  Assistant, auch über die Cloud, ohne offenen Port. Dafür läuft ein kleiner
  Proxy im Add-on, der das Pfadpräfix vor Node64s absolute Links setzt.
- Eintrag in der Seitenleiste über `panel_icon: mdi:server-network` und
  `panel_title: Node64` (im Add-on einschalten).
- Kein Watchdog mehr: er zeigte fest auf 8080 und hätte das Add-on bei
  ausgeschaltetem direktem Zugriff in eine Neustartschleife geschickt.
- Versionsschema ab hier mit Punkt (`1.7.14.1`), nicht mehr mit Bindestrich:
  der Supervisor liest `1.7.14-2` als Vorabvariante und damit als älter als
  `1.7.14`, das Update wurde deshalb nicht angeboten.

## 1.7.14-1

- Neue Optionen `http_port` (Standard 8080) und `https_port` (Standard 0 = aus).
  Sie setzen `NODE64_HTTP_PORT` und `NODE64_HTTPS_PORT` beim Start.
- Texte zu den Optionen im Konfigurationsformular (`translations/de.yaml`,
  `en.yaml`): dort steht auch, dass alle übrigen Ports in den Modulen
  eingestellt werden und nur offen sind, solange das Modul läuft.
- Hinweis im Log, wenn der Web-Port nicht 8080 ist: „Öffnen“ und Watchdog des
  Add-ons bleiben auf 8080.
- Neue Option `direct_access` (Standard aus): die Oberfläche lauscht dann nur
  im Container und ist nur über Home Assistant erreichbar. Eingeschaltet ist
  sie zusätzlich im LAN unter Port 8080 offen. Die Ports der Module bleiben
  unverändert.

## 1.7.14

- Node64 auf 1.7.14 (enthält 1.7.11 bis 1.7.14): PROXY64 mit Semikolon in der Abfrage,
  IPAM64-Sortierung, Healthchecks ohne stündliche Vollast beim Verdichten, DNS64 mit
  Wildcard-Zertifikat, Monitor64-Anlaufzeit und letzte Werte bei nicht erreichbarem Host.
- Neu ab 1.7.11: Der Web-Port spricht auch HTTPS und leitet Seitenaufrufe standardmäßig
  von `http://` auf `https://` um (selbstsigniertes Zertifikat, Browser-Warnung). Abschalten
  unter *Einstellungen → Allgemein → Erreichbarkeit* („HTTP auf HTTPS umleiten“). API,
  Healthcheck und Watchdog sind nicht betroffen.
- Web- und HTTPS-Port sind jetzt in der Oberfläche einstellbar und gelten vor
  `NODE64_HTTP_PORT`; das Add-on rechnet weiter mit 8080 in `webui` und Watchdog.

## 1.7.10

- Erste Fassung: Node64 1.7.10 als Home-Assistant-App, Host-Netz, Daten unter `/data`.
