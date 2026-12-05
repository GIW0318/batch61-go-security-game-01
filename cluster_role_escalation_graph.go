package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while building roles and evaluating reachable grants.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrRoleExists      = errors.New("role already exists")
	ErrRoleNotFound    = errors.New("role not found")
	ErrRoleNotDraft    = errors.New("role is not a draft")
	ErrRoleNotActive   = errors.New("role is not active")
	ErrRoleRetired     = errors.New("role already retired")
	ErrRuleInvalid     = errors.New("rule is invalid")
	ErrBindingNotFound = errors.New("binding not found")
	ErrMemberNotFound  = errors.New("group member not found")
	ErrGraphBudget     = errors.New("graph traversal budget exhausted")
	ErrBadSnapshot     = errors.New("malformed escalation graph snapshot")
)

const (
	roleDraft   = "draft"
	roleActive  = "active"
	roleRetired = "retired"

	snapshotFormat  = "gsb.cluster-role-escalation-graph"
	snapshotVersion = 1
)

// GraphConfig carries the traversal budget and the returned path cap. A
// non-positive value means no bound.
type GraphConfig struct {
	MaxVisited int
	MaxPaths   int
}

// Rule is one set of verbs over a set of resources.
type Rule struct {
	Verbs     []string
	Resources []string
}

// Role is one role together with its labels, aggregation labels and rules.
type Role struct {
	ID                string
	State             string
	Labels            []string
	AggregationLabels []string
	Rules             []Rule
	Revision          int
}

// EscalationPath is one deterministic path from the subject to a rule that
// grants a governance capability.
type EscalationPath struct {
	SubjectID string
	Roles     []string
	Verb      string
	Resource  string
	ViaGroup  bool
}

// Verdict is the result of one subject evaluation.
type Verdict struct {
	SubjectID     string
	Privileged    bool
	Paths         []EscalationPath
	Truncated     bool
	GraphRevision int
}

// GraphStats reports role, binding, group and evaluation counters.
type GraphStats struct {
	Roles        int
	ActiveRoles  int
	Bindings     int
	GroupMembers int
	Evaluations  int
	Privileged   int
	CacheHits    int
}

// ClusterRoleEscalationGraph owns roles, bindings, group membership and the
// subject evaluation cache.
type ClusterRoleEscalationGraph struct {
	cfg GraphConfig
	mu  sync.Mutex

	roles         map[string]*Role
	bindings      map[string]map[string]struct{}
	groupMembers  map[string]map[string]struct{}
	graphRevision int
	stats         GraphStats
	verdicts      map[string]Verdict
}

// NewClusterRoleEscalationGraph builds an empty graph with the given bounds.
func NewClusterRoleEscalationGraph(cfg GraphConfig) *ClusterRoleEscalationGraph {
	return &ClusterRoleEscalationGraph{
		cfg:          cfg,
		roles:        make(map[string]*Role),
		bindings:     make(map[string]map[string]struct{}),
		groupMembers: make(map[string]map[string]struct{}),
		verdicts:     make(map[string]Verdict),
	}
}

// Config returns the bounds the graph was built with.
func (g *ClusterRoleEscalationGraph) Config() GraphConfig {
	return g.cfg
}

// CreateRole registers one role in the draft state at revision one.
func (g *ClusterRoleEscalationGraph) CreateRole(roleID string) error {
	if isBlank(roleID) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.roles[roleID]; ok {
		return ErrRoleExists
	}
	g.roles[roleID] = &Role{ID: roleID, State: roleDraft, Revision: 1}
	g.invalidateLocked()
	return nil
}

// ActivateRole moves one draft role to the active state.
func (g *ClusterRoleEscalationGraph) ActivateRole(roleID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	role, ok := g.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	switch role.State {
	case roleDraft:
		role.State = roleActive
		g.invalidateLocked()
		return nil
	case roleActive:
		return ErrRoleNotDraft
	case roleRetired:
		return ErrRoleRetired
	default:
		return ErrInvalidRequest
	}
}

