package task

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Errors reported while admitting install hooks, running them in isolation
// and finishing an install.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrPackageExists    = errors.New("package already registered")
	ErrPackageNotFound  = errors.New("package not registered")
	ErrPackageInstalled = errors.New("package already installed")
	ErrAlreadyApproved  = errors.New("hook already approved")
	ErrApprovalRequired = errors.New("hook approval required")
	ErrApprovalExpired  = errors.New("hook approval expired")
	ErrApprovalRevoked  = errors.New("hook approval revoked")
	ErrApprovalNotFound = errors.New("hook approval not found")
	ErrDigestMismatch   = errors.New("package digest mismatch")
	ErrScriptMismatch   = errors.New("hook script fingerprint mismatch")
	ErrSandboxViolation = errors.New("hook sandbox violation")
	ErrEnvMismatch      = errors.New("hook environment mismatch")
	ErrBudgetExceeded   = errors.New("hook execution budget exceeded")
	ErrHookNotRun       = errors.New("hook has not run")
	ErrHookAlreadyRan   = errors.New("hook already ran")
	ErrBadSnapshot      = errors.New("malformed package hook snapshot")
)

// Lifecycle states of one package version.
const (
	statePending   = "pending"
	stateApproved  = "approved"
	stateInstalled = "installed"
)

const (
	snapshotMagic   = "gsb-batch61-go-safety-vuln-08-package-hook-gate"
	snapshotVersion = 1
)

// HookGateConfig carries the sandbox temp root and the hook execution budget.
type HookGateConfig struct {
	TempRoot       string
	MaxDuration    time.Duration
	MaxOutputBytes int
}

// PackageID identifies one package version and the directory its files live
// in.
type PackageID struct {
	Name    string
	Version string
	Digest  string
	RootDir string
}

// PackageState is the admission state of one package version.
type PackageState struct {
	Package           PackageID
	State             string
	ScriptFingerprint string
	HookRan           bool
}

// HookScript describes one install hook and the isolation it asks for.
type HookScript struct {
	Fingerprint string
	WorkDir     string
	DeclaredEnv map[string]string
	Env         map[string]string
	Network     bool
	WritePaths  []string
	Duration    time.Duration
	Output      string
}

// Approval is one absolute admission decision bound to a package digest and a
// script fingerprint.
type Approval struct {
	PackageName    string
	PackageVersion string
	Digest         string
	Fingerprint    string
	Approver       string
	IssuedAt       time.Time
	ExpiresAt      time.Time
	Revoked        bool
}

// HookRun is the result of one isolated hook execution.
type HookRun struct {
	PackageName    string
	PackageVersion string
	Success        bool
	Output         string
	Duration       time.Duration
}

// HookStats reports package, approval and execution counters.
type HookStats struct {
	Packages         int
	Pending          int
	Approved         int
	Installed        int
	HookRuns         int
	HookFailures     int
	ExpiredApprovals int
}

// packageRecord is the mutable admission record of one (Name, Version).
type packageRecord struct {
	pkg         PackageID
	fingerprint string
	state       string
	hookRan     bool
	approval    *Approval
}

func (r *packageRecord) stateView() PackageState {
	return PackageState{
		Package:           r.pkg,
		State:             r.state,
		ScriptFingerprint: r.fingerprint,
		HookRan:           r.hookRan,
	}
}

// PackageHookGate owns package admission records, hook approvals and hook
// execution results. All mutable state is guarded by mu so that the
// digest/fingerprint binding, the executed flag and the lifecycle
// transitions are always updated atomically.
type PackageHookGate struct {
	cfg      HookGateConfig
	now      time.Time
	mu       sync.Mutex
	packages map[PackageID]*packageRecord // exact registered identity
	versions map[string]*packageRecord    // name + NUL + version -> record
	counters HookStats
}

// NewPackageHookGate builds an empty gate with the given sandbox bounds.
func NewPackageHookGate(cfg HookGateConfig) *PackageHookGate {
	return &PackageHookGate{
		cfg:      cfg,
		packages: make(map[PackageID]*packageRecord),
		versions: make(map[string]*packageRecord),
	}
}

