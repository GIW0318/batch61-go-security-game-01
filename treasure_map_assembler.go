package task

import (
	"encoding/json"
	"errors"
	"hash/fnv"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering scrolls, submitting fragments, solving
// coordinates and restoring a snapshot.
var (
	ErrInvalidConfig      = errors.New("invalid treasure config")
	ErrInvalidScroll      = errors.New("invalid scroll")
	ErrScrollExists       = errors.New("scroll already exists")
	ErrScrollNotFound     = errors.New("scroll not found")
	ErrInvalidFragment    = errors.New("invalid fragment")
	ErrFragmentOutOfRange = errors.New("fragment number out of range")
	ErrNotComplete        = errors.New("scroll is not complete")
	ErrSolveBudget        = errors.New("solve attempt budget exhausted")
	ErrSolveMismatch      = errors.New("fragment code does not match")
	ErrAlreadySolved      = errors.New("scroll already solved")
	ErrNotSolved          = errors.New("scroll is not solved")
	ErrAlreadyClaimed     = errors.New("scroll already claimed")
	ErrBadSnapshot        = errors.New("malformed treasure snapshot")
)

// ScrollState is the assembly state of one treasure scroll.
type ScrollState int

const (
	ScrollIncomplete ScrollState = iota
	ScrollComplete
	ScrollSolved
	ScrollClaimed
)

// Fragment is one collected piece of a treasure scroll.
type Fragment struct {
	ScrollID string
	Number   int
	SourceID string
	Rune     string
}

// ScrollInfo is the current public view of one scroll.
type ScrollInfo struct {
	ScrollID  string
	State     ScrollState
	Collected int
	Required  int
	X         int
	Y         int
	Attempts  int
}

// SolveResult is one successful coordinate solution.
type SolveResult struct {
	ScrollID string
	Checksum string
	X        int
	Y        int
	Attempts int
}

// TreasureConfig carries per-scroll fragment and solve attempt bounds.
type TreasureConfig struct {
	FragmentsPerScroll int
	MaxSolveAttempts   int
}

// TreasureStats reports scroll and fragment counts.
type TreasureStats struct {
	Scrolls       int
	Fragments     int
	Incomplete    int
	Complete      int
	Solved        int
	Claimed       int
	Duplicates    int
	SolveAttempts int
}

const (
	snapshotMagic   = "gsb/batch61-go-game-dev-15/treasure-map-assembler"
	snapshotVersion = 1
)

// scrollRecord is the mutable internal state of one registered scroll.
type scrollRecord struct {
	id         string
	required   int
	state      ScrollState
	fragments  map[int]Fragment
	collected  int
	duplicates int
	attempts   int
	x          int
	y          int
}

// TreasureMapAssembler owns scrolls, collected fragments, solve attempts and
// claimed state.
type TreasureMapAssembler struct {
	cfg     TreasureConfig
	mu      sync.Mutex
	scrolls map[string]*scrollRecord
}

// NewTreasureMapAssembler builds an empty assembler with the given bounds.
func NewTreasureMapAssembler(cfg TreasureConfig) *TreasureMapAssembler {
	return &TreasureMapAssembler{
		cfg:     cfg,
		scrolls: make(map[string]*scrollRecord),
	}
}

// Config returns the bounds the assembler was built with.
func (a *TreasureMapAssembler) Config() TreasureConfig {
	return a.cfg
}

func (a *TreasureMapAssembler) configValid() bool {
	return a.cfg.FragmentsPerScroll > 0 && a.cfg.MaxSolveAttempts > 0
}

// AddScroll registers one scroll and the number of fragments it needs.
func (a *TreasureMapAssembler) AddScroll(scrollID string, required int) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.configValid() {
		return ErrInvalidConfig
	}
	if scrollID == "" || required <= 0 || required > a.cfg.FragmentsPerScroll {
		return ErrInvalidScroll
	}
	if _, exists := a.scrolls[scrollID]; exists {
		return ErrScrollExists
	}
	a.scrolls[scrollID] = &scrollRecord{
		id:        scrollID,
		required:  required,
		state:     ScrollIncomplete,
		fragments: make(map[int]Fragment),
	}
	return nil
}

// Submit adds one fragment. Submitting an already collected number is
// idempotent and only records a duplicate exploration entry; the first
// source and rune for a number are always retained.
func (a *TreasureMapAssembler) Submit(fragment Fragment) (ScrollInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.configValid() {
		return ScrollInfo{}, ErrInvalidConfig
	}
	scroll, ok := a.scrolls[fragment.ScrollID]
	if !ok {
		return ScrollInfo{}, ErrScrollNotFound
	}
	if fragment.Number < 1 || fragment.Number > scroll.required {
		return ScrollInfo{}, ErrFragmentOutOfRange
	}
	if fragment.SourceID == "" || fragment.Rune == "" {
		return ScrollInfo{}, ErrInvalidFragment
	}

	if _, exists := scroll.fragments[fragment.Number]; exists {
		// Same number from any source: count the repeat but never recount
		// the collected total and never overwrite the first fragment.
		scroll.duplicates++
	} else {
		scroll.fragments[fragment.Number] = Fragment{
			ScrollID: fragment.ScrollID,
			Number:   fragment.Number,
			SourceID: fragment.SourceID,
			Rune:     fragment.Rune,
		}
		scroll.collected++
		if scroll.state == ScrollIncomplete && scroll.collected == scroll.required {
			scroll.state = ScrollComplete
		}
	}
	return a.scrollInfoLocked(scroll), nil
}

