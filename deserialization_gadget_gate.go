package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

const (
	defaultMaxDepth = 16
	defaultMaxNodes = 256

	snapshotFormat  = "deserialization-gadget-gate"
	snapshotVersion = 1

	reasonUnknownClass        = "unknown class"
	reasonEntryNotWhitelisted = "entry is not whitelisted"
	reasonPathNotWhitelisted  = "dangerous sink path contains a class outside the whitelist"
	reasonPathWhitelisted     = "dangerous sink path is fully whitelisted"
	reasonNoSink              = "no dangerous sink reached"
	reasonBudgetExhausted     = "search budget exhausted"
)

// Errors reported while registering the class graph and evaluating entries.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrClassExists     = errors.New("class already registered")
	ErrClassUnknown    = errors.New("class not registered")
	ErrBudgetExhausted = errors.New("reachability budget exhausted")
	ErrBadSnapshot     = errors.New("malformed class graph snapshot")
)

// GateConfig carries the search bounds. Non-positive values select the
// built-in defaults.
type GateConfig struct {
	MaxDepth int
	MaxNodes int
}

// ClassNode is one node of the deserialization class graph. Parents are the
// inheritance edges, Calls are the reachable field and method edges and Sink
// marks a dangerous endpoint.
type ClassNode struct {
	Name    string
	Parents []string
	Calls   []string
	Sink    bool
}

// Verdict is the outcome of one entry evaluation.
type Verdict struct {
	Allowed    bool
	Entry      string
	Path       []string
	Reason     string
	Generation int
}

// GateStats reports the class graph and evaluation counters.
type GateStats struct {
	Classes     int
	Evaluations int
	Allowed     int
	Rejected    int
	Generation  int
}

// DeserializationGadgetGate owns the class graph and the whitelist generation
// used to judge deserialization entries.
type DeserializationGadgetGate struct {
	cfg GateConfig

	mu          sync.RWMutex
	classes     map[string]ClassNode
	whitelist   map[string]struct{}
	generation  int
	evaluations int
	allowed     int
	rejected    int
}

type gateSnapshot struct {
	Format      string      `json:"format"`
	Version     int         `json:"version"`
	Config      GateConfig  `json:"config"`
	Classes     []ClassNode `json:"classes"`
	Whitelist   []string    `json:"whitelist"`
	Generation  int         `json:"generation"`
	Evaluations int         `json:"evaluations"`
	Allowed     int         `json:"allowed"`
	Rejected    int         `json:"rejected"`
}

type searchNode struct {
	name  string
	depth int
	path  []string
}

// NewDeserializationGadgetGate builds an empty gate and applies default
// bounds for non-positive configuration values.
func NewDeserializationGadgetGate(cfg GateConfig) *DeserializationGadgetGate {
	return &DeserializationGadgetGate{
		cfg:       normalizeConfig(cfg),
		classes:   make(map[string]ClassNode),
		whitelist: make(map[string]struct{}),
	}
}

func normalizeConfig(cfg GateConfig) GateConfig {
	if cfg.MaxDepth <= 0 {
		cfg.MaxDepth = defaultMaxDepth
	}
	if cfg.MaxNodes <= 0 {
		cfg.MaxNodes = defaultMaxNodes
	}
	return cfg
}

// Config returns the effective search bounds.
func (g *DeserializationGadgetGate) Config() GateConfig {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.cfg
}

// RegisterClass adds one class node to the graph.
func (g *DeserializationGadgetGate) RegisterClass(node ClassNode) error {
	if err := validateClassNode(node); err != nil {
		return err
	}

	node = cloneClassNode(node)
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.classes[node.Name]; exists {
		return ErrClassExists
	}
	g.classes[node.Name] = node
	return nil
}

func validateClassNode(node ClassNode) error {
	if strings.TrimSpace(node.Name) == "" {
		return ErrInvalidRequest
	}
	if err := validateNameList(node.Parents); err != nil {
		return err
	}
	return validateNameList(node.Calls)
}

func validateNameList(names []string) error {
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			return ErrInvalidRequest
		}
		if _, exists := seen[name]; exists {
			return ErrInvalidRequest
		}
		seen[name] = struct{}{}
	}
	return nil
}

// RemoveClass removes one class node from the graph.
func (g *DeserializationGadgetGate) RemoveClass(name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.classes[name]; !exists {
		return ErrClassUnknown
	}
	delete(g.classes, name)
	return nil
}

