// Kommando node64-ingress: kleiner Proxy fuer Home-Assistant-Ingress.
//
// Home Assistant zeigt ein Add-on im Ingress unter /api/hassio_ingress/<token>/
// und reicht die Anfragen an den Ingress-Port des Containers weiter. Node64
// baut seine Seiten aber mit absoluten Pfaden ("/settings", "/static/..."),
// die im iframe auf Home Assistant zeigen. Dieser Proxy setzt das Praefix
// davor, nimmt die Frame-Sperre heraus und reicht alles andere unveraendert
// durch.
//
// Das Praefix kommt pro Anfrage im Kopf X-Ingress-Path; fehlt er (lokaler
// Test), gilt --prefix.
package main

import (
	"bytes"
	"context"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"time"
	"strings"
)

// maxBody: groessere Antworten gehen unveraendert durch (Downloads, Zertifikate,
// Backups); die Oberflaeche selbst bleibt weit darunter.
const maxBody = 16 << 20

type prefixKey struct{}

func main() {
	listen := flag.String("listen", env("INGRESS_LISTEN", "127.0.0.1:8099"), "Adresse:Port, auf der gelauscht wird")
	upstream := flag.String("upstream", env("INGRESS_UPSTREAM", "127.0.0.1:8080"), "Adresse:Port von Node64")
	prefix := flag.String("prefix", env("INGRESS_PREFIX", ""), "Praefix, wenn X-Ingress-Path fehlt (lokaler Test)")
	allow := flag.String("allow", env("INGRESS_ALLOW", "127.0.0.1,::1,172.30.32.2"), "erlaubte Quell-IPs, Komma getrennt")
	flag.Parse()

	u, err := url.Parse("http://" + *upstream)
	if err != nil {
		log.Fatalf("upstream %q: %v", *upstream, err)
	}
	allowed := allowSet(*allow)

	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.FlushInterval = -1 // Streams sofort weitergeben
	proxy.ModifyResponse = func(res *http.Response) error {
		p, _ := res.Request.Context().Value(prefixKey{}).(string)
		rewriteHeaders(res, p)
		return rewriteBody(res, p)
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("upstream: %v", err)
		http.Error(w, "Node64 nicht erreichbar", http.StatusBadGateway)
	}

	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowedIP(r.RemoteAddr, allowed) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		start := time.Now()
		orig := r.URL.Path
		lw := &logWriter{ResponseWriter: w}
		defer func() {
			status := lw.status
			if status == 0 {
				status = http.StatusOK
			}
			log.Printf("%s %s %d %dB %s", r.Method, orig, status, lw.n, time.Since(start).Round(time.Millisecond))
		}()
		w = lw
		p := strings.TrimSpace(r.Header.Get("X-Ingress-Path"))
		if p == "" {
			p = *prefix
		}
		if p != "" && !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		p = strings.TrimSuffix(p, "/")
		// Der Supervisor schickt den Pfad ohne Praefix; kommt er doch mit
		// (lokaler Test im Browser), wird er hier abgeschnitten.
		if p != "" && (r.URL.Path == p || strings.HasPrefix(r.URL.Path, p+"/")) {
			r.URL.Path = strings.TrimPrefix(r.URL.Path, p)
			if r.URL.Path == "" {
				r.URL.Path = "/"
			}
			r.URL.RawPath = ""
		}
		r = r.WithContext(context.WithValue(r.Context(), prefixKey{}, p))
		r.Header.Del("Accept-Encoding") // unkomprimiert, sonst laesst sich nichts umschreiben
		proxy.ServeHTTP(w, r)
	})

	log.Printf("ingress-proxy: %s -> %s, praefix %q, erlaubt %s", *listen, *upstream, *prefix, *allow)
	srv := &http.Server{Addr: *listen, Handler: h}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

// logWriter merkt sich Status und Groesse fuer die Zugriffszeile. Unwrap gibt
// den echten ResponseWriter heraus, damit Flush (SSE) und Hijack (WebSocket)
// weiter funktionieren.
type logWriter struct {
	http.ResponseWriter
	status int
	n      int64
}

func (w *logWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *logWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.n += int64(n)
	return n, err
}

func (w *logWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func allowSet(s string) []net.IP {
	var out []net.IP
	for _, part := range strings.Split(s, ",") {
		if ip := net.ParseIP(strings.TrimSpace(part)); ip != nil {
			out = append(out, ip)
		}
	}
	return out
}

func allowedIP(remote string, allow []net.IP) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, a := range allow {
		if a.Equal(ip) {
			return true
		}
	}
	return false
}

// rewriteHeaders: Weiterleitungen und Cookies auf das Praefix umbiegen, die
// Frame-Sperre der Oberflaeche entfernen (im Ingress steckt sie in einem iframe
// von Home Assistant).
func rewriteHeaders(res *http.Response, p string) {
	res.Header.Del("X-Frame-Options")
	if csp := res.Header.Get("Content-Security-Policy"); csp != "" {
		csp = strings.ReplaceAll(csp, "frame-ancestors 'none'", "frame-ancestors 'self'")
		res.Header.Set("Content-Security-Policy", csp)
	}
	if p == "" {
		return
	}
	if loc := res.Header.Get("Location"); loc != "" {
		res.Header.Set("Location", prefixPath(loc, p))
	}
	if cs := res.Header.Values("Set-Cookie"); len(cs) > 0 {
		res.Header.Del("Set-Cookie")
		for _, c := range cs {
			res.Header.Add("Set-Cookie", rewriteCookiePath(c, p))
		}
	}
}