// Config returns the bounds the gate was built with.
func (g *PackageHookGate) Config() HookGateConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetNow moves the module clock used for approval issuance and expiry.
func (g *PackageHookGate) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

func versionKey(name, version string) string {
	return name + "\x00" + version
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

// clockNow returns the injected logical clock, falling back to wall-clock
// time when no clock was ever installed.
func (g *PackageHookGate) clockNow() time.Time {
	if g.now.IsZero() {
		return time.Now()
	}
	return g.now
}

// approvalActive reports whether an approval is currently usable: it exists,
// has not been revoked and its absolute expiry instant has not been reached
// (the expiry instant itself is already expired).
func approvalActive(approval *Approval, now time.Time) bool {
	return approval != nil && !approval.Revoked && now.Before(approval.ExpiresAt)
}

// pathWithinRoot reports whether target is lexically inside root. The
// comparison is done on cleaned absolute-ish paths so that traversal
// segments such as root/../outside and sibling prefixes are rejected.
func pathWithinRoot(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	rootClean := filepath.Clean(root)
	targetClean := filepath.Clean(target)
	rel, err := filepath.Rel(rootClean, targetClean)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !filepath.IsAbs(rel)
}

// checkSandbox enforces the isolation policy: no declared network access and
// every working directory / write path must live inside the configured temp
// root. Writing into the package's own RootDir is rejected because that
// directory is outside the temp root.
func checkSandbox(tempRoot string, script HookScript) error {
	if script.Network {
		return ErrSandboxViolation
	}
	if !pathWithinRoot(tempRoot, script.WorkDir) {
		return ErrSandboxViolation
	}
	for _, writePath := range script.WritePaths {
		if !pathWithinRoot(tempRoot, writePath) {
			return ErrSandboxViolation
		}
	}
	return nil
}

// envsEqual requires the declared and actual environments to match key by
// key and value exactly: an extra or missing key is a mismatch.
func envsEqual(declared, actual map[string]string) bool {
	if len(declared) != len(actual) {
		return false
	}
	for key, expected := range declared {
		got, ok := actual[key]
		if !ok || got != expected {
			return false
		}
	}
	return true
}

// BeginInstall registers one package version and its hook script fingerprint.
func (g *PackageHookGate) BeginInstall(pkg PackageID, scriptFingerprint string) (PackageState, error) {
	if isBlank(pkg.Name) || isBlank(pkg.Version) || isBlank(pkg.Digest) ||
		isBlank(pkg.RootDir) || isBlank(scriptFingerprint) {
		return PackageState{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	key := versionKey(pkg.Name, pkg.Version)
	if existing := g.versions[key]; existing != nil {
		// A finished install is a terminal state: re-registering the same
		// version is rejected regardless of the presented identity.
		if existing.state == stateInstalled {
			return PackageState{}, ErrPackageInstalled
		}
		// Identical identity and fingerprint is an idempotent replay.
		if existing.pkg == pkg && existing.fingerprint == scriptFingerprint {
			return existing.stateView(), nil
		}
		// Any drift in digest, root directory or script fingerprint means
		// the registered version has changed identity.
		return PackageState{}, ErrPackageExists
	}

	record := &packageRecord{
		pkg:         pkg,
		fingerprint: scriptFingerprint,
		state:       statePending,
	}
	g.versions[key] = record
	g.packages[pkg] = record
	return record.stateView(), nil
}

// ApproveHook records one absolute admission decision for a package. The
// approval is atomically bound to the registered digest and script
// fingerprint and carries an absolute expiry instant.
func (g *PackageHookGate) ApproveHook(pkg PackageID, approver string, ttl time.Duration) (Approval, error) {
	if isBlank(approver) || ttl <= 0 {
		return Approval{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.versions[versionKey(pkg.Name, pkg.Version)]
	if record == nil {
		return Approval{}, ErrPackageNotFound
	}

	now := g.clockNow()
	if approvalActive(record.approval, now) {
		return Approval{}, ErrAlreadyApproved
	}

	approval := Approval{
		PackageName:    record.pkg.Name,
		PackageVersion: record.pkg.Version,
		Digest:         record.pkg.Digest,
		Fingerprint:    record.fingerprint,
		Approver:       approver,
		IssuedAt:       now,
		ExpiresAt:      now.Add(ttl),
		Revoked:        false,
	}
	record.approval = &approval
	if record.state == statePending {
		record.state = stateApproved
	}
	return approval, nil
}

// RevokeApproval revokes the current live approval of a package. A package
// without an approval, or whose approval is already revoked, reports
// ErrApprovalNotFound.
func (g *PackageHookGate) RevokeApproval(pkg PackageID) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.versions[versionKey(pkg.Name, pkg.Version)]
	if record == nil || record.approval == nil || record.approval.Revoked {
		return ErrApprovalNotFound
	}
	record.approval.Revoked = true
	return nil
}

// verifyLocked runs the ordered approval check: existence, revocation,
// absolute expiry, digest binding and script fingerprint binding. The
// caller must hold g.mu. claimDigest/claimFingerprint are the identities
// presented by the caller; the approval was bound to the registered ones.
func (g *PackageHookGate) verifyLocked(record *packageRecord, claimDigest, claimFingerprint string) error {
	approval := record.approval
	if approval == nil {
		return ErrApprovalRequired
	}
	if approval.Revoked {
		return ErrApprovalRevoked
	}
	if !g.clockNow().Before(approval.ExpiresAt) {
		g.counters.ExpiredApprovals++
		return ErrApprovalExpired
	}
	if claimDigest != approval.Digest {
		return ErrDigestMismatch
	}
	if claimFingerprint != approval.Fingerprint {
		return ErrScriptMismatch
	}
	return nil

}

// VerifyApproval checks that a package still has a valid approval matching
// its digest and registered script fingerprint.
func (g *PackageHookGate) VerifyApproval(pkg PackageID) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.versions[versionKey(pkg.Name, pkg.Version)]
	if record == nil {
		return ErrApprovalRequired
	}
	return g.verifyLocked(record, pkg.Digest, record.fingerprint)
}

// RunHook checks the approval and runs one hook under the isolation policy.
// The execution is simulated from the script description: its declared
// duration and output are capped by the gate budget, and only a fully
// accepted run flips the executed marker and counts a success.
func (g *PackageHookGate) RunHook(pkg PackageID, script HookScript) (HookRun, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.versions[versionKey(pkg.Name, pkg.Version)]
	if record == nil {
		return HookRun{}, ErrPackageNotFound
	}
	if record.state == stateInstalled {
		return HookRun{}, ErrPackageInstalled
	}
	if record.hookRan {
		return HookRun{}, ErrHookAlreadyRan
	}
	if err := g.verifyLocked(record, pkg.Digest, script.Fingerprint); err != nil {
		return HookRun{}, err
	}

	if err := checkSandbox(g.cfg.TempRoot, script); err != nil {
		g.counters.HookFailures++
		return HookRun{}, err
	}
	if !envsEqual(script.DeclaredEnv, script.Env) {
		g.counters.HookFailures++
		return HookRun{}, ErrEnvMismatch
	}
	if script.Duration > g.cfg.MaxDuration || len(script.Output) > g.cfg.MaxOutputBytes {
		// Fail closed: no success record and the executed marker stays unset.
		g.counters.HookFailures++
		return HookRun{}, ErrBudgetExceeded
	}

	record.hookRan = true
	g.counters.HookRuns++
	return HookRun{
		PackageName:    record.pkg.Name,
		PackageVersion: record.pkg.Version,
		Success:        true,
		Output:         script.Output,
		Duration:       script.Duration,
	}, nil
}

// CompleteInstall marks a package installed after its hook succeeded.
func (g *PackageHookGate) CompleteInstall(pkg PackageID) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.versions[versionKey(pkg.Name, pkg.Version)]
	if record == nil {
		return ErrPackageNotFound
	}
	if record.state == stateInstalled {
		return ErrPackageInstalled
	}
	if !record.hookRan {
		return ErrHookNotRun
	}
	record.state = stateInstalled
	return nil
}

// LookupApproval returns the current approval of a package version.
func (g *PackageHookGate) LookupApproval(pkg PackageID) (Approval, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.versions[versionKey(pkg.Name, pkg.Version)]
	if record == nil || record.approval == nil {
		return Approval{}, false
	}
	return *record.approval, true
}

// LookupPackage returns one registered package state. The lookup is exact
// over the full PackageID identity, so a presentation carrying a changed
// digest or root directory does not resolve to the registered record.
func (g *PackageHookGate) LookupPackage(pkg PackageID) (PackageState, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.packages[pkg]
	if record == nil {
		return PackageState{}, false
	}
	return record.stateView(), true
}

// Stats reports package, approval and execution counters. The inventory
// buckets are derived from the current lifecycle state; the execution and
// expiry counters are cumulative.
func (g *PackageHookGate) Stats() HookStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.statsLocked()
}

func (g *PackageHookGate) statsLocked() HookStats {
	stats := g.counters
	for _, record := range g.versions {
		stats.Packages++
		switch record.state {
		case statePending:
			stats.Pending++
		case stateApproved:
			stats.Approved++
		case stateInstalled:
			stats.Installed++
		}
	}
	return stats
}

// snapshotEnvelope is the versioned, self-describing snapshot payload.
type snapshotEnvelope struct {
	Format  string           `json:"format"`
	Version int              `json:"version"`
	Now     time.Time        `json:"now"`
	Config  HookGateConfig   `json:"config"`
	Stats   HookStats        `json:"stats"`
	Records []snapshotRecord `json:"records"`
}

type snapshotRecord struct {
	Package     PackageID `json:"package"`
	Fingerprint string    `json:"fingerprint"`
	State       string    `json:"state"`
	HookRan     bool      `json:"hook_ran"`
	Approval    *Approval `json:"approval,omitempty"`
}

// Snapshot exports packages, fingerprints, approvals (including absolute
// expiry and revocation flags), the executed marker and counters.
func (g *PackageHookGate) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	envelope := snapshotEnvelope{
		Format:  snapshotMagic,
		Version: snapshotVersion,
		Now:     g.now,
		Config:  g.cfg,
		Stats:   g.statsLocked(),
	}
	for _, record := range g.versions {
		item := snapshotRecord{
			Package:     record.pkg,
			Fingerprint: record.fingerprint,
			State:       record.state,
			HookRan:     record.hookRan,
		}
		if record.approval != nil {
			approval := *record.approval
			item.Approval = &approval
		}
		envelope.Records = append(envelope.Records, item)
	}
	return json.Marshal(envelope)
}

