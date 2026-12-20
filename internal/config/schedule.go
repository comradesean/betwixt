package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"time"
	"unicode/utf16"
)

// ScheduleMode selects how the schedule's entries are matched against the
// wall clock (DSO_EVENT_SCHEDULE_MODE).
type ScheduleMode string

const (
	// ScheduleModeDates matches entries literally: an entry is active while
	// the wall clock is inside its [start, end) window.
	ScheduleModeDates ScheduleMode = "dates"

	// ScheduleModeRotation replays the timeline from the anchor in
	// DSO_EVENT_SCHEDULE_REPLAY_START, looping the file's entries with gaps
	// preserved: no active entry means no push and the stock world.
	ScheduleModeRotation ScheduleMode = "rotation"
)

// maxObeliskTextRunes is the obelisk builder's oversize cap, counted in UTF-16
// units because the builder's wire format is UTF-16BE: text longer than this is
// refused at startup instead of warning at login.
const maxObeliskTextRunes = 489

// Schedule is one parsed schedule file: the event chest periods and the
// obelisk states. Every entry is a half-open [start, end) window, RFC3339
// with an explicit offset; sections may contain gaps (a gap means no entry is
// active, which means no push and the stock world).
type Schedule struct {
	Chest   ChestSection   `json:"chest"`
	Obelisk ObeliskSection `json:"obelisk"`
}

// ChestSection holds the event chest periods.
type ChestSection struct {
	Periods []ChestPeriod `json:"periods"`
}

// ObeliskSection holds the obelisk text states.
type ObeliskSection struct {
	States []ObeliskState `json:"states"`
}

// maxChestSlots is the number of item slots an ITEM_LOT_PARAM2 row carries
// (docs/regulation-format.md section 8.1).
const maxChestSlots = 10

// ChestItem is one item carried by a chest period, with an optional quantity
// (default 1) written to the lot row's per-slot quantity byte.
type ChestItem struct {
	Item     uint64
	Quantity uint8
}

// ChestPeriod is one active window for the event chest: the items it carries,
// one to ten (the lot row's slot count). Whether a client grants every enabled
// slot or rolls one by weight is inferred, not live-verified - see the
// verification recipe in tasks/majula-event-chest.md.
type ChestPeriod struct {
	Start time.Time
	End   time.Time
	Items []ChestItem
}

// ObeliskState is one active window for the obelisk's text.
type ObeliskState struct {
	Start time.Time
	End   time.Time
	Text  string
}

// UnmarshalJSON decodes one chest period, parsing start/end as RFC3339
// instants. Unknown fields are rejected here too, so the strictness of the
// top-level decode extends into every entry.
func (p *ChestPeriod) UnmarshalJSON(data []byte) error {
	var raw struct {
		Start string `json:"start"`
		End   string `json:"end"`
		Items []struct {
			Item     uint64 `json:"item"`
			Quantity *uint8 `json:"quantity"`
		} `json:"items"`
	}
	if err := strictDecode(data, &raw); err != nil {
		return fmt.Errorf("chest period: %w", err)
	}
	start, err := time.Parse(time.RFC3339, raw.Start)
	if err != nil {
		return fmt.Errorf("chest period start %q: %w", raw.Start, err)
	}
	end, err := time.Parse(time.RFC3339, raw.End)
	if err != nil {
		return fmt.Errorf("chest period end %q: %w", raw.End, err)
	}
	p.Items = make([]ChestItem, len(raw.Items))
	for i, it := range raw.Items {
		// Absent quantity means the shipped event-lot quantity: 1.
		q := uint8(1)
		if it.Quantity != nil {
			q = *it.Quantity
		}
		p.Items[i] = ChestItem{Item: it.Item, Quantity: q}
	}
	p.Start, p.End = start, end
	return nil
}

// UnmarshalJSON decodes one obelisk state, parsing start/end as RFC3339
// instants. Unknown fields are rejected here too.
func (s *ObeliskState) UnmarshalJSON(data []byte) error {
	var raw struct {
		Start string `json:"start"`
		End   string `json:"end"`
		Text  string `json:"text"`
	}
	if err := strictDecode(data, &raw); err != nil {
		return fmt.Errorf("obelisk state: %w", err)
	}
	start, err := time.Parse(time.RFC3339, raw.Start)
	if err != nil {
		return fmt.Errorf("obelisk state start %q: %w", raw.Start, err)
	}
	end, err := time.Parse(time.RFC3339, raw.End)
	if err != nil {
		return fmt.Errorf("obelisk state end %q: %w", raw.End, err)
	}
	s.Start, s.End, s.Text = start, end, raw.Text
	return nil
}

