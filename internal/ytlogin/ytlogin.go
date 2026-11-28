// Package ytlogin signs in to YouTube Music through a browser window, the
// way any app's "sign in with Google" does: a Chromium-family browser opens
// with a profile of its own, you sign in as usual (passwords, 2-step and all),
// and the session is read over the browser's debugging port. No cookies are
// copied out of your everyday browser, and that profile isn't used for
// anything else, so YouTube has no reason to end its session.
package ytlogin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// Browser is an installed Chromium-family browser.
type Browser struct {
	Name string // as the user calls it: vivaldi, chrome…
	Path string
}

// candidates are the browsers that can be driven, in the order tried.
var candidates = []struct {
	name  string
	paths []string
}{
	{"vivaldi", []string{"/snap/bin/vivaldi.vivaldi-stable", "vivaldi", "vivaldi-stable"}},
	{"chrome", []string{"google-chrome", "google-chrome-stable"}},
	{"chromium", []string{"chromium", "chromium-browser", "/snap/bin/chromium"}},
	{"brave", []string{"brave-browser", "brave", "/snap/bin/brave"}},
	{"edge", []string{"microsoft-edge", "microsoft-edge-stable"}},
	{"opera", []string{"opera"}},
}

// Find returns the browser called name, or the first installed one when
// name is "".
func Find(name string) (Browser, error) {
	if name == "chrome" || name == "google-chrome" {
		name = "chrome"
	}
	for _, c := range candidates {
		if name != "" && c.name != name {
			continue
		}
		for _, p := range c.paths {
			if path, err := exec.LookPath(p); err == nil {
				return Browser{Name: c.name, Path: path}, nil
			}
		}
	}
	if name != "" {
		return Browser{}, fmt.Errorf("%s isn't installed (or isn't one this can open: vivaldi, chrome, chromium, brave, edge, opera)", name)
	}
	return Browser{}, errors.New("no Chromium-based browser found: install vivaldi, chrome, chromium or brave")
}

// ProfileDir is where the browser keeps the login's profile: inside the
// browser's own folder for a Snap (which can't write elsewhere).
func ProfileDir(b Browser, configDir string) string {
	if strings.HasPrefix(b.Path, "/snap/bin/") {
		snap := strings.SplitN(filepath.Base(b.Path), ".", 2)[0]
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, "snap", snap, "common", "music-tui-profile")
		}
	}
	return filepath.Join(configDir, "profile")
}

// Cookie is one browser cookie.
type Cookie struct {
	Name, Value, Domain, Path string
	Expires                   float64
	Secure, HTTPOnly          bool
}

// Session opens the browser on the profile and returns the YouTube cookies
// once it's signed in. visible shows the window, at Google's sign-in page,
// and waits for you; otherwise the browser runs hidden and just renews the
// session of the profile (failing if it has ended).
func Session(ctx context.Context, b Browser, profile string, visible bool, status func(string)) ([]Cookie, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	url := "https://music.youtube.com"
	args := []string{"--user-data-dir=" + profile, fmt.Sprintf("--remote-debugging-port=%d", port),
		"--no-first-run", "--no-default-browser-check", "--disable-sync"}
	if visible {
		url = "https://accounts.google.com/ServiceLogin?service=youtube&continue=https%3A%2F%2Fmusic.youtube.com%2F"
	} else {
		args = append(args, "--headless=new", "--disable-gpu")
	}
	cmd := exec.Command(b.Path, append(args, url)...)
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", b.Name, err)
	}
	c, err := dial(ctx, port)
	if err != nil {
		_ = cmd.Process.Kill()
		return nil, err
	}
	defer func() {
		c.close() // asks the browser to quit; it takes the profile's session with it, saved
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			_ = cmd.Process.Kill()
		}
	}()
	if visible {
		status("A " + b.Name + " window opened: sign in to your Google account there. This continues by itself.")
	} else {
		time.Sleep(3 * time.Second) // lets the page load, and YouTube renew its cookies
	}
	deadline := time.Now().Add(12 * time.Minute)
	if !visible {
		deadline = time.Now().Add(15 * time.Second)
	}
	lastNote := time.Now()
	for {
		cookies, err := c.cookies()
		if visible && time.Since(lastNote) > 15*time.Second {
			lastNote = time.Now()
			switch {
			case err != nil:
				status("  (can't read the browser yet: " + err.Error() + ")")
			case len(youtubeCookies(cookies)) == 0:
				status("  still waiting for you to sign in…")
			default:
				status(fmt.Sprintf("  signed in to Google, waiting for YouTube to finish (%d YouTube cookies so far)…", len(youtubeCookies(cookies))))
			}
		}
		if err == nil && signedIn(cookies) {
			if visible { // let the page finish setting cookies
				time.Sleep(2500 * time.Millisecond)
				if again, err := c.cookies(); err == nil && signedIn(again) {
					cookies = again
				}
			}
			return youtubeCookies(cookies), nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if time.Now().After(deadline) {
			if visible {
				return nil, errors.New("timed out waiting for the sign-in")
			}
			return nil, errors.New("the saved sign-in has ended")
		}
		time.Sleep(1500 * time.Millisecond)
	}
}