// RetireRole retires one active role and removes its bindings from evaluation.
func (g *ClusterRoleEscalationGraph) RetireRole(roleID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	role, ok := g.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	switch role.State {
	case roleActive:
		role.State = roleRetired
		g.invalidateLocked()
		return nil
	case roleDraft:
		return ErrRoleNotActive
	case roleRetired:
		return ErrRoleRetired
	default:
		return ErrInvalidRequest
	}
}

// LabelRole replaces the labels carried by one role.
func (g *ClusterRoleEscalationGraph) LabelRole(roleID string, labels []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	role, ok := g.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	if slicesEqual(role.Labels, labels) {
		return nil
	}
	role.Labels = cloneStrings(labels)
	g.invalidateLocked()
	return nil
}

// SetAggregation replaces the label selector used to aggregate other roles.
func (g *ClusterRoleEscalationGraph) SetAggregation(roleID string, labels []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	role, ok := g.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	if slicesEqual(role.AggregationLabels, labels) {
		return nil
	}
	role.AggregationLabels = cloneStrings(labels)
	g.invalidateLocked()
	return nil
}

// AddRule appends one rule to a role and advances the role revision.
func (g *ClusterRoleEscalationGraph) AddRule(roleID string, rule Rule) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	role, ok := g.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	if !validRule(rule) {
		return ErrRuleInvalid
	}
	if role.State == roleRetired {
		return ErrRoleRetired
	}
	role.Rules = append(role.Rules, cloneRule(rule))
	role.Revision++
	g.invalidateLocked()
	return nil
}

// Bind grants one role to a subject or to one group under the group prefix.
func (g *ClusterRoleEscalationGraph) Bind(subjectID, roleID string) error {
	if isBlank(subjectID) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	role, ok := g.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	if role.State != roleActive {
		return ErrRoleNotActive
	}
	roles, ok := g.bindings[subjectID]
	if !ok {
		roles = make(map[string]struct{})
		g.bindings[subjectID] = roles
	}
	if _, ok := roles[roleID]; ok {
		return nil
	}
	roles[roleID] = struct{}{}
	g.invalidateLocked()
	return nil
}

// Unbind removes one role grant from a subject or group.
func (g *ClusterRoleEscalationGraph) Unbind(subjectID, roleID string) error {
	if isBlank(subjectID) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	roles, ok := g.bindings[subjectID]
	if !ok {
		return ErrBindingNotFound
	}
	if _, ok := roles[roleID]; !ok {
		return ErrBindingNotFound
	}
	delete(roles, roleID)
	if len(roles) == 0 {
		delete(g.bindings, subjectID)
	}
	g.invalidateLocked()
	return nil
}

// AddGroupMember adds one subject, or a nested group, to a group.
func (g *ClusterRoleEscalationGraph) AddGroupMember(groupID, subjectID string) error {
	if !validGroupID(groupID) || isBlank(subjectID) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	members, ok := g.groupMembers[groupID]
	if !ok {
		members = make(map[string]struct{})
		g.groupMembers[groupID] = members
	}
	if _, ok := members[subjectID]; ok {
		return nil
	}
	members[subjectID] = struct{}{}
	g.invalidateLocked()
	return nil
}

// RemoveGroupMember removes one member from a group.
func (g *ClusterRoleEscalationGraph) RemoveGroupMember(groupID, subjectID string) error {
	if !validGroupID(groupID) || isBlank(subjectID) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	members, ok := g.groupMembers[groupID]
	if !ok {
		return ErrMemberNotFound
	}
	if _, ok := members[subjectID]; !ok {
		return ErrMemberNotFound
	}
	delete(members, subjectID)
	if len(members) == 0 {
		delete(g.groupMembers, groupID)
	}
	g.invalidateLocked()
	return nil
}

// ReviseRole advances the role revision and invalidates every cached verdict.
func (g *ClusterRoleEscalationGraph) ReviseRole(roleID string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	role, ok := g.roles[roleID]
	if !ok {
		return 0, ErrRoleNotFound
	}
	role.Revision++
	g.invalidateLocked()
	return role.Revision, nil
}

