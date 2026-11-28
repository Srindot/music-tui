// Package mpris makes the player show up as a media player on the desktop
// (MPRIS over D-Bus): media keys, the GNOME / KDE media widget, headphone
// buttons and playerctl all control it, and show what's playing.
package mpris

import (
	"fmt"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

// State is what the desktop shows.
type State struct {
	Has           bool // a song is loaded
	Paused        bool
	ID            string
	Title, Artist string
	Album, Art    string // Art is a picture's address
	Length, Pos   time.Duration
	Volume        float64 // 0 to 1
}

// Handler is what the desktop can ask for (from other goroutines).
type Handler interface {
	Play()
	Pause()
	PlayPause()
	Next()
	Previous()
	Stop()
	Seek(by time.Duration)
	SetPosition(to time.Duration)
	SetVolume(v float64)
}

const (
	path     = "/org/mpris/MediaPlayer2"
	rootName = "org.mpris.MediaPlayer2"
	plName   = "org.mpris.MediaPlayer2.Player"
	noTrack  = dbus.ObjectPath("/org/mpris/MediaPlayer2/TrackList/NoTrack")
)

// Server is the player on the session bus.
type Server struct {
	conn  *dbus.Conn
	props *prop.Properties
	mu    sync.Mutex
	last  State
	set   bool
}

type root struct{}

func (root) Raise() *dbus.Error { return nil }
func (root) Quit() *dbus.Error  { return nil }

type player struct{ h Handler }

func (p player) Next() *dbus.Error      { p.h.Next(); return nil }
func (p player) Previous() *dbus.Error  { p.h.Previous(); return nil }
func (p player) Pause() *dbus.Error     { p.h.Pause(); return nil }
func (p player) PlayPause() *dbus.Error { p.h.PlayPause(); return nil }
func (p player) Stop() *dbus.Error      { p.h.Stop(); return nil }
func (p player) Play() *dbus.Error      { p.h.Play(); return nil }
func (p player) Seek(us int64) *dbus.Error {
	p.h.Seek(time.Duration(us) * time.Microsecond)
	return nil
}
func (p player) SetPosition(_ dbus.ObjectPath, us int64) *dbus.Error {
	p.h.SetPosition(time.Duration(us) * time.Microsecond)
	return nil
}
func (p player) OpenUri(string) *dbus.Error { return nil }

var notID = regexp.MustCompile(`[^A-Za-z0-9_]`)

func metadata(s State) map[string]dbus.Variant {
	if !s.Has {
		return map[string]dbus.Variant{"mpris:trackid": dbus.MakeVariant(noTrack)}
	}
	m := map[string]dbus.Variant{
		"mpris:trackid": dbus.MakeVariant(dbus.ObjectPath("/org/musictui/track/" + notID.ReplaceAllString(s.ID, "_"))),
		"mpris:length":  dbus.MakeVariant(s.Length.Microseconds()),
		"xesam:title":   dbus.MakeVariant(s.Title),
		"xesam:artist":  dbus.MakeVariant([]string{s.Artist}),
		"xesam:album":   dbus.MakeVariant(s.Album),
		"xesam:url":     dbus.MakeVariant("https://music.youtube.com/watch?v=" + s.ID),
	}
	if s.Art != "" {
		m["mpris:artUrl"] = dbus.MakeVariant(s.Art)
	}
	return m
}

func status(s State) string {
	switch {
	case !s.Has:
		return "Stopped"
	case s.Paused:
		return "Paused"
	}
	return "Playing"
}

// Start puts the player on the session bus, sending h what the desktop asks.
func Start(h Handler) (*Server, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	s := &Server{conn: conn}
	if err := conn.Export(root{}, path, rootName); err != nil {
		conn.Close()
		return nil, err
	}
	if err := conn.Export(player{h}, path, plName); err != nil {
		conn.Close()
		return nil, err
	}
	rw := func(v any, emit prop.EmitType, cb func(*prop.Change) *dbus.Error) *prop.Prop {
		return &prop.Prop{Value: v, Writable: cb != nil, Emit: emit, Callback: cb}
	}
	ro := func(v any) *prop.Prop { return rw(v, prop.EmitFalse, nil) }
	empty := State{}
	spec := prop.Map{
		rootName: {
			"CanQuit": ro(false), "CanRaise": ro(false), "HasTrackList": ro(false),
			"Identity": ro("Music TUI"), "DesktopEntry": ro("music-tui"),
			"SupportedUriSchemes": ro([]string{}), "SupportedMimeTypes": ro([]string{}),
		},
		plName: {
			"PlaybackStatus": rw(status(empty), prop.EmitTrue, nil),
			"LoopStatus":     ro("None"), "Rate": ro(1.0), "MinimumRate": ro(1.0), "MaximumRate": ro(1.0),
			"Shuffle":  ro(false),
			"Metadata": rw(metadata(empty), prop.EmitTrue, nil),
			"Volume": rw(0.7, prop.EmitTrue, func(c *prop.Change) *dbus.Error {
				if v, ok := c.Value.(float64); ok {
					h.SetVolume(v)
				}
				return nil
			}),
			"Position":  rw(int64(0), prop.EmitFalse, nil),
			"CanGoNext": ro(true), "CanGoPrevious": ro(true), "CanPlay": ro(true),
			"CanPause": ro(true), "CanSeek": ro(true), "CanControl": ro(true),
		},
	}
	props, err := prop.Export(conn, path, spec)
	if err != nil {
		conn.Close()
		return nil, err
	}
	s.props = props
	node := &introspect.Node{Name: path, Interfaces: []introspect.Interface{
		introspect.IntrospectData, prop.IntrospectData,
		{Name: rootName, Methods: introspect.Methods(root{}), Properties: props.Introspection(rootName)},
		{Name: plName, Methods: introspect.Methods(player{h}), Properties: props.Introspection(plName)},
	}}
	if err := conn.Export(introspect.NewIntrospectable(node), path, "org.freedesktop.DBus.Introspectable"); err != nil {
		conn.Close()
		return nil, err
	}
	name := rootName + ".music-tui"
	reply, err := conn.RequestName(name, dbus.NameFlagDoNotQueue)
	if err == nil && reply != dbus.RequestNameReplyPrimaryOwner { // another copy is running
		name = fmt.Sprintf("%s.instance%d", name, os.Getpid())
		reply, err = conn.RequestName(name, dbus.NameFlagDoNotQueue)
	}
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		conn.Close()
		return nil, fmt.Errorf("couldn't take the name %s: %v", name, err)
	}
	return s, nil
}

// Update tells the desktop what's playing now. Cheap enough to call often:
// only changes are announced.
func (s *Server) Update(st State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.last
	first := !s.set
	s.last, s.set = st, true
	s.props.SetMust(plName, "Position", st.Pos.Microseconds())
	if first || old.Has != st.Has || old.ID != st.ID || old.Title != st.Title || old.Artist != st.Artist ||
		old.Art != st.Art || old.Length != st.Length {
		s.props.SetMust(plName, "Metadata", metadata(st))
	}
	if first || status(old) != status(st) {
		s.props.SetMust(plName, "PlaybackStatus", status(st))
	}
	if first || old.Volume != st.Volume {
		s.props.SetMust(plName, "Volume", st.Volume)
	}
}

// Close takes the player off the bus.
func (s *Server) Close() { s.conn.Close() }
