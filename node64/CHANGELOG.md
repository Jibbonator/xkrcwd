# Changelog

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
