package teletext

import "sort"

type pageKey struct {
	pid      uint16
	magazine int
	code     int
	subcode  uint16
}

type magazineKey struct {
	pid      uint16
	magazine int
}

type pageState struct {
	page Page
	rows map[int]PageRow
}

type pageDecoder struct {
	states  map[pageKey]*pageState
	current map[magazineKey]pageKey
}

func newPageDecoder() *pageDecoder {
	return &pageDecoder{
		states:  make(map[pageKey]*pageState),
		current: make(map[magazineKey]pageKey),
	}
}

func (d *pageDecoder) apply(line DataLine) {
	if line.IsHeader {
		d.applyHeader(line)
		return
	}
	if line.Packet < 1 || line.Packet > 25 {
		return
	}
	key, ok := d.current[magazineKey{pid: line.PID, magazine: line.Magazine}]
	if !ok {
		return
	}
	state := d.states[key]
	if state == nil {
		return
	}
	state.rows[line.Packet] = PageRow{
		Number:       line.Packet,
		Text:         line.Text,
		RawHex:       line.DataHex,
		Hidden:       line.Hidden,
		DoubleHeight: line.DoubleHeight,
		Boxed:        line.Boxed,
		PESIndex:     line.PESIndex,
		PESNumber:    line.PESNumber,
	}
	state.page.LastPESIndex = line.PESIndex
	state.page.LastPESNumber = line.PESNumber
	state.page.LastTSIndex = line.TSIndex
}

func (d *pageDecoder) applyHeader(line DataLine) {
	key := pageKey{
		pid:      line.PID,
		magazine: line.Magazine,
		code:     line.PageCode,
		subcode:  line.Subcode,
	}
	state := d.states[key]
	if state == nil || line.Controls.Erase {
		state = &pageState{
			page: Page{
				PID:      line.PID,
				Magazine: line.Magazine,
				Number:   line.PageNumber,
				PageCode: line.PageCode,
				Subcode:  line.Subcode,
			},
			rows: make(map[int]PageRow),
		}
		d.states[key] = state
	}

	state.page.Subtitle = line.Controls.Subtitle
	state.page.Newsflash = line.Controls.Newsflash
	state.page.SuppressHeader = line.Controls.SuppressHeader
	state.page.Update = line.Controls.Update
	state.page.Interrupted = line.Controls.Interrupted
	state.page.InhibitDisplay = line.Controls.InhibitDisplay
	state.page.Hidden = line.Controls.InhibitDisplay
	state.page.Serial = line.Controls.Serial
	state.page.NationalOption = line.Controls.NationalOption
	state.page.Transmissions++
	state.page.LastPESIndex = line.PESIndex
	state.page.LastPESNumber = line.PESNumber
	state.page.LastTSIndex = line.TSIndex

	state.rows[0] = PageRow{
		Number:       0,
		Text:         line.Text,
		RawHex:       line.DataHex,
		Hidden:       line.Hidden,
		DoubleHeight: line.DoubleHeight,
		Boxed:        line.Boxed,
		PESIndex:     line.PESIndex,
		PESNumber:    line.PESNumber,
	}
	k := magazineKey{pid: line.PID, magazine: line.Magazine}
	if line.Controls.Serial {
		for magazine := range d.current {
			if magazine.pid == line.PID && magazine != k {
				delete(d.current, magazine)
			}
		}
	}
	d.current[k] = key
}

func (d *pageDecoder) result() []Page {
	pages := make([]Page, 0, len(d.states))
	for _, state := range d.states {
		page := state.page
		page.Rows = make([]PageRow, 0, len(state.rows))
		for _, row := range state.rows {
			page.Rows = append(page.Rows, row)
		}
		sort.Slice(page.Rows, func(i, j int) bool {
			return page.Rows[i].Number < page.Rows[j].Number
		})
		page.Concealed = false
		for _, row := range page.Rows {
			page.Concealed = page.Concealed || row.Hidden
		}
		pages = append(pages, page)
	}
	sort.Slice(pages, func(i, j int) bool {
		if pages[i].PID != pages[j].PID {
			return pages[i].PID < pages[j].PID
		}
		if pages[i].Magazine != pages[j].Magazine {
			return pages[i].Magazine < pages[j].Magazine
		}
		if pages[i].PageCode != pages[j].PageCode {
			return pages[i].PageCode < pages[j].PageCode
		}
		return pages[i].Subcode < pages[j].Subcode
	})
	return pages
}