func signedIn(cookies []Cookie) bool {
	have := map[string]bool{}
	for _, c := range cookies {
		if isYouTube(c.Domain) {
			have[c.Name] = true
		}
	}
	return (have["SAPISID"] || have["__Secure-3PAPISID"]) && (have["SID"] || have["__Secure-3PSID"])
}

func isYouTube(domain string) bool {
	return strings.HasSuffix(strings.TrimPrefix(domain, "."), "youtube.com")
}

func youtubeCookies(all []Cookie) []Cookie {
	var out []Cookie
	for _, c := range all {
		if isYouTube(c.Domain) {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}

// Netscape writes cookies as a Netscape cookies.txt, which is what the
// account code reads (and curl, yt-dlp…).
func Netscape(cookies []Cookie) string {
	var b strings.Builder
	b.WriteString("# Netscape HTTP Cookie File\n# Written by music-tui login\n")
	for _, c := range cookies {
		domain := c.Domain
		if c.HTTPOnly {
			domain = "#HttpOnly_" + domain
		}
		sub := "FALSE"
		if strings.HasPrefix(c.Domain, ".") {
			sub = "TRUE"
		}
		secure := "FALSE"
		if c.Secure {
			secure = "TRUE"
		}
		exp := int64(c.Expires)
		if c.Expires <= 0 { // a session cookie: the browser ends it, we keep it for a long while
			exp = time.Now().Add(180 * 24 * time.Hour).Unix()
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", domain, sub, c.Path, secure, exp, c.Name, c.Value)
	}
	return b.String()
}

// ---------- the browser's debugging port (Chrome DevTools Protocol) ----------

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

type conn struct {
	ws *websocket.Conn
	id int
}

func dial(ctx context.Context, port int) (*conn, error) {
	var wsURL string
	for i := 0; i < 60; i++ { // the browser takes a moment to open its port
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/json/version", port))
		if err == nil {
			var v struct {
				URL string `json:"webSocketDebuggerUrl"`
			}
			err = json.NewDecoder(resp.Body).Decode(&v)
			resp.Body.Close()
			if err == nil && v.URL != "" {
				wsURL = v.URL
				break
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	if wsURL == "" {
		return nil, errors.New("the browser didn't open its debugging port")
	}
	ws, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	return &conn{ws: ws}, nil
}

func (c *conn) call(method string, params any, out any) error {
	c.id++
	if err := c.ws.WriteJSON(map[string]any{"id": c.id, "method": method, "params": params}); err != nil {
		return err
	}
	_ = c.ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		var msg struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := c.ws.ReadJSON(&msg); err != nil {
			return err
		}
		if msg.ID != c.id {
			continue // an event
		}
		if msg.Error != nil {
			return errors.New(msg.Error.Message)
		}
		if out != nil {
			return json.Unmarshal(msg.Result, out)
		}
		return nil
	}
}

func (c *conn) cookies() ([]Cookie, error) {
	var res struct {
		Cookies []struct {
			Name, Value, Domain, Path string
			Expires                   float64
			Secure                    bool
			HTTPOnly                  bool `json:"httpOnly"`
		}
	}
	if err := c.call("Storage.getCookies", map[string]any{}, &res); err != nil {
		return nil, err
	}
	out := make([]Cookie, len(res.Cookies))
	for i, k := range res.Cookies {
		out[i] = Cookie{k.Name, k.Value, k.Domain, k.Path, k.Expires, k.Secure, k.HTTPOnly}
	}
	return out, nil
}

// close asks the browser to quit.
func (c *conn) close() {
	_ = c.call("Browser.close", map[string]any{}, nil)
	_ = c.ws.Close()
}
