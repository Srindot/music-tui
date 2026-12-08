// music-tui plays music from YouTube Music in the terminal, laid out like
// spotify-player, with vim keys and cava-style bars. yt-dlp finds each
// song's audio and mpv plays it.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/music-tui/internal/lyrics"
	"github.com/Srindot/music-tui/internal/mpris"
	"github.com/Srindot/music-tui/internal/netx"
	"github.com/Srindot/music-tui/internal/player"
	"github.com/Srindot/music-tui/internal/termimg"
	"github.com/Srindot/music-tui/internal/ui"
	"github.com/Srindot/music-tui/internal/viz"
	"github.com/Srindot/music-tui/internal/yt"
	"github.com/Srindot/music-tui/internal/ytlogin"
)

func main() {
	var err error
	switch {
	case len(os.Args) > 1 && os.Args[1] == "login":
		err = login(os.Args[2:])
	case len(os.Args) > 1 && os.Args[1] == "logout":
		err = logout()
	default:
		err = run()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "music-tui:", err)
		os.Exit(1)
	}
}

func run() error {
	ytdlp := flag.String("yt-dlp", "yt-dlp", "the yt-dlp command")
	volume := flag.Int("volume", 70, "starting volume (0-130)")
	noViz := flag.Bool("no-visualizer", false, "hide the bars")
	noCovers := flag.Bool("no-covers", false, "hide the album covers")
	noBackground := flag.Bool("no-background", false, "no animated waves in the background")
	solid := flag.Bool("solid", false, "paint the Rosé Pine background instead of keeping the terminal's")
	flag.Parse()

	path, err := exec.LookPath(*ytdlp)
	if err != nil {
		return errors.New("yt-dlp isn't installed (or pass --yt-dlp /path/to/yt-dlp)")
	}

	// check the YouTube login while mpv starts (a stale one takes a few seconds)
	type openedAccount struct {
		account *yt.Account
		notice  string
	}
	accountReady := make(chan openedAccount, 1)
	go func() {
		a, n := openAccount(path)
		accountReady <- openedAccount{a, n}
	}()

	// events queue up so that reading mpv's socket never waits for the
	// screen; positions are dropped when the queue is full (more follow)
	var p *tea.Program
	events := make(chan player.Event, 256)
	mpv, err := player.Start(path, *volume, func(e player.Event) {
		select {
		case events <- e:
		default:
			if e.Kind != player.Position {
				events <- e
			}
		}
	})
	if err != nil {
		return err
	}
	defer mpv.Close()

	finder := yt.NewClient(path)
	finder.Warm()
	defer finder.Close()
	data := dataDir()
	opts := ui.Options{
		Finder:        finder,
		Player:        mpv,
		HistoryPath:   filepath.Join(data, "history.json"),
		BlockedPath:   filepath.Join(data, "blocked.json"),
		PlaysPath:     filepath.Join(data, "plays.jsonl"),
		ListsPath:     filepath.Join(data, "lists.json"),
		PlaylistsPath: filepath.Join(data, "playlists.json"),
		LikedPath:     filepath.Join(data, "liked.json"),
		PendingPath:   filepath.Join(data, "liked-pending.json"),
		Volume:        *volume,
		Solid:         *solid,
		Background:    !*noBackground,
		Lyrics: func(ctx context.Context, t yt.Track) (lyrics.Lyrics, error) {
			return lyrics.Get(ctx, t.Title, t.Artist, t.Album, t.Duration)
		},
	}
	opened := <-accountReady
	account, notice := opened.account, opened.notice
	if account != nil { // a nil *Account in the interface would look like a login
		opts.Account = account
	}
	opts.Notice = notice
	if !*noViz {
		if v := viz.Start(mpv.Pid); v != nil { // only mpv's sound, not the whole system's
			defer v.Close()
			opts.Bars = v
		}
	}
	if !*noCovers {
		cw, ch := termimg.CellSize()
		opts.CellRatio = float64(ch) / float64(cw)
		var kitty *termimg.Kitty
		if termimg.Detect("auto") == termimg.ModeKitty {
			if k, err := termimg.NewKitty(os.Stdout); err == nil {
				kitty = k
				defer kitty.Close()
			}
		}
		// small pictures beside the search results; a few at a time
		sem := make(chan struct{}, 4)
		opts.Thumb = func(ctx context.Context, url string, cols, rows int, round bool) (string, error) {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return "", ctx.Err()
			}
			img, err := fetchImage(ctx, url)
			if err != nil {
				return "", err
			}
			img = square(img)
			if kitty != nil {
				scaled := termimg.Scale(img, cols*cw, rows*ch)
				if round {
					return kitty.Show(termimg.Circle(scaled), cols, rows)
				}
				return kitty.Show(scaled, cols, rows)
			}
			if round {
				return termimg.Blocks(termimg.Circle(termimg.Scale(img, cols*8, rows*16)), cols, rows), nil
			}
			return termimg.Blocks(img, cols, rows), nil
		}
		// the cover's main colour tints the Now Playing screen
		opts.Accent = func(ctx context.Context, t yt.Track) (string, error) {
			img, err := fetchImage(ctx, t.Cover())
			if err != nil {
				return "", err
			}
			return termimg.Accent(square(img)), nil
		}
		opts.Cover = func(ctx context.Context, t yt.Track, cols, rows int) (string, error) {
			img, err := fetchImage(ctx, t.Cover())
			if err != nil {
				return "", err
			}
			img = square(img)
			if kitty != nil {
				return kitty.Show(termimg.Scale(img, cols*cw, rows*ch), cols, rows)
			}
			return termimg.Blocks(img, cols, rows), nil // half-block pixels elsewhere
		}
	}

	// media keys and the desktop's media widgets (when there's a session bus)
	if srv, err := mpris.Start(mediaKeys{send: func(m tea.Msg) {
		if p != nil {
			p.Send(m)
		}
	}}); err == nil {
		defer srv.Close()
		opts.OnMedia = srv.Update
	}
	p = tea.NewProgram(ui.New(opts), tea.WithAltScreen())
	go func() {
		for e := range events {
			p.Send(ui.PlayerEvent(e))
		}
	}()
	_, err = p.Run()
	return err
}

