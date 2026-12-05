package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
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
	mu  sync.RWMutex

	policies map[string]HostPolicy
}

// NewHstsPolicyArbiter builds an empty arbiter with the given preload lifetime.
func NewHstsPolicyArbiter(cfg HstsConfig) *HstsPolicyArbiter {
	return &HstsPolicyArbiter{
		cfg:      cfg,
		now:      time.Now(),
		policies: make(map[string]HostPolicy),
	}
}

// Config returns the limits the arbiter was built with.
func (a *HstsPolicyArbiter) Config() HstsConfig {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg
}

// SetNow moves the module clock used for policy expiry.
func (a *HstsPolicyArbiter) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

// Apply stores one policy header for a host guarded by the expected generation.
func (a *HstsPolicyArbiter) Apply(host string, header PolicyHeader, expectedGeneration int) (PolicyDecision, error) {
	normalized, err := normalizeHost(host)
	if err != nil || header.MaxAgeSeconds < 0 {
		return PolicyDecision{}, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	current, exists := a.policies[normalized]
	if (expectedGeneration == 0 && exists) ||
		(expectedGeneration != 0 && (!exists || expectedGeneration != current.Generation)) {
		decision := PolicyDecision{Host: normalized}
		if exists {
			decision.Generation = current.Generation
		}
		return decision, ErrStaleGeneration
	}

	decision := PolicyDecision{Host: normalized}
	if exists {
		decision.Generation = current.Generation
	}

	if header.MaxAgeSeconds == 0 {
		if exists && current.Preloaded {
			decision.Protected = true
			return decision, ErrPreloadProtected
		}
		if _, covered := a.coveringParentLocked(normalized); covered {
			decision.IgnoredCovered = true
			return decision, ErrCoveredByParent
		}
		if exists {
			delete(a.policies, normalized)
			decision.Generation = current.Generation + 1
		}
		decision.Applied = true
		return decision, nil
	}

	generation := 1
	preloaded := header.PreloadToken
	includeSubDomains := header.IncludeSubDomains
	if exists {
		generation = current.Generation + 1
		preloaded = current.Preloaded || header.PreloadToken
		if current.Preloaded {
			includeSubDomains = true
		}
	}

	updatedAt := a.now
	a.policies[normalized] = HostPolicy{
		Host:              normalized,
		MaxAgeSeconds:     header.MaxAgeSeconds,
		IncludeSubDomains: includeSubDomains,
		Preloaded:         preloaded,
		Generation:        generation,
		UpdatedAt:         updatedAt,
		ExpiresAt:         addSeconds(updatedAt, header.MaxAgeSeconds),
	}
	decision.Applied = true
	decision.Generation = generation
	return decision, nil
}

// Preload registers a host as preloaded with the configured lifetime.
func (a *HstsPolicyArbiter) Preload(host string) error {
	normalized, err := normalizeHost(host)
	if err != nil {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.cfg.PreloadMaxAgeSeconds < 0 {
		return ErrInvalidRequest
	}

	current, exists := a.policies[normalized]
	preloadAge := a.cfg.PreloadMaxAgeSeconds
	active := exists && policyActive(current, a.now)

	if exists && active && current.MaxAgeSeconds >= preloadAge {
		changed := !current.Preloaded || !current.IncludeSubDomains
		current.Preloaded = true
		current.IncludeSubDomains = true
		if changed {
			current.Generation++
		}
		a.policies[normalized] = current
		return nil
	}

	generation := 1
	if exists {
		generation = current.Generation + 1
	}
	updatedAt := a.now
	a.policies[normalized] = HostPolicy{
		Host:              normalized,
		MaxAgeSeconds:     preloadAge,
		IncludeSubDomains: true,
		Preloaded:         true,
		Generation:        generation,
		UpdatedAt:         updatedAt,
		ExpiresAt:         addSeconds(updatedAt, preloadAge),
	}
	return nil
}

// Lookup returns the active exact-host policy.
func (a *HstsPolicyArbiter) Lookup(host string) (HostPolicy, bool) {
	normalized, err := normalizeHost(host)
	if err != nil {
		return HostPolicy{}, false
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	policy, ok := a.policies[normalized]
	if !ok || !policyActive(policy, a.now) {
		return HostPolicy{}, false
	}
	return policy, true
}

// Effective returns the policy governing a host, including subdomain
// inheritance from an active ancestor.
func (a *HstsPolicyArbiter) Effective(host string) (HostPolicy, bool) {
	normalized, err := normalizeHost(host)
	if err != nil {
		return HostPolicy{}, false
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	var best HostPolicy
	found := false
	if exact, ok := a.policies[normalized]; ok && policyActive(exact, a.now) {
		best = exact
		found = true
	}

	for _, parent := range parentHosts(normalized) {
		policy, ok := a.policies[parent]
		if !ok || !policy.IncludeSubDomains || !policyActive(policy, a.now) {
			continue
		}
		if !found || policy.ExpiresAt.After(best.ExpiresAt) {
			best = policy
			found = true
		}
	}
	return best, found
}

// Clear removes one ordinary host policy guarded by the expected generation.
func (a *HstsPolicyArbiter) Clear(host string, expectedGeneration int) error {
	normalized, err := normalizeHost(host)
	if err != nil {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	policy, ok := a.policies[normalized]
	if !ok {
		return ErrPolicyNotFound
	}
	if policy.Preloaded {
		return ErrPreloadProtected
	}
	if expectedGeneration != policy.Generation {
		return ErrStaleGeneration
	}
	delete(a.policies, normalized)
	return nil
}

// Expire drops every policy whose lifetime already elapsed.
func (a *HstsPolicyArbiter) Expire() int {
	a.mu.Lock()
	defer a.mu.Unlock()

	removed := 0
	for host, policy := range a.policies {
		if !policyActive(policy, a.now) {
			delete(a.policies, host)
			removed++
		}
	}
	return removed
}

// Hosts returns every stored host in lexical order.
func (a *HstsPolicyArbiter) Hosts() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()

	hosts := make([]string, 0, len(a.policies))
	for host := range a.policies {
		hosts = append(hosts, host)
	}
	sort.Strings(hosts)
	return hosts
}

// Stats reports stored, preloaded, active and expired policy records.
func (a *HstsPolicyArbiter) Stats() HstsStats {
	a.mu.RLock()
	defer a.mu.RUnlock()

	stats := HstsStats{Hosts: len(a.policies)}
	for _, policy := range a.policies {
		if policy.Preloaded {
			stats.Preloaded++
		}
		if policyActive(policy, a.now) {
			stats.Active++
		} else {
			stats.Expired++
		}
	}
	return stats
}

// Snapshot exports the config, clock and every policy record.
func (a *HstsPolicyArbiter) Snapshot() ([]byte, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	hosts := make([]string, 0, len(a.policies))
	for host := range a.policies {
		hosts = append(hosts, host)
	}
	sort.Strings(hosts)

	records := make([]snapshotPolicy, 0, len(hosts))
	for _, host := range hosts {
		policy := a.policies[host]
		records = append(records, snapshotPolicy{
			Host:              policy.Host,
			MaxAgeSeconds:     policy.MaxAgeSeconds,
			IncludeSubDomains: policy.IncludeSubDomains,
			Preloaded:         policy.Preloaded,
			Generation:        policy.Generation,
			UpdatedAt:         policy.UpdatedAt,
			ExpiresAt:         policy.ExpiresAt,
		})
	}

	return json.Marshal(hstsSnapshot{
		Kind:     hstsSnapshotKind,
		Version:  hstsSnapshotVersion,
		Config:   a.cfg,
		Now:      a.now,
		Policies: records,
	})
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *HstsPolicyArbiter) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot hstsSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Kind != hstsSnapshotKind || snapshot.Version != hstsSnapshotVersion ||
		snapshot.Policies == nil {
		return ErrBadSnapshot
	}

	policies := make(map[string]HostPolicy, len(snapshot.Policies))
	for _, record := range snapshot.Policies {
		host, err := normalizeHost(record.Host)
		if err != nil || host != record.Host {
			return ErrBadSnapshot
		}
		if _, exists := policies[host]; exists {
			return ErrBadSnapshot
		}
		if record.Generation < 1 || record.MaxAgeSeconds < 0 {
			return ErrBadSnapshot
		}
		if !record.ExpiresAt.Equal(addSeconds(record.UpdatedAt, record.MaxAgeSeconds)) {
			return ErrBadSnapshot
		}
		policies[host] = HostPolicy{
			Host:              host,
			MaxAgeSeconds:     record.MaxAgeSeconds,
			IncludeSubDomains: record.IncludeSubDomains,
			Preloaded:         record.Preloaded,
			Generation:        record.Generation,
			UpdatedAt:         record.UpdatedAt,
			ExpiresAt:         record.ExpiresAt,
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = snapshot.Config
	a.now = snapshot.Now
	a.policies = policies
	return nil
}

const (
	hstsSnapshotKind    = "gsb/batch61-go-safety-net-08/HstsPolicyArbiter"
	hstsSnapshotVersion = 1
)

type snapshotPolicy struct {
	Host              string    `json:"host"`
	MaxAgeSeconds     int64     `json:"max_age_seconds"`
	IncludeSubDomains bool      `json:"include_subdomains"`
	Preloaded         bool      `json:"preloaded"`
	Generation        int       `json:"generation"`
	UpdatedAt         time.Time `json:"updated_at"`
	ExpiresAt         time.Time `json:"expires_at"`
}

type hstsSnapshot struct {
	Kind     string           `json:"kind"`
	Version  int              `json:"version"`
	Config   HstsConfig       `json:"config"`
	Now      time.Time        `json:"now"`
	Policies []snapshotPolicy `json:"policies"`
}

func normalizeHost(host string) (string, error) {
	if host == "" || strings.IndexFunc(host, unicode.IsSpace) >= 0 {
		return "", ErrInvalidRequest
	}
	normalized := strings.TrimRight(strings.ToLower(host), ".")
	if normalized == "" {
		return "", ErrInvalidRequest
	}
	return normalized, nil
}

func policyActive(policy HostPolicy, now time.Time) bool {
	return now.Before(policy.ExpiresAt)
}

func parentHosts(host string) []string {
	parents := make([]string, 0, strings.Count(host, "."))
	for {
		index := strings.IndexByte(host, '.')
		if index < 0 {
			break
		}
		host = host[index+1:]
		if host != "" {
			parents = append(parents, host)
		}
	}
	return parents
}

func (a *HstsPolicyArbiter) coveringParentLocked(host string) (HostPolicy, bool) {
	for _, parent := range parentHosts(host) {
		policy, ok := a.policies[parent]
		if ok && policy.IncludeSubDomains && policyActive(policy, a.now) {
			return policy, true
		}
	}
	return HostPolicy{}, false
}

func addSeconds(at time.Time, seconds int64) time.Time {
	if seconds <= 0 {
		return at
	}
	const maxDurationSeconds = int64((1<<63 - 1) / int64(time.Second))
	if seconds <= maxDurationSeconds {
		return at.Add(time.Duration(seconds) * time.Second)
	}
	days := seconds / (24 * 60 * 60)
	remainder := seconds % (24 * 60 * 60)
	return at.AddDate(0, 0, int(days)).Add(time.Duration(remainder) * time.Second)
}