// SetWhitelist replaces the whole whitelist and returns the new generation.
// Invalid entries leave the current whitelist untouched; the fixed int return
// type cannot carry ErrInvalidRequest.
func (g *DeserializationGadgetGate) SetWhitelist(classes []string) int {
	candidate := make(map[string]struct{}, len(classes))
	for _, name := range classes {
		if strings.TrimSpace(name) == "" {
			g.mu.RLock()
			defer g.mu.RUnlock()
			return g.generation
		}
		candidate[name] = struct{}{}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.whitelist = candidate
	g.generation++
	return g.generation
}

// WhitelistGeneration returns the current whitelist generation.
func (g *DeserializationGadgetGate) WhitelistGeneration() int {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.generation
}

// Evaluate searches the class graph from one entry and returns the verdict.
func (g *DeserializationGadgetGate) Evaluate(entry string) (Verdict, error) {
	if strings.TrimSpace(entry) == "" {
		return Verdict{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	entryNode, ok := g.classes[entry]
	if !ok {
		return Verdict{}, ErrClassUnknown
	}

	g.evaluations++
	verdict := Verdict{
		Entry:      entry,
		Generation: g.generation,
	}

	if _, listed := g.whitelist[entry]; !listed {
		verdict.Path = []string{entry}
		verdict.Reason = reasonEntryNotWhitelisted
		g.rejected++
		return verdict, nil
	}

	sinkPath, unknownPath, exhausted := g.search(entryNode)
	if exhausted {
		verdict.Allowed = false
		verdict.Path = []string{entry}
		verdict.Reason = reasonBudgetExhausted
		g.rejected++
		return verdict, ErrBudgetExhausted
	}
	if unknownPath != nil {
		verdict.Allowed = false
		verdict.Path = unknownPath
		verdict.Reason = reasonUnknownClass
		g.rejected++
		return verdict, nil
	}
	if sinkPath == nil {
		verdict.Allowed = true
		verdict.Path = []string{entry}
		verdict.Reason = reasonNoSink
		g.allowed++
		return verdict, nil
	}

	verdict.Path = sinkPath
	if g.pathWhitelisted(sinkPath) {
		verdict.Allowed = true
		verdict.Reason = reasonPathWhitelisted
		g.allowed++
	} else {
		verdict.Allowed = false
		verdict.Reason = reasonPathNotWhitelisted
		g.rejected++
	}
	return verdict, nil
}

// search performs a deterministic breadth-first walk over call, field and
// inheritance edges. It returns the shortest sink path, the shortest unknown
// class path encountered while examining the same levels, and whether a bound
// prevented the search from being completed.
func (g *DeserializationGadgetGate) search(entry ClassNode) ([]string, []string, bool) {
	entryPath := []string{entry.Name}
	if entry.Sink {
		return entryPath, nil, false
	}

	queue := []searchNode{{name: entry.Name, depth: 0, path: entryPath}}
	visited := map[string]struct{}{entry.Name: {}}
	var sinkPath []string
	sinkDepth := -1
	var unknownPath []string
	exhausted := false

	for len(queue) > 0 {
		levelDepth := queue[0].depth
		levelLength := len(queue)

		for i := 0; i < levelLength; i++ {
			current := queue[i]
			node := g.classes[current.name]
			neighbors := neighborNames(node)

			if current.depth >= g.cfg.MaxDepth {
				if hasUnvisitedNeighbor(neighbors, visited) {
					exhausted = true
				}
				continue
			}

			for _, next := range neighbors {
				nextPath := appendPath(current.path, next)
				nextNode, registered := g.classes[next]
				if !registered {
					if betterPath(unknownPath, nextPath) {
						unknownPath = nextPath
					}
					continue
				}
				if _, seen := visited[next]; seen {
					continue
				}
				if len(visited) >= g.cfg.MaxNodes {
					exhausted = true
					continue
				}
				visited[next] = struct{}{}
				if nextNode.Sink {
					if betterPath(sinkPath, nextPath) {
						sinkPath = nextPath
						sinkDepth = current.depth + 1
					}
					continue
				}
				queue = append(queue, searchNode{
					name:  next,
					depth: current.depth + 1,
					path:  nextPath,
				})
			}
		}

		// Every parent at this level has been examined, so all sinks at the
		// next level have been considered. There is no need to expand them.
		if sinkPath != nil && sinkDepth == levelDepth+1 {
			break
		}
		if len(queue) > 0 {
			queue = queue[levelLength:]
		}
	}

	return sinkPath, unknownPath, exhausted
}

func hasUnvisitedNeighbor(neighbors []string, visited map[string]struct{}) bool {
	for _, name := range neighbors {
		if _, seen := visited[name]; !seen {
			return true
		}
	}
	return false
}

func neighborNames(node ClassNode) []string {
	all := make([]string, 0, len(node.Parents)+len(node.Calls))
	seen := make(map[string]struct{}, len(node.Parents)+len(node.Calls))
	for _, name := range node.Parents {
		if _, exists := seen[name]; !exists {
			seen[name] = struct{}{}
			all = append(all, name)
		}
	}
	for _, name := range node.Calls {
		if _, exists := seen[name]; !exists {
			seen[name] = struct{}{}
			all = append(all, name)
		}
	}
	sort.Strings(all)
	return all
}

func appendPath(path []string, name string) []string {
	result := make([]string, len(path)+1)
	copy(result, path)
	result[len(path)] = name
	return result
}

func betterPath(current, candidate []string) bool {
	if current == nil {
		return true
	}
	if len(candidate) != len(current) {
		return len(candidate) < len(current)
	}
	for i := range candidate {
		if candidate[i] != current[i] {
			return candidate[i] < current[i]
		}
	}
	return false
}

func (g *DeserializationGadgetGate) pathWhitelisted(path []string) bool {
	for _, name := range path {
		if _, ok := g.whitelist[name]; !ok {
			return false
		}
	}
	return true
}

// Class returns one registered class node.
func (g *DeserializationGadgetGate) Class(name string) (ClassNode, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	node, ok := g.classes[name]
	if !ok {
		return ClassNode{}, false
	}
	return cloneClassNode(node), true
}

func cloneClassNode(node ClassNode) ClassNode {
	node.Parents = cloneStrings(node.Parents)
	node.Calls = cloneStrings(node.Calls)
	return node
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string(nil), values...)
}

// Stats reports class and evaluation counters.
func (g *DeserializationGadgetGate) Stats() GateStats {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return GateStats{
		Classes:     len(g.classes),
		Evaluations: g.evaluations,
		Allowed:     g.allowed,
		Rejected:    g.rejected,
		Generation:  g.generation,
	}
}

// Snapshot exports the class graph, the whitelist and the generation.
func (g *DeserializationGadgetGate) Snapshot() ([]byte, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	classes := make([]ClassNode, 0, len(g.classes))
	for _, node := range g.classes {
		classes = append(classes, cloneClassNode(node))
	}
	sort.Slice(classes, func(i, j int) bool {
		return classes[i].Name < classes[j].Name
	})

	whitelist := make([]string, 0, len(g.whitelist))
	for name := range g.whitelist {
		whitelist = append(whitelist, name)
	}
	sort.Strings(whitelist)

	snapshot := gateSnapshot{
		Format:      snapshotFormat,
		Version:     snapshotVersion,
		Config:      g.cfg,
		Classes:     classes,
		Whitelist:   whitelist,
		Generation:  g.generation,
		Evaluations: g.evaluations,
		Allowed:     g.allowed,
		Rejected:    g.rejected,
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole gate state from a snapshot. Parsing and
// validation happen before the state swap so malformed input is non-destructive.
func (g *DeserializationGadgetGate) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot gateSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Config.MaxDepth <= 0 || snapshot.Config.MaxNodes <= 0 {
		return ErrBadSnapshot
	}
	if snapshot.Generation < 0 || snapshot.Evaluations < 0 || snapshot.Allowed < 0 || snapshot.Rejected < 0 {
		return ErrBadSnapshot
	}
	if snapshot.Allowed+snapshot.Rejected != snapshot.Evaluations {
		return ErrBadSnapshot
	}

	classes := make(map[string]ClassNode, len(snapshot.Classes))
	for _, node := range snapshot.Classes {
		if err := validateClassNode(node); err != nil {
			return ErrBadSnapshot
		}
		if _, exists := classes[node.Name]; exists {
			return ErrBadSnapshot
		}
		classes[node.Name] = cloneClassNode(node)
	}

	whitelist := make(map[string]struct{}, len(snapshot.Whitelist))
	for _, name := range snapshot.Whitelist {
		if strings.TrimSpace(name) == "" {
			return ErrBadSnapshot
		}
		if _, exists := whitelist[name]; exists {
			return ErrBadSnapshot
		}
		whitelist[name] = struct{}{}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = snapshot.Config
	g.classes = classes
	g.whitelist = whitelist
	g.generation = snapshot.Generation
	g.evaluations = snapshot.Evaluations
	g.allowed = snapshot.Allowed
	g.rejected = snapshot.Rejected
	return nil
}