// Restore replaces the whole gate state from a snapshot. An empty or
// unrecognized payload is rejected with ErrBadSnapshot; validation and
// reconstruction happen before the live state is swapped, so a rejected
// restore leaves the existing state untouched.
func (g *PackageHookGate) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Format != snapshotMagic || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	newVersions := make(map[string]*packageRecord, len(envelope.Records))
	newPackages := make(map[PackageID]*packageRecord, len(envelope.Records))
	for _, item := range envelope.Records {
		pkg := item.Package
		if isBlank(pkg.Name) || isBlank(pkg.Version) || isBlank(pkg.Digest) ||
			isBlank(pkg.RootDir) || isBlank(item.Fingerprint) {
			return ErrBadSnapshot
		}
		switch item.State {
		case statePending, stateApproved, stateInstalled:
		default:
			return ErrBadSnapshot
		}
		key := versionKey(pkg.Name, pkg.Version)
		if _, exists := newVersions[key]; exists {
			return ErrBadSnapshot
		}

		record := &packageRecord{
			pkg:         pkg,
			fingerprint: item.Fingerprint,
			state:       item.State,
			hookRan:     item.HookRan,
		}
		if item.Approval != nil {
			approval := *item.Approval
			if approval.PackageName != pkg.Name || approval.PackageVersion != pkg.Version {
				return ErrBadSnapshot
			}
			record.approval = &approval
		}
		newVersions[key] = record
		newPackages[pkg] = record
	}

	g.mu.Lock()
	g.cfg = envelope.Config
	g.now = envelope.Now
	g.versions = newVersions
	g.packages = newPackages
	g.counters = HookStats{
		HookRuns:         envelope.Stats.HookRuns,
		HookFailures:     envelope.Stats.HookFailures,
		ExpiredApprovals: envelope.Stats.ExpiredApprovals,
	}
	g.mu.Unlock()
	return nil
}
