package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while applying and clearing host policies.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrStaleGeneration  = errors.New("stale policy generation")
	ErrCoveredByParent  = errors.New("host covered by parent policy")
	ErrPreloadProtected = errors.New("preloaded policy cannot be cleared")
	ErrPolicyNotFound   = errors.New("policy not found")
	ErrBadSnapshot      = errors.New("malformed policy snapshot")
)

// HstsConfig carries the lifetime given to preloaded hosts.
type HstsConfig struct {
	PreloadMaxAgeSeconds int64
}

// PolicyHeader is one policy statement received for a host.
type PolicyHeader struct {
	MaxAgeSeconds     int64
	IncludeSubDomains bool
	PreloadToken      bool
}

// PolicyDecision reports whether a policy write took effect.
type PolicyDecision struct {
	Host           string
	Applied        bool
	IgnoredCovered bool
	Protected      bool
	Generation     int
}

// HostPolicy is one stored policy record.
type HostPolicy struct {
	Host              string
	MaxAgeSeconds     int64
	IncludeSubDomains bool
	Preloaded         bool
	Generation        int
	UpdatedAt         time.Time
	ExpiresAt         time.Time
}

// HstsStats reports the stored policy records.
type HstsStats struct {
	Hosts     int
	Preloaded int
	Active    int
	Expired   int
}

// HstsPolicyArbiter owns host policy records, preload marks and the
// subdomain inheritance rules derived from them.
type HstsPolicyArbiter struct {
	cfg HstsConfig
	now time.Time
	mu  sync.Mutex
}

// NewHstsPolicyArbiter builds an empty arbiter with the given preload lifetime.
func NewHstsPolicyArbiter(cfg HstsConfig) *HstsPolicyArbiter {
	return &HstsPolicyArbiter{cfg: cfg}
}

// Config returns the limits the arbiter was built with.
func (a *HstsPolicyArbiter) Config() HstsConfig {
	return a.cfg
}

// SetNow moves the module clock used for policy expiry.
func (a *HstsPolicyArbiter) SetNow(now time.Time) {
	a.now = now
}

// Apply stores one policy header for a host guarded by the expected generation.
func (a *HstsPolicyArbiter) Apply(host string, header PolicyHeader, expectedGeneration int) (PolicyDecision, error) {
	return PolicyDecision{}, errNotImplemented
}

// Preload registers a host as preloaded with the configured lifetime.
func (a *HstsPolicyArbiter) Preload(host string) error {
	return errNotImplemented
}

// Lookup returns the active exact-host policy.
func (a *HstsPolicyArbiter) Lookup(host string) (HostPolicy, bool) {
	return HostPolicy{}, false
}

// Effective returns the policy governing a host, including subdomain
// inheritance from an active ancestor.
func (a *HstsPolicyArbiter) Effective(host string) (HostPolicy, bool) {
	return HostPolicy{}, false
}

// Clear removes one ordinary host policy guarded by the expected generation.
func (a *HstsPolicyArbiter) Clear(host string, expectedGeneration int) error {
	return errNotImplemented
}

// Expire drops every policy whose lifetime already elapsed.
func (a *HstsPolicyArbiter) Expire() int {
	return 0
}

// Hosts returns every stored host in lexical order.
func (a *HstsPolicyArbiter) Hosts() []string {
	return nil
}

// Stats reports stored, preloaded, active and expired policy records.
func (a *HstsPolicyArbiter) Stats() HstsStats {
	return HstsStats{}
}

// Snapshot exports the config, clock and every policy record.
func (a *HstsPolicyArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *HstsPolicyArbiter) Restore(data []byte) error {
	return errNotImplemented
}