// prefixPath haengt das Praefix an einen absoluten Pfad; alles andere
// (http://, https://, //host) bleibt, wie es ist.
func prefixPath(loc, p string) string {
	if !strings.HasPrefix(loc, "/") || strings.HasPrefix(loc, "//") {
		return loc
	}
	return p + loc
}

func rewriteCookiePath(c, p string) string {
	parts := strings.Split(c, ";")
	for i, part := range parts {
		t := strings.TrimSpace(part)
		if strings.HasPrefix(strings.ToLower(t), "path=") {
			if strings.TrimSpace(t[len("path="):]) == "/" {
				if !strings.HasSuffix(p, "/") {
					p += "/"
				}
				parts[i] = " Path=" + p
			}
			return strings.Join(parts, ";")
		}
	}
	return c // ohne Path-Angabe gilt der Anfragepfad - nichts zu tun
}

// rewriteBody schreibt nur Textantworten um (HTML, CSS, JavaScript, Text).
// Bilder, Zertifikate, Backups und alles andere gehen unveraendert durch.
func rewriteBody(res *http.Response, p string) error {
	if p == "" || res.Body == nil || res.StatusCode == http.StatusNotModified {
		return nil
	}
	ct := strings.ToLower(res.Header.Get("Content-Type"))
	if !(strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "text/css") ||
		strings.HasPrefix(ct, "text/plain") || strings.Contains(ct, "javascript")) {
		return nil
	}
	if res.ContentLength > maxBody {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return err
	}
	res.Body.Close()
	out := body
	if int64(len(body)) <= maxBody {
		out = rewriteText(body, p)
		if strings.HasPrefix(ct, "text/html") {
			out = []byte(injectBackdrop(string(out)))
		}
	}
	res.Body = io.NopCloser(bytes.NewReader(out))
	res.ContentLength = int64(len(out))
	res.Header.Set("Content-Length", strconv.Itoa(len(out)))
	return nil
}

// backdrop: Node64 setzt seinen Hintergrund nur auf body und nur in
// design-new.css. Bis diese Datei geladen und angewandt ist, malt der Browser
// die Standardflaeche - bei jedem vollen Seitenaufruf ein weisses Aufblitzen.
// Die Regel direkt hinter <html> setzt die Farbe schon vor dem ersten Zeichnen.
// Werte aus design-new.css: hell #f5f6f8, dunkel #0d1014.
const backdrop = `<style id="n64-ingress-backdrop">` +
	`html{background-color:#f5f6f8;color-scheme:light}` +
	`@media (prefers-color-scheme:dark){html:not([data-bs-theme="light"]){background-color:#0d1014;color-scheme:dark}}` +
	`[data-bs-theme="dark"]{background-color:#0d1014;color-scheme:dark}` +
	`[data-bs-theme="light"]{background-color:#f5f6f8;color-scheme:light}` +
	`</style>`

// injectBackdrop haengt die Regel direkt hinter das oeffnende html-Tag.
func injectBackdrop(s string) string {
	if strings.Contains(s, "n64-ingress-backdrop") {
		return s
	}
	lower := strings.ToLower(s)
	i := strings.Index(lower, "<html")
	if i < 0 {
		return s
	}
	j := strings.IndexByte(lower[i:], '>')
	if j < 0 {
		return s
	}
	end := i + j + 1
	return s[:end] + backdrop + s[end:]
}

// rewriteText setzt das Praefix vor absolute Pfade in Anfuehrungszeichen
// ("/api/...", '/static/...', `/settings/...`) und in CSS url(/...).
//
// Bewusst nicht generell nach "/" gesucht: ein Schraegstrich hinter einem
// Anfuehrungszeichen ist nur dann ein Pfad, wenn ein Buchstabe, eine Ziffer,
// "_" oder "-" folgt. Damit bleiben Regex-Literale wie /(\d+)/ und Textinhalte
// in Ruhe. Protokollrelative Adressen (//host) werden uebersprungen, und ein
// bereits gesetztes Praefix wird nicht verdoppelt.
func rewriteText(in []byte, p string) []byte {
	if p == "" {
		return in
	}
	s := string(in)
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '"' && c != '\'' && c != '`' {
			b.WriteByte(c)
			continue
		}
		if i+2 >= len(s) || s[i+1] != '/' || !isPathStart(s[i+2]) {
			b.WriteByte(c)
			continue
		}
		if strings.HasPrefix(s[i+1:], p+"/") { // schon umgeschrieben
			b.WriteByte(c)
			continue
		}
		b.WriteByte(c)
		b.WriteString(p)
	}
	out := b.String()
	// Nur die Wurzel ("/") in Attributen; ein einzelnes "/" als Zeichenkette im
	// JavaScript (split("/")) bleibt sonst nicht unterscheidbar und unangetastet.
	out = strings.ReplaceAll(out, `href="/"`, `href="`+p+`/"`)
	out = strings.ReplaceAll(out, `href='/'`, `href='`+p+`/'`)
	out = strings.ReplaceAll(out, `action="/"`, `action="`+p+`/"`)
	out = strings.ReplaceAll(out, `action='/'`, `action='`+p+`/'`)
	out = strings.ReplaceAll(out, `src="/"`, `src="`+p+`/"`)
	out = strings.ReplaceAll(out, `src='/'`, `src='`+p+`/'`)
	// CSS: url(/bild.png)
	out = strings.ReplaceAll(out, "url(/", "url("+p+"/")
	return []byte(out)
}

func isPathStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}
