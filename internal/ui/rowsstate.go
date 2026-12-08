package ui

import "github.com/Srindot/music-tui/internal/yt"

// The Search and For You pages both draw m.rows with the search cursor, so
// each keeps its own state while the other is shown: the live fields belong
// to rowsFor, and the other page's state is parked here.
type rowsState struct {
	rows           []resultRow
	cursor, offset int
	rowsCur        int
	opened         *yt.Item
	search         []yt.Track
	query          string
	picked         bool
}

// rowsPage reports whether the shown page is a list of result rows.
func (m Model) rowsPage() bool { return m.section == secSearch || m.section == secHome }

func (m *Model) capture() rowsState {
	return rowsState{m.rows, m.cursor[secSearch], m.offset[secSearch], m.rowsCur, m.opened, m.search, m.query, m.picked}
}

func (m *Model) apply(s rowsState) {
	m.rows, m.cursor[secSearch], m.offset[secSearch], m.rowsCur = s.rows, s.cursor, s.offset, s.rowsCur
	m.opened, m.search, m.query, m.picked = s.opened, s.search, s.query, s.picked
}

// reconcileRows makes the live fields belong to the page now shown.
func (m *Model) reconcileRows() {
	want := secSearch
	if m.section == secHome {
		want = secHome
	}
	if m.rowsFor == 0 {
		m.rowsFor = secSearch
	}
	if want == m.rowsFor {
		return
	}
	cur := m.capture()
	m.apply(m.parked)
	m.parked, m.rowsFor = cur, want
}