// mediaKeys passes the desktop's media requests to the screen.
type mediaKeys struct{ send func(tea.Msg) }

func (k mediaKeys) cmd(action string, v float64) { k.send(ui.MediaCommand{Action: action, Value: v}) }
func (k mediaKeys) Play()                        { k.cmd("play", 0) }
func (k mediaKeys) Pause()                       { k.cmd("pause", 0) }
func (k mediaKeys) PlayPause()                   { k.cmd("toggle", 0) }
func (k mediaKeys) Next()                        { k.cmd("next", 0) }
func (k mediaKeys) Previous()                    { k.cmd("previous", 0) }
func (k mediaKeys) Stop()                        { k.cmd("stop", 0) }
func (k mediaKeys) Seek(by time.Duration)        { k.cmd("seek", by.Seconds()) }
func (k mediaKeys) SetPosition(to time.Duration) { k.cmd("position", to.Seconds()) }
func (k mediaKeys) SetVolume(v float64)          { k.cmd("volume", v*100) }

func fetchImage(ctx context.Context, url string) (image.Image, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := netx.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cover: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return termimg.Decode(body)
}

// square crops img to its middle square. A 4:3 video thumbnail holds a 16:9
// picture between black bars, so only that picture counts.
func square(img image.Image) image.Image {
	b := img.Bounds()
	h := b.Dy()
	if b.Dx()*3 == b.Dy()*4 {
		h = b.Dx() * 9 / 16
	}
	side := min(b.Dx(), h)
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	if sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return sub.SubImage(image.Rect(x0, y0, x0+side, y0+side))
	}
	return img
}

func dataDir() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "music-tui")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "music-tui")
}

func configDir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "music-tui")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "music-tui")
}

