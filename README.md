<div align="center">

<img src="assets/music-tui.svg" width="80" alt="">

# music-tui

**YouTube Music in your terminal**: album covers, synced lyrics, playlists, vim keys and cava-style bars, in Rosé Pine colours.

</div>

## Features

- **Search as you type**: opens with the box ready (no `/` needed). The best match leads, then songs (official and popular ones first, covers and remixes last), artists, albums, videos and playlists, each with its picture; artists are round (`tab` narrows it to one kind)
- **spotify-tui layout**: a sidebar with your playlists, a large Now Playing with the album cover, and Up Next
- **Animated background**: [asciify's Swell](https://asciify.org/backgrounds?bg=swell), a dot grid rolling in slow waves
- **Synced lyrics** (`L`), from [LRCLIB](https://lrclib.net)
- **Visualiser**: solid bars in Rosé Pine colours, fading as they rise; it follows only its own sound, not your browser's
- **Playlists on your YouTube Music account** (optional login), so they're on your phone too, in YouTube Music or Metrolist
- **Media keys and the desktop's media widget** (MPRIS): play/pause, next, previous, seek and volume from the keyboard's media keys, headphones, GNOME / KDE or `playerctl`, with the title, artist and cover shown
- **Liked Songs** (`f`), queue, radio (songs like this one) and autoplay
- **vim keys** and Rosé Pine colours, over your terminal's (see-through) background
- Songs start almost at once: their audio is found ahead of time

## Installation

You need **Go**, **mpv** and **yt-dlp**. The visualiser uses `parec`, which comes with PulseAudio and PipeWire.

```bash
sudo apt install golang mpv        # Debian / Ubuntu; yt-dlp: see below
git clone https://github.com/Srindot/music-tui
cd music-tui
make install
```

This puts `music-tui` in `~/.local/bin` and adds **Music TUI** to your app menu and rofi.
Remove it with `make uninstall`.

**yt-dlp** must be a recent version: distribution packages are often too old for YouTube.
Install it with `pipx install yt-dlp`, or download it from the [yt-dlp releases page](https://github.com/yt-dlp/yt-dlp/releases).
If songs stop playing one day, update it with `pipx upgrade yt-dlp` (or `yt-dlp -U`).

## Usage

```bash
music-tui
```

It opens on an empty Now Playing; press `s` for Search and `/` to type: type a song, press `enter`, pick one and press `enter` again.

| Key | What it does |
|---|---|
| `H` | recommendations from YouTube Music, made for you (again for new ones) |
| `s` · `/` | `s` goes to the Search page (the box stays closed); `/` types a search, from anywhere: results show as you type · `↑` `↓` pick · `enter` play / open · `tab` all, songs, videos, albums, artists, playlists |
| `j` `k` | down / up |
| `h` `l` · `tab` · `backspace` | sidebar / page (backspace is `h`, and on an empty search box too) |
| `enter` | play (the rest of the list plays after it) |
| `space` | pause / resume |
| `n` `p` | next / previous song |
| `]` `[` · `}` `{` | forward / back 10 s · 1 min |
| `+` `-` | volume |
| `e` `A` | add the song / the whole list to the queue |
| `v` `R` | in a YouTube playlist: songs YouTube suggests for it (`a` adds one) · `R` gets new ones |
| `w` | volume levelling (loud and quiet songs play equally loud) |
| `v` | in History: songs here → playlists and albums played from → everything the account played (Metrolist included) |
| `8` | Stats: a GitHub-style listening heatmap (Rosé Pine colours), streaks, most played songs and artists |
| `T` | sleep timer: 15 · 30 · 60 min · after this song · off |
| `<` `>` `\|` | playback speed down / up / normal |
| `,` `.` | move the lyrics earlier / later for this song |
| `X` | block a song: it is skipped everywhere (again to unblock) |
| `P` | shuffle-play the whole list |
| `m` | one key for the play mode: in order → shuffle → repeat this song |
| `P` `b` | shuffle-play a playlist (or the whole list) · `b` saves a playlist or album to your library |
| `z` `o` `O` | shuffle on/off · repeat off → queue → song · `O` repeats the playing song |
| `r` | songs like this one |
| `L` | lyrics |
| `f` · `F` | like the song · like the one playing (Liked Songs; on your account when logged in) |
| `a` `s` · `S` · `N` | add the song / the list to a playlist (type to find one, or a new name) · new playlist |
| `d` · `J` `K` · `D` | in the queue: remove · move · clear |
| `1`–`6` | Now Playing, Search, Liked Songs, Queue, Radio, History |
| `?` | every key |
| `q` | quit |

Options: `--volume 70`, `--solid` (paint Rosé Pine's background), `--no-covers`, `--no-background`, `--no-visualizer`, `--yt-dlp /path/to/yt-dlp`.
Highlights use colour and bars, never a background, so a see-through terminal stays see-through.
Playlists, liked songs and history are kept in `~/.local/share/music-tui/`.

## Your YouTube Music account (optional)

Without an account, playlists are kept on this computer. To keep them on your YouTube Music
account instead, so your phone's apps (YouTube Music, Metrolist) show them, sign in once:

```bash
music-tui login             # opens the first Chromium-based browser it finds
music-tui login vivaldi     # or: chrome, chromium, brave, edge, opera
```

A browser window opens on Google's sign-in page, with a profile of its own: sign in as usual
(2-step verification and all). The app notices, saves the session and closes the window.
Nothing is copied out of your everyday browser. That profile is used for nothing else, so YouTube
has no reason to end its session, and the app renews the login by itself (hidden) when it needs to.
Playlists you made before signing in are put on your account the first time you start the app.

Your playlists then show in the library with a YouTube icon, and making, adding, removing,
reordering, renaming and deleting happen on your account. New playlists are private.
(Firefox can't be driven this way: `music-tui login import firefox` copies its login with yt-dlp.)

Likes are kept three ways, so none is lost: on the screen, in a copy on this computer
(`liked.json`, the next session starts with it) and on YouTube. If YouTube can't be reached,
or you aren't logged in, the like waits in `liked-pending.json` and goes up to your account
the next time the app can reach it, so likes made before logging in end up in Metrolist too.

The app checks the login at start and renews it if YouTube rejects it. If that fails too,
you'll see "YouTube login expired": run `music-tui login` again.

`music-tui logout` deletes the saved login. Logging out of YouTube in the browser ends it too.
This uses YouTube Music's website API the way the site itself does; it isn't an official API,
so YouTube may change it.

## Credits

Songs are found by [yt-dlp](https://github.com/yt-dlp/yt-dlp) and played by [mpv](https://mpv.io).
Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea). Colours by [Rosé Pine](https://rosepinetheme.com).