// Solve checks the ordered fragment code and computes the coordinates.
func (a *TreasureMapAssembler) Solve(scrollID string, code string) (SolveResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.configValid() {
		return SolveResult{}, ErrInvalidConfig
	}
	scroll, ok := a.scrolls[scrollID]
	if !ok {
		return SolveResult{}, ErrScrollNotFound
	}
	switch scroll.state {
	case ScrollClaimed:
		return SolveResult{}, ErrAlreadyClaimed
	case ScrollSolved:
		return SolveResult{}, ErrAlreadySolved
	case ScrollIncomplete:
		return SolveResult{}, ErrNotComplete
	}

	// A completed scroll with every allowed attempt consumed fails closed
	// without spending another attempt or touching its fragments.
	if scroll.attempts >= a.cfg.MaxSolveAttempts {
		return SolveResult{}, ErrSolveBudget
	}
	scroll.attempts++

	expected := a.orderedCodeLocked(scroll)
	if code != expected {
		return SolveResult{}, ErrSolveMismatch
	}

	x, y := deriveCoordinates(expected)
	scroll.state = ScrollSolved
	scroll.x = x
	scroll.y = y
	return SolveResult{
		ScrollID: scroll.id,
		Checksum: expected,
		X:        x,
		Y:        y,
		Attempts: scroll.attempts,
	}, nil
}

// Claim marks one solved scroll as claimed.
func (a *TreasureMapAssembler) Claim(scrollID string) (ScrollInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	scroll, ok := a.scrolls[scrollID]
	if !ok {
		return ScrollInfo{}, ErrScrollNotFound
	}
	switch scroll.state {
	case ScrollClaimed:
		return ScrollInfo{}, ErrAlreadyClaimed
	case ScrollSolved:
		scroll.state = ScrollClaimed
		return a.scrollInfoLocked(scroll), nil
	default:
		return ScrollInfo{}, ErrNotSolved
	}
}

// Scroll returns the current view of one scroll.
func (a *TreasureMapAssembler) Scroll(scrollID string) (ScrollInfo, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	scroll, ok := a.scrolls[scrollID]
	if !ok {
		return ScrollInfo{}, false
	}
	return a.scrollInfoLocked(scroll), true
}

// Fragments returns the collected fragments of one scroll ordered by number.
func (a *TreasureMapAssembler) Fragments(scrollID string) []Fragment {
	a.mu.Lock()
	defer a.mu.Unlock()

	scroll, ok := a.scrolls[scrollID]
	if !ok {
		return []Fragment{}
	}
	return sortedFragmentsLocked(scroll)
}

// Stats reports scroll states, fragment count and solve usage.
func (a *TreasureMapAssembler) Stats() TreasureStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := TreasureStats{Scrolls: len(a.scrolls)}
	for _, scroll := range a.scrolls {
		stats.Fragments += len(scroll.fragments)
		stats.Duplicates += scroll.duplicates
		stats.SolveAttempts += scroll.attempts
		switch scroll.state {
		case ScrollIncomplete:
			stats.Incomplete++
		case ScrollComplete:
			stats.Complete++
		case ScrollSolved:
			stats.Solved++
		case ScrollClaimed:
			stats.Claimed++
		}
	}
	return stats
}

// Reset clears every scroll, fragment and counter.
func (a *TreasureMapAssembler) Reset() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.scrolls = make(map[string]*scrollRecord)
	return nil
}

// snapshotEnvelope is the versioned, self-describing snapshot payload.
type snapshotEnvelope struct {
	Magic   string           `json:"magic"`
	Version int              `json:"version"`
	Scrolls []snapshotScroll `json:"scrolls"`
}

type snapshotScroll struct {
	ID         string      `json:"id"`
	Required   int         `json:"required"`
	State      ScrollState `json:"state"`
	Collected  int         `json:"collected"`
	Duplicates int         `json:"duplicates"`
	Attempts   int         `json:"attempts"`
	X          int         `json:"x"`
	Y          int         `json:"y"`
	Fragments  []Fragment  `json:"fragments"`
}