func cookiesPath() string { return filepath.Join(configDir(), "cookies.txt") }
func browserPath() string { return filepath.Join(configDir(), "browser") }

// importCookies has yt-dlp read the browser's YouTube login into cookies.txt.
func importCookies(ytdlp, browser string, show bool) error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	path := cookiesPath()
	tmp := path + ".all"
	_ = os.Remove(tmp)
	defer os.Remove(tmp)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ytdlp, "--cookies-from-browser", snapProfile(browser), "--cookies", tmp,
		"--skip-download", "--no-warnings", "--quiet", "--simulate",
		"https://www.youtube.com/watch?v=jNQXAC9IVRw")
	if show {
		cmd.Stderr = os.Stderr
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("yt-dlp couldn't read the browser's cookies: %w", err)
	}
	return keepYouTubeCookies(tmp, path)
}

// openAccount opens your YouTube Music account and checks that YouTube still
// accepts the login. YouTube renews browser cookies now and then, which
// leaves the saved copy stale, so a rejected login is read from the browser
// again (the one used with "music-tui login"). With no working login it
// returns nil and a notice: likes and playlists then stay on this computer,
// and the likes go up to YouTube after the next login.
func openAccount(ytdlp string) (*yt.Account, string) {
	account, err := yt.LoadAccount(cookiesPath())
	if errors.Is(err, yt.ErrNoLogin) {
		return nil, ""
	}
	if err == nil {
		err = checkAccount(account)
	}
	if err == nil || !errors.Is(err, yt.ErrRejected) && account != nil {
		return account, "" // fine, or just offline: the likes wait for a connection
	}
	if renewLogin() == nil { // the browser profile of "music-tui login"
		if account, err = yt.LoadAccount(cookiesPath()); err == nil && checkAccount(account) == nil {
			return account, ""
		}
	}
	if b, rerr := os.ReadFile(browserPath()); rerr == nil {
		browser := strings.TrimSpace(string(b))
		if importCookies(ytdlp, browser, false) == nil {
			if account, err = yt.LoadAccount(cookiesPath()); err == nil && checkAccount(account) == nil {
				return account, ""
			}
		}
	}
	return nil, "YouTube login expired: likes and playlists are kept here until you run  music-tui login"
}

func checkAccount(a *yt.Account) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := a.Playlists(ctx)
	return err
}

// loginImport copies your YouTube login out of a browser you're already
// signed in with (with yt-dlp), keeping only YouTube's cookies, readable
// only by you. The plain "music-tui login" is better; this is for Firefox
// and Safari, which can't be driven that way.
func loginImport(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: music-tui login import BROWSER   (firefox, safari, vivaldi, chrome…)\n" +
			"log in to music.youtube.com in that browser first")
	}
	ytdlp, err := exec.LookPath("yt-dlp")
	if err != nil {
		return errors.New("yt-dlp isn't installed")
	}
	fmt.Printf("Reading your YouTube login from %s…\n", snapProfile(args[0]))
	if err := importCookies(ytdlp, args[0], true); err != nil {
		return err
	}
	path := cookiesPath()
	account, err := yt.LoadAccount(path)
	if err != nil {
		os.Remove(path)
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pls, err := account.Playlists(ctx)
	if err != nil {
		os.Remove(path)
		return fmt.Errorf("YouTube Music didn't accept the login: %w", err)
	}
	_ = os.WriteFile(browserPath(), []byte(args[0]+"\n"), 0o600) // so the login can renew itself
	fmt.Printf("Logged in: %d playlists on your YouTube Music account. Start music-tui to see them.\n", len(pls))
	return nil
}