// Evaluate walks the bindings, group membership and aggregation edges of one
// subject and returns deterministic escalation paths.
func (g *ClusterRoleEscalationGraph) Evaluate(subjectID string) (Verdict, error) {
	if isBlank(subjectID) {
		return Verdict{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if cached, ok := g.verdicts[subjectID]; ok && cached.GraphRevision == g.graphRevision {
		g.stats.Evaluations++
		g.stats.CacheHits++
		if cached.Privileged {
			g.stats.Privileged++
		}
		return cloneVerdict(cached), nil
	}

	roots, err := g.reachableRootsLocked(subjectID)
	if err != nil {
		return Verdict{}, err
	}
	ctx := &traversalContext{maxVisited: g.cfg.MaxVisited, visited: make(map[string]struct{})}
	for _, root := range roots {
		if err := ctx.visit(root.roleID); err != nil {
			return Verdict{}, err
		}
	}

	paths := make([]EscalationPath, 0)
	seenPaths := make(map[string]struct{})
	for _, root := range roots {
		chain := []string{root.roleID}
		chainSet := map[string]struct{}{root.roleID: {}}
		if err := g.walkRoleLocked(ctx, subjectID, root.roleID, root.viaGroup, chain, chainSet, seenPaths, &paths); err != nil {
			return Verdict{}, err
		}
	}

	sort.SliceStable(paths, func(i, j int) bool {
		return lessPath(paths[i], paths[j])
	})
	truncated := false
	if g.cfg.MaxPaths > 0 && len(paths) > g.cfg.MaxPaths {
		paths = paths[:g.cfg.MaxPaths]
		truncated = true
	}

	verdict := Verdict{
		SubjectID:     subjectID,
		Privileged:    len(paths) > 0,
		Paths:         paths,
		Truncated:     truncated,
		GraphRevision: g.graphRevision,
	}
	g.stats.Evaluations++
	if verdict.Privileged {
		g.stats.Privileged++
	}
	g.verdicts[subjectID] = cloneVerdict(verdict)
	return cloneVerdict(verdict), nil
}

// EffectiveRules returns the deduplicated rules reachable by one subject.
func (g *ClusterRoleEscalationGraph) EffectiveRules(subjectID string) ([]Rule, error) {
	if isBlank(subjectID) {
		return nil, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	roots, err := g.reachableRootsLocked(subjectID)
	if err != nil {
		return nil, err
	}
	ctx := &traversalContext{maxVisited: g.cfg.MaxVisited, visited: make(map[string]struct{})}
	for _, root := range roots {
		if err := ctx.visit(root.roleID); err != nil {
			return nil, err
		}
	}

	ordered := make([]string, 0, len(roots))
	seenRoles := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		ordered = append(ordered, root.roleID)
		seenRoles[root.roleID] = struct{}{}
	}

	// Breadth-first expansion keeps direct roles ahead of aggregated roles and
	// makes aggregation order independent of map iteration order.
	for head := 0; head < len(ordered); head++ {
		roleID := ordered[head]
		for _, candidate := range g.aggregationCandidatesLocked(roleID) {
			if _, ok := seenRoles[candidate]; ok {
				continue
			}
			if err := ctx.visit(candidate); err != nil {
				return nil, err
			}
			seenRoles[candidate] = struct{}{}
			ordered = append(ordered, candidate)
		}
	}

	rules := make([]Rule, 0)
	seenRules := make(map[string]struct{})
	for _, roleID := range ordered {
		role := g.roles[roleID]
		for _, rule := range role.Rules {
			key := ruleKey(rule)
			if _, ok := seenRules[key]; ok {
				continue
			}
			seenRules[key] = struct{}{}
			rules = append(rules, cloneRule(rule))
		}
	}
	return rules, nil
}

// LookupRole returns one role by identifier.
func (g *ClusterRoleEscalationGraph) LookupRole(roleID string) (Role, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	role, ok := g.roles[roleID]
	if !ok {
		return Role{}, false
	}
	return cloneRole(*role), true
}

// Stats reports role, binding, group and evaluation counters.
func (g *ClusterRoleEscalationGraph) Stats() GraphStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.statsLocked()
}

// Snapshot exports roles, bindings, group membership, revisions and counters.
func (g *ClusterRoleEscalationGraph) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	roleIDs := make([]string, 0, len(g.roles))
	for roleID := range g.roles {
		roleIDs = append(roleIDs, roleID)
	}
	sort.Strings(roleIDs)

	roles := make([]snapshotRole, 0, len(roleIDs))
	for _, roleID := range roleIDs {
		role := g.roles[roleID]
		rules := make([]Rule, 0, len(role.Rules))
		for _, rule := range role.Rules {
			rules = append(rules, cloneRule(rule))
		}
		roles = append(roles, snapshotRole{
			ID:                role.ID,
			State:             role.State,
			Labels:            cloneStrings(role.Labels),
			AggregationLabels: cloneStrings(role.AggregationLabels),
			Rules:             rules,
			Revision:          role.Revision,
		})
	}

	subjectIDs := make([]string, 0, len(g.bindings))
	for subjectID := range g.bindings {
		subjectIDs = append(subjectIDs, subjectID)
	}
	sort.Strings(subjectIDs)
	bindings := make([]snapshotBinding, 0, len(subjectIDs))
	for _, subjectID := range subjectIDs {
		roleIDs := sortedSetKeys(g.bindings[subjectID])
		bindings = append(bindings, snapshotBinding{SubjectID: subjectID, RoleIDs: roleIDs})
	}

	groupIDs := make([]string, 0, len(g.groupMembers))
	for groupID := range g.groupMembers {
		groupIDs = append(groupIDs, groupID)
	}
	sort.Strings(groupIDs)
	members := make([]snapshotGroup, 0, len(groupIDs))
	for _, groupID := range groupIDs {
		members = append(members, snapshotGroup{GroupID: groupID, Members: sortedSetKeys(g.groupMembers[groupID])})
	}

	payload := snapshotPayload{
		Format:        snapshotFormat,
		Version:       snapshotVersion,
		GraphRevision: g.graphRevision,
		Roles:         roles,
		Bindings:      bindings,
		GroupMembers:  members,
		Stats:         g.statsLocked(),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole graph state from a snapshot.
func (g *ClusterRoleEscalationGraph) Restore(data []byte) error {
	payload, roles, bindings, members, err := parseSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.roles = roles
	g.bindings = bindings
	g.groupMembers = members
	g.graphRevision = payload.GraphRevision
	g.stats = payload.Stats
	g.verdicts = make(map[string]Verdict)
	return nil
}

type traversalContext struct {
	visited    map[string]struct{}
	maxVisited int
}

func (c *traversalContext) visit(roleID string) error {
	if _, ok := c.visited[roleID]; ok {
		return nil
	}
	if c.maxVisited > 0 && len(c.visited)+1 > c.maxVisited {
		return ErrGraphBudget
	}
	c.visited[roleID] = struct{}{}
	return nil
}

type rootGrant struct {
	roleID   string
	viaGroup bool
}

func (g *ClusterRoleEscalationGraph) reachableRootsLocked(subjectID string) ([]rootGrant, error) {
	rootMap := make(map[string]bool)

	for roleID := range g.bindings[subjectID] {
		role, ok := g.roles[roleID]
		if ok && role.State == roleActive {
			rootMap[roleID] = false
		}
	}

	seenGroups := make(map[string]struct{})
	frontier := []string{subjectID}
	for head := 0; head < len(frontier); head++ {
		member := frontier[head]
		for _, groupID := range g.groupsContainingLocked(member) {
			if _, ok := seenGroups[groupID]; ok {
				continue
			}
			seenGroups[groupID] = struct{}{}
			frontier = append(frontier, groupID)
			for roleID := range g.bindings[groupID] {
				role, ok := g.roles[roleID]
				if !ok || role.State != roleActive {
					continue
				}
				if _, exists := rootMap[roleID]; !exists {
					rootMap[roleID] = true
				}
			}
		}
	}

	roleIDs := make([]string, 0, len(rootMap))
	for roleID := range rootMap {
		roleIDs = append(roleIDs, roleID)
	}
	sort.Strings(roleIDs)
	roots := make([]rootGrant, 0, len(roleIDs))
	for _, roleID := range roleIDs {
		roots = append(roots, rootGrant{roleID: roleID, viaGroup: rootMap[roleID]})
	}
	return roots, nil
}

func (g *ClusterRoleEscalationGraph) groupsContainingLocked(member string) []string {
	groups := make([]string, 0)
	for groupID, members := range g.groupMembers {
		if _, ok := members[member]; ok {
			groups = append(groups, groupID)
		}
	}
	sort.Strings(groups)
	return groups
}

func (g *ClusterRoleEscalationGraph) walkRoleLocked(
	ctx *traversalContext,
	subjectID string,
	roleID string,
	viaGroup bool,
	chain []string,
	chainSet map[string]struct{},
	seenPaths map[string]struct{},
	paths *[]EscalationPath,
) error {
	role := g.roles[roleID]
	if role == nil {
		return nil
	}
	for _, rule := range role.Rules {
		for _, verb := range rule.Verbs {
			if !escalationVerb(verb) {
				continue
			}
			for _, resource := range rule.Resources {
				if !escalationResource(resource) {
					continue
				}
				path := newEscalationPath(subjectID, chain, verb, resource, viaGroup)
				key := pathKey(path)
				if _, ok := seenPaths[key]; ok {
					continue
				}
				seenPaths[key] = struct{}{}
				*paths = append(*paths, path)
			}
		}
	}

	for _, candidate := range g.aggregationCandidatesLocked(roleID) {
		if _, ok := chainSet[candidate]; ok {
			continue
		}
		if err := ctx.visit(candidate); err != nil {
			return err
		}
		nextChain := make([]string, len(chain)+1)
		copy(nextChain, chain)
		nextChain[len(chain)] = candidate
		chainSet[candidate] = struct{}{}
		err := g.walkRoleLocked(ctx, subjectID, candidate, viaGroup, nextChain, chainSet, seenPaths, paths)
		delete(chainSet, candidate)
		if err != nil {
			return err
		}
	}
	return nil
}

func (g *ClusterRoleEscalationGraph) aggregationCandidatesLocked(roleID string) []string {
	role := g.roles[roleID]
	if role == nil || len(role.AggregationLabels) == 0 {
		return nil
	}
	ids := make([]string, 0)
	for id, candidate := range g.roles {
		if id == roleID || candidate.State != roleActive {
			continue
		}
		if labelsMatch(role.AggregationLabels, candidate.Labels) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func labelsMatch(selector, labels []string) bool {
	labelSet := make(map[string]struct{}, len(labels))
	for _, label := range labels {
		labelSet[label] = struct{}{}
	}
	for _, wanted := range selector {
		if _, ok := labelSet[wanted]; !ok {
			return false
		}
	}
	return len(selector) > 0
}

func escalationVerb(verb string) bool {
	switch strings.ToLower(strings.TrimSpace(verb)) {
	case "bind", "escalate", "impersonate", "*":
		return true
	default:
		return false
	}
}

func escalationResource(resource string) bool {
	resource = strings.ToLower(strings.TrimSpace(resource))
	if resource == "" {
		return false
	}
	if resource == "*" || strings.HasSuffix(resource, "/*") {
		return true
	}
	if i := strings.Index(resource, "/"); i >= 0 {
		if resource[:i] == "rbac.authorization.k8s.io" {
			resource = resource[i+1:]
		}
	}
	return governanceResource(resource)
}

func governanceResource(resource string) bool {
	switch resource {
	case "role", "roles", "clusterrole", "clusterroles",
		"rolebinding", "rolebindings", "clusterrolebinding", "clusterrolebindings":
		return true
	}
	for _, prefix := range []string{
		"role/", "roles/", "clusterrole/", "clusterroles/",
		"rolebinding/", "rolebindings/", "clusterrolebinding/", "clusterrolebindings/",
	} {
		if strings.HasPrefix(resource, prefix) {
			return true
		}
	}
	return false
}

func newEscalationPath(subjectID string, chain []string, verb, resource string, viaGroup bool) EscalationPath {
	roles := make([]string, len(chain))
	copy(roles, chain)
	return EscalationPath{
		SubjectID: subjectID,
		Roles:     roles,
		Verb:      verb,
		Resource:  resource,
		ViaGroup:  viaGroup,
	}
}

func pathKey(path EscalationPath) string {
	var b strings.Builder
	b.WriteString(path.SubjectID)
	b.WriteByte(0)
	for _, role := range path.Roles {
		b.WriteString(role)
		b.WriteByte(0)
	}
	b.WriteByte(1)
	b.WriteString(path.Verb)
	b.WriteByte(0)
	b.WriteString(path.Resource)
	b.WriteByte(0)
	if path.ViaGroup {
		b.WriteByte('1')
	} else {
		b.WriteByte('0')
	}
	return b.String()
}

func lessPath(a, b EscalationPath) bool {
	if len(a.Roles) != len(b.Roles) {
		return len(a.Roles) < len(b.Roles)
	}
	for i := range a.Roles {
		if a.Roles[i] != b.Roles[i] {
			return a.Roles[i] < b.Roles[i]
		}
	}
	if a.ViaGroup != b.ViaGroup {
		return !a.ViaGroup
	}
	if a.Verb != b.Verb {
		return a.Verb < b.Verb
	}
	return a.Resource < b.Resource
}

func (g *ClusterRoleEscalationGraph) statsLocked() GraphStats {
	stats := g.stats
	stats.Roles = len(g.roles)
	stats.ActiveRoles = 0
	for _, role := range g.roles {
		if role.State == roleActive {
			stats.ActiveRoles++
		}
	}
	stats.Bindings = 0
	for _, roles := range g.bindings {
		stats.Bindings += len(roles)
	}
	stats.GroupMembers = 0
	for _, members := range g.groupMembers {
		stats.GroupMembers += len(members)
	}
	return stats
}

func (g *ClusterRoleEscalationGraph) invalidateLocked() {
	g.graphRevision++
	g.verdicts = make(map[string]Verdict)
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func validGroupID(groupID string) bool {
	if !strings.HasPrefix(groupID, "group:") {
		return false
	}
	return !isBlank(strings.TrimPrefix(groupID, "group:"))
}

func validRule(rule Rule) bool {
	if len(rule.Verbs) == 0 || len(rule.Resources) == 0 {
		return false
	}
	for _, verb := range rule.Verbs {
		if isBlank(verb) {
			return false
		}
	}
	for _, resource := range rule.Resources {
		if isBlank(resource) {
			return false
		}
	}
	return true
}

func ruleKey(rule Rule) string {
	verbs := cloneStrings(rule.Verbs)
	resources := cloneStrings(rule.Resources)
	sort.Strings(verbs)
	sort.Strings(resources)
	return strings.Join(verbs, "\x00") + "\x01" + strings.Join(resources, "\x00")
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sortedSetKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func cloneRule(rule Rule) Rule {
	return Rule{Verbs: cloneStrings(rule.Verbs), Resources: cloneStrings(rule.Resources)}
}

func cloneRole(role Role) Role {
	out := role
	out.Labels = cloneStrings(role.Labels)
	out.AggregationLabels = cloneStrings(role.AggregationLabels)
	out.Rules = make([]Rule, len(role.Rules))
	for i, rule := range role.Rules {
		out.Rules[i] = cloneRule(rule)
	}
	return out
}

func cloneVerdict(verdict Verdict) Verdict {
	out := verdict
	if verdict.Paths == nil {
		out.Paths = nil
		return out
	}
	out.Paths = make([]EscalationPath, len(verdict.Paths))
	for i, path := range verdict.Paths {
		out.Paths[i] = path
		out.Paths[i].Roles = cloneStrings(path.Roles)
	}
	return out
}

type snapshotRole struct {
	ID                string   `json:"id"`
	State             string   `json:"state"`
	Labels            []string `json:"labels,omitempty"`
	AggregationLabels []string `json:"aggregation_labels,omitempty"`
	Rules             []Rule   `json:"rules,omitempty"`
	Revision          int      `json:"revision"`
}

type snapshotBinding struct {
	SubjectID string   `json:"subject_id"`
	RoleIDs   []string `json:"role_ids"`
}

type snapshotGroup struct {
	GroupID string   `json:"group_id"`
	Members []string `json:"members"`
}

type snapshotPayload struct {
	Format        string            `json:"format"`
	Version       int               `json:"version"`
	GraphRevision int               `json:"graph_revision"`
	Roles         []snapshotRole    `json:"roles"`
	Bindings      []snapshotBinding `json:"bindings"`
	GroupMembers  []snapshotGroup   `json:"group_members"`
	Stats         GraphStats        `json:"stats"`
}

func parseSnapshot(data []byte) (snapshotPayload, map[string]*Role, map[string]map[string]struct{}, map[string]map[string]struct{}, error) {
	var payload snapshotPayload
	if len(data) == 0 || json.Unmarshal(data, &payload) != nil {
		return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
	}
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion || payload.GraphRevision < 0 {
		return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
	}
	if !validStats(payload.Stats) {
		return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
	}

	roles := make(map[string]*Role, len(payload.Roles))
	for _, stored := range payload.Roles {
		if isBlank(stored.ID) {
			return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
		}
		if _, ok := roles[stored.ID]; ok {
			return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
		}
		if stored.State != roleDraft && stored.State != roleActive && stored.State != roleRetired {
			return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
		}
		if stored.Revision < 1 {
			return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
		}
		for _, rule := range stored.Rules {
			if !validRule(rule) {
				return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
			}
		}
		rules := make([]Rule, len(stored.Rules))
		for i, rule := range stored.Rules {
			rules[i] = cloneRule(rule)
		}
		roles[stored.ID] = &Role{
			ID:                stored.ID,
			State:             stored.State,
			Labels:            cloneStrings(stored.Labels),
			AggregationLabels: cloneStrings(stored.AggregationLabels),
			Rules:             rules,
			Revision:          stored.Revision,
		}
	}

	bindings := make(map[string]map[string]struct{}, len(payload.Bindings))
	for _, stored := range payload.Bindings {
		if isBlank(stored.SubjectID) {
			return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
		}
		if _, ok := bindings[stored.SubjectID]; ok {
			return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
		}
		roleSet := make(map[string]struct{}, len(stored.RoleIDs))
		for _, roleID := range stored.RoleIDs {
			role, ok := roles[roleID]
			if !ok || role.State == roleDraft {
				return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
			}
			if _, ok := roleSet[roleID]; ok {
				return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
			}
			roleSet[roleID] = struct{}{}
		}
		if len(roleSet) > 0 {
			bindings[stored.SubjectID] = roleSet
		}
	}

	members := make(map[string]map[string]struct{}, len(payload.GroupMembers))
	for _, stored := range payload.GroupMembers {
		if !validGroupID(stored.GroupID) {
			return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
		}
		if _, ok := members[stored.GroupID]; ok {
			return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
		}
		memberSet := make(map[string]struct{}, len(stored.Members))
		for _, member := range stored.Members {
			if isBlank(member) {
				return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
			}
			if _, ok := memberSet[member]; ok {
				return snapshotPayload{}, nil, nil, nil, ErrBadSnapshot
			}
			memberSet[member] = struct{}{}
		}
		if len(memberSet) > 0 {
			members[stored.GroupID] = memberSet
		}
	}
	return payload, roles, bindings, members, nil
}

func validStats(stats GraphStats) bool {
	return stats.Roles >= 0 && stats.ActiveRoles >= 0 && stats.Bindings >= 0 &&
		stats.GroupMembers >= 0 && stats.Evaluations >= 0 && stats.Privileged >= 0 && stats.CacheHits >= 0
}