// Snapshot exports scrolls, fragments, solve attempts and claimed state.
func (a *TreasureMapAssembler) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	envelope := snapshotEnvelope{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Scrolls: make([]snapshotScroll, 0, len(a.scrolls)),
	}
	for _, scroll := range a.scrolls {
		envelope.Scrolls = append(envelope.Scrolls, snapshotScroll{
			ID:         scroll.id,
			Required:   scroll.required,
			State:      scroll.state,
			Collected:  scroll.collected,
			Duplicates: scroll.duplicates,
			Attempts:   scroll.attempts,
			X:          scroll.x,
			Y:          scroll.y,
			Fragments:  sortedFragmentsLocked(scroll),
		})
	}
	sort.Slice(envelope.Scrolls, func(i, j int) bool {
		return envelope.Scrolls[i].ID < envelope.Scrolls[j].ID
	})
	return json.Marshal(envelope)
}

// Restore replaces the assembler state from a snapshot. Any unreadable or
// inconsistent payload is rejected with ErrBadSnapshot and leaves the
// current state untouched.
func (a *TreasureMapAssembler) Restore(data []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	restored := make(map[string]*scrollRecord, len(envelope.Scrolls))
	for _, snap := range envelope.Scrolls {
		if err := validateSnapshotScroll(snap); err != nil {
			return ErrBadSnapshot
		}
		if _, exists := restored[snap.ID]; exists {
			return ErrBadSnapshot
		}
		scroll := &scrollRecord{
			id:         snap.ID,
			required:   snap.Required,
			state:      snap.State,
			collected:  snap.Collected,
			duplicates: snap.Duplicates,
			attempts:   snap.Attempts,
			x:          snap.X,
			y:          snap.Y,
			fragments:  make(map[int]Fragment, len(snap.Fragments)),
		}
		for _, fragment := range snap.Fragments {
			scroll.fragments[fragment.Number] = Fragment{
				ScrollID: snap.ID,
				Number:   fragment.Number,
				SourceID: fragment.SourceID,
				Rune:     fragment.Rune,
			}
		}
		restored[snap.ID] = scroll
	}

	a.scrolls = restored
	return nil
}

func validateSnapshotScroll(snap snapshotScroll) error {
	if snap.ID == "" || snap.Required <= 0 {
		return errors.New("invalid snapshot scroll")
	}
	if snap.State < ScrollIncomplete || snap.State > ScrollClaimed {
		return errors.New("invalid snapshot state")
	}
	if snap.Collected < 0 || snap.Duplicates < 0 || snap.Attempts < 0 {
		return errors.New("negative snapshot counter")
	}
	if snap.X < 0 || snap.X > 999 || snap.Y < 0 || snap.Y > 999 {
		return errors.New("snapshot coordinates out of range")
	}
	if snap.Collected > snap.Required || len(snap.Fragments) != snap.Collected {
		return errors.New("snapshot fragment count mismatch")
	}
	seen := make(map[int]struct{}, len(snap.Fragments))
	for _, fragment := range snap.Fragments {
		if fragment.Number < 1 || fragment.Number > snap.Required {
			return errors.New("snapshot fragment number out of range")
		}
		if fragment.SourceID == "" || fragment.Rune == "" {
			return errors.New("invalid snapshot fragment")
		}
		if _, duplicated := seen[fragment.Number]; duplicated {
			return errors.New("duplicated snapshot fragment number")
		}
		seen[fragment.Number] = struct{}{}
	}
	return nil
}

func (a *TreasureMapAssembler) scrollInfoLocked(scroll *scrollRecord) ScrollInfo {
	return ScrollInfo{
		ScrollID:  scroll.id,
		State:     scroll.state,
		Collected: scroll.collected,
		Required:  scroll.required,
		X:         scroll.x,
		Y:         scroll.y,
		Attempts:  scroll.attempts,
	}
}

func sortedFragmentsLocked(scroll *scrollRecord) []Fragment {
	fragments := make([]Fragment, 0, len(scroll.fragments))
	for _, fragment := range scroll.fragments {
		fragments = append(fragments, fragment)
	}
	sort.Slice(fragments, func(i, j int) bool {
		return fragments[i].Number < fragments[j].Number
	})
	return fragments
}

// orderedCodeLocked concatenates runes in ascending fragment-number order.
// The caller must hold a.mu.
func (a *TreasureMapAssembler) orderedCodeLocked(scroll *scrollRecord) string {
	fragments := sortedFragmentsLocked(scroll)
	var builder strings.Builder
	builder.Grow(len(fragments))
	for _, fragment := range fragments {
		builder.WriteString(fragment.Rune)
	}
	return builder.String()
}

// deriveCoordinates deterministically maps the solved code to coordinates
// in the inclusive 0..999 range.
func deriveCoordinates(code string) (int, int) {
	first := fnv.New64a()
	_, _ = first.Write([]byte(code))
	x := int(first.Sum64() % 1000)

	second := fnv.New64a()
	_, _ = second.Write([]byte("treasure-map-y\x00"))
	_, _ = second.Write([]byte(code))
	y := int(second.Sum64() % 1000)
	return x, y
}