// strictDecode decodes exactly one JSON value into v, rejecting unknown
// object fields.
func strictDecode(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// ParseSchedule decodes schedule file bytes and validates them. Object
// members whose key begins with "_" are dropped before decoding, at any
// depth — JSON has no comments, and this is the agreed substitute for them.
// Every other unknown field is an error.
func ParseSchedule(data []byte) (*Schedule, error) {
	stripped, err := stripCommentKeys(data)
	if err != nil {
		return nil, fmt.Errorf("config: schedule: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(stripped))
	dec.DisallowUnknownFields()
	var s Schedule
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("config: schedule: %w", err)
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// LoadSchedule reads and parses the schedule file at path.
func LoadSchedule(path string) (*Schedule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read schedule file %q: %w", path, err)
	}
	s, err := ParseSchedule(data)
	if err != nil {
		return nil, fmt.Errorf("config: schedule file %q: %w", path, err)
	}
	return s, nil
}

// Validate enforces the schedule's structural rules: every window has
// end > start, each section is sorted by start and non-overlapping (gaps are
// fine), each chest period carries 1..10 items with non-zero ids that fit a
// u32 and quantities in 1..255, and obelisk texts are 1..489 UTF-16 units.
// Threshold arithmetic is deliberately NOT checked here: the ladder base is
// env (DSO_MAJULA_EVENT_LOCKOUT_COUNTER) and Config.Validate covers it
// together with the period count.
func (s *Schedule) Validate() error {
	for i, p := range s.Chest.Periods {
		if !p.End.After(p.Start) {
			return fmt.Errorf("config: schedule chest period %d: end must be after start", i)
		}
		if len(p.Items) == 0 || len(p.Items) > maxChestSlots {
			return fmt.Errorf("config: schedule chest period %d: must carry 1..%d items", i, maxChestSlots)
		}
		for j, it := range p.Items {
			if it.Item == 0 {
				return fmt.Errorf("config: schedule chest period %d item %d: item must not be 0", i, j)
			}
			// The lot row's id field is a u32; reject oversized ids here rather
			// than let the builder truncate them silently.
			if it.Item > math.MaxUint32 {
				return fmt.Errorf("config: schedule chest period %d item %d: item %d does not fit a u32", i, j, it.Item)
			}
			if it.Quantity == 0 {
				return fmt.Errorf("config: schedule chest period %d item %d: quantity must not be 0", i, j)
			}
		}
		if i > 0 {
			prev := s.Chest.Periods[i-1]
			if p.Start.Before(prev.Start) {
				return fmt.Errorf("config: schedule chest periods are not sorted by start at %d", i)
			}
			if prev.End.After(p.Start) {
				return fmt.Errorf("config: schedule chest periods %d and %d overlap", i-1, i)
			}
		}
	}
	for i, st := range s.Obelisk.States {
		if !st.End.After(st.Start) {
			return fmt.Errorf("config: schedule obelisk state %d: end must be after start", i)
		}
		// UTF-16 units, not runes: the builder's cap is on the units its
		// UTF-16BE wire format carries, and an astral-plane rune costs two.
		if n := len(utf16.Encode([]rune(st.Text))); n < 1 || n > maxObeliskTextRunes {
			return fmt.Errorf("config: schedule obelisk state %d: text is %d UTF-16 units, want 1..%d "+
				"(the builder refuses oversize)", i, n, maxObeliskTextRunes)
		}
		if i > 0 {
			prev := s.Obelisk.States[i-1]
			if st.Start.Before(prev.Start) {
				return fmt.Errorf("config: schedule obelisk states are not sorted by start at %d", i)
			}
			if prev.End.After(st.Start) {
				return fmt.Errorf("config: schedule obelisk states %d and %d overlap", i-1, i)
			}
		}
	}
	return nil
}

// stripCommentKeys removes every object member whose key begins with "_", at
// any depth, so the strict decode rejects only fields that are not comments.
func stripCommentKeys(data []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("empty schedule")
	}
	switch trimmed[0] {
	case '{':
		var m map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &m); err != nil {
			return nil, err
		}
		out := make(map[string]json.RawMessage, len(m))
		for k, v := range m {
			if strings.HasPrefix(k, "_") {
				continue
			}
			sv, err := stripCommentKeys(v)
			if err != nil {
				return nil, err
			}
			out[k] = sv
		}
		return json.Marshal(out)
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return nil, err
		}
		for i, v := range arr {
			sv, err := stripCommentKeys(v)
			if err != nil {
				return nil, err
			}
			arr[i] = sv
		}
		return json.Marshal(arr)
	default:
		return trimmed, nil
	}
}
