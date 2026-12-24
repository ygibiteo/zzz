package settings

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// pageHTML is the whole page: one file, its script and style inline.
//
//go:embed page.html
var pageHTML []byte

// Status is what the page shows besides the settings, read-only.
type Status struct {
	Version    string   `json:"version"`
	Connection string   `json:"connection"` // the connection's status in words
	Online     bool     `json:"online"`
	ConnectURL string   `json:"connectUrl"` // the exact URL zzz connects to
	Insecure   bool     `json:"insecure"`   // ws:// leaving the local network: the password travels unencrypted
	GameFound  bool     `json:"gameFound"`  // the game is running and not minimized
	Layout     string   `json:"layout"`     // the display mode read, or "" while unknown
	Weapons    []string `json:"weapons"`    // "A: Nameless Sword (in hand)"
	UIDRead    string   `json:"uidRead"`    // masked, or ""
	UIDSource  string   `json:"uidSource"`  // "typed in" or "read from the screen"
	Notes      []string `json:"notes"`      // the chip's warnings
}

// View is the page's data. Settings goes with an empty Password; PasswordSet tells the page whether one is stored,
// since the page never gets the password itself.
type View struct {
	Settings    Settings `json:"settings"`
	PasswordSet bool     `json:"passwordSet"`
	Status      Status   `json:"status"`
}

// Form is what the page saves. Password nil keeps the current one; "" removes it.
type Form struct {
	Settings Settings `json:"settings"`
	Password *string  `json:"password"`
}

// Hooks connect the page to the app. They are called from the page's HTTP goroutines, possibly at the same time, so
// they must be safe for concurrent use.
type Hooks struct {
	View   func() View
	Save   func(Form) error        // checks the form; its error is shown on the page as is
	Action func(name string) error // "reset-positions", "snapshot", "open-folder"
}

// Page is the local settings page: 127.0.0.1 only, with a per-run token.
type Page struct {
	URL   string // what zzz opens in the browser: the address with the token in its query, where the script reads it
	token string
	port  string
	srv   *http.Server
}

// Serve starts the page on a free port of 127.0.0.1.
func Serve(h Hooks) (*Page, error) {
	// Loopback only, so nothing else on the network can reach the page; the port is the system's pick.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	// A random 128-bit token per run. crypto/rand.Read never fails: it stops the program instead.
	b := make([]byte, 16)
	rand.Read(b)
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	p := &Page{token: hex.EncodeToString(b), port: port}
	p.URL = fmt.Sprintf("http://127.0.0.1:%s/?t=%s", port, p.token)
	mux := http.NewServeMux()
	// The page itself needs no token: it holds no data, and fetches everything through the API.
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// Only the page's own inline script and style run, and anything else it loads or fetches must come from zzz.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'")
		w.Write(pageHTML)
	})
	mux.HandleFunc("GET /api/view", func(w http.ResponseWriter, r *http.Request) {
		v := h.View()
		// The stored password is encrypted, but it still never leaves zzz.
		v.Settings.Password = ""
		writeJSON(w, v)
	})
	mux.HandleFunc("POST /api/save", func(w http.ResponseWriter, r *http.Request) {
		var f Form
		// The form is well under 64 KB; the limit keeps a bad request from making zzz read without end.
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&f); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		// 422 with the problem in words: the page shows the answer's text.
		if err := h.Save(f); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/action/{name}", func(w http.ResponseWriter, r *http.Request) {
		if err := h.Action(r.PathValue("name")); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	// A client that never finishes its headers can't hold a connection open.
	p.srv = &http.Server{Handler: p.guard(mux), ReadHeaderTimeout: 5 * time.Second}
	go p.srv.Serve(ln)
	return p, nil
}

// guard refuses requests that don't come from the page zzz opened: the Host must be this address (a site can't
// reach it through DNS rebinding), and API calls must carry the token in a header (a site can make the browser send
// a request to 127.0.0.1, but can't add that header or read the answer).
func (p *Page) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "127.0.0.1:"+p.port && r.Host != "localhost:"+p.port {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		// Constant-time, so the answer's timing doesn't tell how much of a guess was right.
		if strings.HasPrefix(r.URL.Path, "/api/") &&
			subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Zzz-Token")), []byte(p.token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		// The browser keeps no copy of the page or its answers (settings, the masked UID).
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// Close stops the page.
func (p *Page) Close() error { return p.srv.Close() }

// writeJSON answers with v as JSON. A write error means the browser has gone, so it is dropped.
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// MaskUID shows a UID's first and last two digits only: the page can be on a shared screen.
func MaskUID(uid string) string {
	// Anything shorter would show most of itself, so it shows nothing. UIDs have 8 to 12 digits.
	if len(uid) < 6 {
		return ""
	}
	return uid[:2] + strings.Repeat("•", len(uid)-4) + uid[len(uid)-2:]
}
