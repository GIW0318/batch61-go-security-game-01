package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// TreasureMapAssembler owns scrolls, collected fragments, solve attempts and
// claimed state.
type TreasureMapAssembler struct {
	cfg TreasureConfig
	mu  sync.Mutex
}

// NewTreasureMapAssembler builds an empty assembler with the given bounds.
func NewTreasureMapAssembler(cfg TreasureConfig) *TreasureMapAssembler {
	return &TreasureMapAssembler{cfg: cfg}
}

// Config returns the bounds the assembler was built with.
func (a *TreasureMapAssembler) Config() TreasureConfig {
	return a.cfg
}

// AddScroll registers one scroll and the number of fragments it needs.
func (a *TreasureMapAssembler) AddScroll(scrollID string, required int) error {
	return errNotImplemented
}

// Submit adds one fragment. Submitting an already collected number is
// idempotent and only records a duplicate exploration entry.
func (a *TreasureMapAssembler) Submit(fragment Fragment) (ScrollInfo, error) {
	return ScrollInfo{}, errNotImplemented
}

// Solve checks the ordered fragment code and computes the coordinates.
func (a *TreasureMapAssembler) Solve(scrollID string, code string) (SolveResult, error) {
	return SolveResult{}, errNotImplemented
}

// Claim marks one solved scroll as claimed.
func (a *TreasureMapAssembler) Claim(scrollID string) (ScrollInfo, error) {
	return ScrollInfo{}, errNotImplemented
}

// Scroll returns the current view of one scroll.
func (a *TreasureMapAssembler) Scroll(scrollID string) (ScrollInfo, bool) {
	return ScrollInfo{}, false
}

// Fragments returns the collected fragments of one scroll ordered by number.
func (a *TreasureMapAssembler) Fragments(scrollID string) []Fragment {
	return nil
}

// Stats reports scroll states, fragment count and solve usage.
func (a *TreasureMapAssembler) Stats() TreasureStats {
	return TreasureStats{}
}

// Reset clears every scroll, fragment and counter.
func (a *TreasureMapAssembler) Reset() error {
	return errNotImplemented
}

// Snapshot exports scrolls, fragments, solve attempts and claimed state.
func (a *TreasureMapAssembler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the assembler state from a snapshot.
func (a *TreasureMapAssembler) Restore(data []byte) error {
	return errNotImplemented
}
