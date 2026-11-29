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
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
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
	css := newCSSStore(*upstream)
	proxy.ModifyResponse = func(res *http.Response) error {
		p, _ := res.Request.Context().Value(prefixKey{}).(string)
		rewriteHeaders(res, p)
		return rewriteBody(res, p, css)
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
func rewriteBody(res *http.Response, p string, css *cssStore) error {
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
		isHTML := strings.HasPrefix(ct, "text/html")
		s := string(body)
		if isHTML {
			s = inlineCSS(s, css) // vor dem Umschreiben, die href sind dort noch absolut
		}
		out = rewriteText([]byte(s), p)
		if isHTML {
			out = []byte(injectBackdrop(string(out)))
		}
	}
	res.Body = io.NopCloser(bytes.NewReader(out))
	res.ContentLength = int64(len(out))
	res.Header.Set("Content-Length", strconv.Itoa(len(out)))
	return nil
}

// cssStore haelt die Stylesheets, die ins HTML eingebettet werden. Sie werden
// einmal bei Node64 abgerufen und danach aus dem Speicher bedient; die Dateien
// tragen eine Version in der Abfrage (?v=1.7.14) und aendern sich zwischen
// Releases nicht.
type cssStore struct {
	base  string
	mu    sync.Mutex
	files map[string][]byte
}

func newCSSStore(upstream string) *cssStore {
	return &cssStore{base: "http://" + upstream, files: map[string][]byte{}}
}

func (c *cssStore) get(href string) ([]byte, bool) {
	path := href
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	c.mu.Lock()
	b, ok := c.files[path]
	c.mu.Unlock()
	if ok {
		return b, true
	}
	cl := &http.Client{Timeout: 5 * time.Second}
	res, err := cl.Get(c.base + path)
	if err != nil {
		log.Printf("css %s: %v", path, err)
		return nil, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		log.Printf("css %s: status %d", path, res.StatusCode)
		return nil, false
	}
	b, err = io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return nil, false
	}
	b = absolutizeCSS(b, path)
	c.mu.Lock()
	c.files[path] = b
	c.mu.Unlock()
	return b, true
}

var (
	linkTagRe = regexp.MustCompile(`<link[^>]*>`)
	hrefAttr  = regexp.MustCompile(`href="([^"]*)"`)
	cssURLRe  = regexp.MustCompile(`url\(\s*(['"]?)([^'")]+)(['"]?)\s*\)`)
)

// inlineCSS ersetzt die Stylesheet-Verweise durch den Dateiinhalt. Damit kommt
// die Seite samt Farben und Aufbau in einem Stueck an, und der Browser zeichnet
// beim ersten Mal schon richtig.
func inlineCSS(html string, c *cssStore) string {
	return linkTagRe.ReplaceAllStringFunc(html, func(tag string) string {
		if !strings.Contains(tag, `rel="stylesheet"`) {
			return tag
		}
		m := hrefAttr.FindStringSubmatch(tag)
		if m == nil || !strings.HasPrefix(m[1], "/static/css/") {
			return tag
		}
		b, ok := c.get(m[1])
		if !ok {
			return tag
		}
		return `<style data-css="` + m[1] + `">` + string(b) + `</style>`
	})
}

// absolutizeCSS loest relative url(...) gegen den Ordner der CSS-Datei auf.
// Eingebettet wuerde der Browser sie sonst gegen die Seite aufloesen.
func absolutizeCSS(in []byte, path string) []byte {
	dir := path[:strings.LastIndexByte(path, '/')+1]
	return cssURLRe.ReplaceAllFunc(in, func(m []byte) []byte {
		sub := cssURLRe.FindSubmatch(m)
		if sub == nil {
			return m
		}
		v := string(sub[2])
		for _, skip := range []string{"/", "data:", "http:", "https:", "#"} {
			if strings.HasPrefix(v, skip) {
				return m
			}
		}
		return []byte("url(" + string(sub[1]) + dir + v + string(sub[3]) + ")")
	})
}

// backdrop: Node64 setzt seinen Hintergrund nur auf body und nur in
// design-new.css. Bis diese Datei geladen und angewandt ist, malt der Browser
// die Standardflaeche - bei jedem vollen Seitenaufruf ein Aufblitzen. Die Regel
// direkt hinter <html> macht die Flaeche durchsichtig: im Ingress scheint damit
// Home Assitants Hintergrund durch, und es gibt keine Kante zwischen zwei Tönen.
const backdrop = `<style id="n64-ingress-backdrop">` +
	`html{background-color:transparent;color-scheme:light}` +
	`@media (prefers-color-scheme:dark){html:not([data-bs-theme="light"]){color-scheme:dark}}` +
	`[data-bs-theme="dark"]{color-scheme:dark}` +
	`[data-bs-theme="light"]{color-scheme:light}` +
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