// snapProfile points yt-dlp at a browser installed as a Snap, which keeps
// its profile under ~/snap instead of ~/.config.
func snapProfile(browser string) string {
	if strings.Contains(browser, ":") {
		return browser // a profile given already
	}
	home, _ := os.UserHomeDir()
	if _, err := os.Stat(filepath.Join(home, ".config", browser)); err == nil {
		return browser
	}
	for _, p := range []string{
		filepath.Join(home, "snap", browser, "current", ".config", browser, "Default"),         // chromium family
		filepath.Join(home, "snap", browser, "common", ".mozilla", browser),                    // firefox
		filepath.Join(home, "snap", browser, "current", ".config", "google-chrome", "Default"), // chrome
	} {
		if _, err := os.Stat(p); err == nil {
			return browser + ":" + p
		}
	}
	return browser
}

// keepYouTubeCookies writes to dst only the YouTube cookies of src (yt-dlp
// saves every cookie of the browser).
func keepYouTubeCookies(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	var kept []string
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(strings.TrimPrefix(line, "#HttpOnly_"), "\t")
		if strings.HasPrefix(line, "# ") || len(f) == 7 && strings.HasSuffix(strings.TrimPrefix(f[0], "."), "youtube.com") {
			kept = append(kept, line)
		}
	}
	_ = os.Remove(dst) // a new file, so it gets 0600 whatever the old one had
	return os.WriteFile(dst, []byte(strings.Join(kept, "\n")+"\n"), 0o600)
}

func logout() error {
	if err := os.Remove(cookiesPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	fmt.Println("Logged out: music-tui no longer has your YouTube login.")
	return nil
}

// loginInfo is what "music-tui login" remembers, to renew the login later.
type loginInfo struct {
	Browser string `json:"browser"`
	Path    string `json:"path"`
	Profile string `json:"profile"`
}

func loginInfoPath() string { return filepath.Join(configDir(), "login.json") }

func saveCookies(cookies []ytlogin.Cookie) error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	_ = os.Remove(cookiesPath()) // a new file, so it gets 0600 whatever the old one had
	return os.WriteFile(cookiesPath(), []byte(ytlogin.Netscape(cookies)), 0o600)
}

// login opens a browser window to sign in to your Google account, like any
// "sign in with Google". With a name it uses that browser (vivaldi, chrome,
// chromium, brave, edge, opera); with none, the first one installed.
func login(args []string) error {
	if len(args) > 0 && args[0] == "import" {
		return loginImport(args[1:])
	}
	if len(args) > 1 {
		return errors.New("usage: music-tui login [BROWSER]     (vivaldi, chrome, chromium, brave, edge, opera)")
	}
	name := ""
	if len(args) == 1 {
		name = args[0]
	}
	b, err := ytlogin.Find(name)
	if err != nil {
		if name == "firefox" || name == "safari" {
			return fmt.Errorf("%s can't be opened this way; use: music-tui login import %s", name, name)
		}
		return err
	}
	profile := ytlogin.ProfileDir(b, configDir())
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	cookies, err := ytlogin.Session(ctx, b, profile, true, func(s string) { fmt.Println(s) })
	if err != nil {
		return err
	}
	if err := saveCookies(cookies); err != nil {
		return err
	}
	account, err := yt.LoadAccount(cookiesPath())
	if err != nil {
		return err
	}
	vctx, vcancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer vcancel()
	pls, err := account.Playlists(vctx)
	if err != nil {
		os.Remove(cookiesPath())
		return fmt.Errorf("YouTube Music didn't accept the sign-in: %w", err)
	}
	info, _ := json.Marshal(loginInfo{Browser: b.Name, Path: b.Path, Profile: profile})
	_ = os.WriteFile(loginInfoPath(), info, 0o600) // so the login can renew itself
	fmt.Printf("Signed in: %d playlists on your YouTube Music account. Start music-tui to see them.\n", len(pls))
	return nil
}

// renewLogin opens the login's browser profile hidden, which lets YouTube
// renew its cookies, and saves them again.
func renewLogin() error {
	data, err := os.ReadFile(loginInfoPath())
	if err != nil {
		return err
	}
	var info loginInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cookies, err := ytlogin.Session(ctx, ytlogin.Browser{Name: info.Browser, Path: info.Path}, info.Profile, false, func(string) {})
	if err != nil {
		return err
	}
	return saveCookies(cookies)
}
