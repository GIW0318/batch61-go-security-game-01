package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// PackageHookGate owns package admission records, hook approvals and hook
// execution results.
type PackageHookGate struct {
	cfg HookGateConfig
	now time.Time
	mu  sync.Mutex
}

// NewPackageHookGate builds an empty gate with the given sandbox bounds.
func NewPackageHookGate(cfg HookGateConfig) *PackageHookGate {
	return &PackageHookGate{cfg: cfg}
}

// Config returns the bounds the gate was built with.
func (g *PackageHookGate) Config() HookGateConfig {
	return g.cfg
}

// SetNow moves the module clock used for approval issuance and expiry.
func (g *PackageHookGate) SetNow(now time.Time) {
	g.now = now
}

// BeginInstall registers one package version and its hook script fingerprint.
func (g *PackageHookGate) BeginInstall(pkg PackageID, scriptFingerprint string) (PackageState, error) {
	return PackageState{}, errNotImplemented
}

// ApproveHook records one absolute admission decision for a package.
func (g *PackageHookGate) ApproveHook(pkg PackageID, approver string, ttl time.Duration) (Approval, error) {
	return Approval{}, errNotImplemented
}

// RevokeApproval revokes the current approval of a package.
func (g *PackageHookGate) RevokeApproval(pkg PackageID) error {
	return errNotImplemented
}

// VerifyApproval checks that a package still has a valid approval matching its
// digest and script fingerprint.
func (g *PackageHookGate) VerifyApproval(pkg PackageID) error {
	return errNotImplemented
}

// RunHook checks the approval and runs one hook under the isolation policy.
func (g *PackageHookGate) RunHook(pkg PackageID, script HookScript) (HookRun, error) {
	return HookRun{}, errNotImplemented
}

// CompleteInstall marks a package installed after its hook succeeded.
func (g *PackageHookGate) CompleteInstall(pkg PackageID) error {
	return errNotImplemented
}

// LookupApproval returns the current approval of a package.
func (g *PackageHookGate) LookupApproval(pkg PackageID) (Approval, bool) {
	return Approval{}, false
}

// LookupPackage returns one registered package state.
func (g *PackageHookGate) LookupPackage(pkg PackageID) (PackageState, bool) {
	return PackageState{}, false
}

// Stats reports package, approval and execution counters.
func (g *PackageHookGate) Stats() HookStats {
	return HookStats{}
}

// Snapshot exports packages, approvals and counters.
func (g *PackageHookGate) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole gate state from a snapshot.
func (g *PackageHookGate) Restore(data []byte) error {
	return errNotImplemented
}
