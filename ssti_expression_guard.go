package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Errors reported while compiling templates, evaluating policy and rendering.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrTemplateExists   = errors.New("template already exists")
	ErrTemplateNotFound = errors.New("template not found")
	ErrBadTemplate      = errors.New("malformed template")
	ErrNodeBudget       = errors.New("node budget exhausted")
	ErrDepthBudget      = errors.New("depth budget exhausted")
	ErrUnknownVariable  = errors.New("unknown variable")
	ErrDeniedMember     = errors.New("denied member access")
	ErrFunctionDenied   = errors.New("function denied by policy")
	ErrUnknownFunction  = errors.New("unknown function")
	ErrFilterDenied     = errors.New("filter denied by policy")
	ErrUnknownFilter    = errors.New("unknown filter")
	ErrTypeMismatch     = errors.New("filter type mismatch")
	ErrBadCall          = errors.New("malformed call")
	ErrBadSnapshot      = errors.New("malformed expression guard snapshot")
)

// GuardConfig carries the template node budget and expression depth budget. A
// non-positive value means no bound for that dimension.
type GuardConfig struct {
	MaxNodes int
	MaxDepth int
}

// EvalPolicy is the set of functions, filters and denied member names applied
// to one render. Generation is assigned by the guard.
type EvalPolicy struct {
	AllowedFunctions []string
	AllowedFilters   []string
	DeniedMembers    []string
	Generation       int
}

// TemplateInfo describes one compiled template.
type TemplateInfo struct {
	ID        string
	Source    string
	NodeCount int
	MaxDepth  int
}

// RenderResult is the output of one render and the policy generation that
// produced it.
type RenderResult struct {
	TemplateID       string
	Output           string
	PolicyGeneration int
	NodesEvaluated   int
}

// Rejection records one node path rejected during rendering.
type Rejection struct {
	TemplateID string
	NodePath   string
	Code       string
}

// GuardStats reports template, render and rejection counters.
type GuardStats struct {
	Templates         int
	PolicyGeneration  int
	Rendered          int
	Rejected          int
	RejectedTemplates int
}

// SstiExpressionGuard owns compiled templates and the active evaluation
// policy.
type SstiExpressionGuard struct {
	cfg GuardConfig
	mu  sync.Mutex

	policy     EvalPolicy
	templates  map[string]*compiledTemplate
	rejections []Rejection

	rendered           int
	renderedTemplates  map[string]struct{}
	suppressedRendered map[string]struct{}
	rejected           int
	rejectedTemplates  int
}

// NewSstiExpressionGuard builds an empty guard with a default policy.
func NewSstiExpressionGuard(cfg GuardConfig) *SstiExpressionGuard {
	return &SstiExpressionGuard{
		cfg:                cfg,
		policy:             EvalPolicy{Generation: 1},
		templates:          make(map[string]*compiledTemplate),
		renderedTemplates:  make(map[string]struct{}),
		suppressedRendered: make(map[string]struct{}),
	}
}

// Config returns the budgets the guard was built with.
func (g *SstiExpressionGuard) Config() GuardConfig {
	return g.cfg
}

// SetPolicy installs a new evaluation policy and returns its generation. The
// generation starts at one.
func (g *SstiExpressionGuard) SetPolicy(policy EvalPolicy) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	generation := g.policy.Generation + 1
	policy.Generation = generation
	g.policy = clonePolicy(policy)
	return generation
}

// CurrentPolicy returns the active evaluation policy.
func (g *SstiExpressionGuard) CurrentPolicy() EvalPolicy {
	g.mu.Lock()
	defer g.mu.Unlock()
	return clonePolicy(g.policy)
}

// CompileTemplate parses and stores one template after checking the node and
// depth budgets.
func (g *SstiExpressionGuard) CompileTemplate(templateID, source string) (TemplateInfo, error) {
	if strings.TrimSpace(templateID) == "" || strings.TrimSpace(source) == "" {
		return TemplateInfo{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, ok := g.templates[templateID]; ok {
		g.rejectedTemplates++
		return TemplateInfo{}, ErrTemplateExists
	}

	parts, nodeCount, maxDepth, err := parseTemplate(source)
	if err != nil {
		g.rejectedTemplates++
		return TemplateInfo{}, err
	}
	if g.cfg.MaxNodes > 0 && nodeCount > g.cfg.MaxNodes {
		g.rejectedTemplates++
		return TemplateInfo{}, ErrNodeBudget
	}
	if g.cfg.MaxDepth > 0 && maxDepth > g.cfg.MaxDepth {
		g.rejectedTemplates++
		return TemplateInfo{}, ErrDepthBudget
	}

	info := TemplateInfo{ID: templateID, Source: source, NodeCount: nodeCount, MaxDepth: maxDepth}
	g.templates[templateID] = &compiledTemplate{info: info, parts: parts}
	return info, nil
}

// LookupTemplate returns one compiled template.
func (g *SstiExpressionGuard) LookupTemplate(templateID string) (TemplateInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	compiled, ok := g.templates[templateID]
	if !ok {
		return TemplateInfo{}, false
	}
	return compiled.info, true
}

// RemoveTemplate removes one compiled template.
func (g *SstiExpressionGuard) RemoveTemplate(templateID string) error {
	if strings.TrimSpace(templateID) == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.templates[templateID]; !ok {
		return ErrTemplateNotFound
	}
	delete(g.templates, templateID)
	return nil
}

// Render evaluates one template against the policy snapshot taken when the
// render starts.
func (g *SstiExpressionGuard) Render(templateID string, values map[string]string) (RenderResult, error) {
	if strings.TrimSpace(templateID) == "" {
		return RenderResult{}, ErrInvalidRequest
	}

	g.mu.Lock()
	compiled, ok := g.templates[templateID]
	if !ok {
		g.mu.Unlock()
		return RenderResult{}, ErrTemplateNotFound
	}
	policySnapshot := clonePolicy(g.policy)
	g.mu.Unlock()

	result := RenderResult{TemplateID: templateID, PolicyGeneration: policySnapshot.Generation}
	ctx := &evalContext{
		values:         values,
		policy:         policySnapshot,
		allowedFuncs:   stringSet(policySnapshot.AllowedFunctions),
		allowedFilters: stringSet(policySnapshot.AllowedFilters),
		deniedMembers:  stringSet(policySnapshot.DeniedMembers),
	}

	var out strings.Builder
	for _, part := range compiled.parts {
		if part.expr == nil {
			out.WriteString(part.text)
			continue
		}
		value, err := evaluateExpression(part.expr, ctx)
		if err != nil {
			code, nodeIndex := rejectionDetails(err)
			result.Output = ""
			result.NodesEvaluated = ctx.nodes
			rejection := Rejection{
				TemplateID: templateID,
				NodePath:   nodePath(part.exprIndex, nodeIndex),
				Code:       code,
			}
			g.mu.Lock()
			g.rejections = append(g.rejections, rejection)
			g.rejected++
			g.mu.Unlock()
			return result, unwrapEvalError(err)
		}
		out.WriteString(formatValue(value))
	}

	result.Output = out.String()
	result.NodesEvaluated = ctx.nodes
	g.mu.Lock()
	if _, suppressed := g.suppressedRendered[templateID]; suppressed {
		delete(g.suppressedRendered, templateID)
	} else {
		g.rendered++
	}
	g.renderedTemplates[templateID] = struct{}{}
	g.mu.Unlock()
	return result, nil
}

// Rejections returns the render rejections in occurrence order.
func (g *SstiExpressionGuard) Rejections() []Rejection {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]Rejection(nil), g.rejections...)
}

// Stats reports templates, policy generation, renders and rejections.
func (g *SstiExpressionGuard) Stats() GuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return GuardStats{
		Templates:         len(g.templates),
		PolicyGeneration:  g.policy.Generation,
		Rendered:          g.rendered,
		Rejected:          g.rejected,
		RejectedTemplates: g.rejectedTemplates,
	}
}

type snapshotData struct {
	Magic             string             `json:"magic"`
	Version           int                `json:"version"`
	Templates         []snapshotTemplate `json:"templates"`
	Policy            EvalPolicy         `json:"policy"`
	Rejections        []Rejection        `json:"rejections"`
	Rendered          int                `json:"rendered"`
	RenderedTemplates []string           `json:"renderedTemplates"`
	Rejected          int                `json:"rejected"`
	RejectedTemplates int                `json:"rejectedTemplates"`
}

type snapshotTemplate struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	NodeCount int    `json:"nodeCount"`
	MaxDepth  int    `json:"maxDepth"`
}

const snapshotMagic = "gsb/ssti-expression-guard"

// Snapshot exports templates, policy, rejections and counters.
func (g *SstiExpressionGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	ids := make([]string, 0, len(g.templates))
	for id := range g.templates {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	templates := make([]snapshotTemplate, 0, len(ids))
	for _, id := range ids {
		compiled := g.templates[id]
		templates = append(templates, snapshotTemplate{
			ID:        compiled.info.ID,
			Source:    compiled.info.Source,
			NodeCount: compiled.info.NodeCount,
			MaxDepth:  compiled.info.MaxDepth,
		})
	}

	rendered := make([]string, 0, len(g.renderedTemplates))
	for id := range g.renderedTemplates {
		rendered = append(rendered, id)
	}
	sort.Strings(rendered)

	data := snapshotData{
		Magic:             snapshotMagic,
		Version:           1,
		Templates:         templates,
		Policy:            clonePolicy(g.policy),
		Rejections:        append([]Rejection(nil), g.rejections...),
		Rendered:          g.rendered,
		RenderedTemplates: rendered,
		Rejected:          g.rejected,
		RejectedTemplates: g.rejectedTemplates,
	}
	return json.Marshal(data)
}

// Restore replaces the whole guard state from a snapshot.
func (g *SstiExpressionGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != 1 {
		return ErrBadSnapshot
	}
	if snapshot.Policy.Generation < 1 || snapshot.Rendered < 0 || snapshot.Rejected < 0 || snapshot.RejectedTemplates < 0 {
		return ErrBadSnapshot
	}
	for _, tmpl := range snapshot.Templates {
		if strings.TrimSpace(tmpl.ID) == "" || strings.TrimSpace(tmpl.Source) == "" || tmpl.ID != strings.TrimSpace(tmpl.ID) ||
			tmpl.NodeCount < 0 || tmpl.MaxDepth < 0 {
			return ErrBadSnapshot
		}
	}

	templates := make(map[string]*compiledTemplate, len(snapshot.Templates))
	for _, tmpl := range snapshot.Templates {
		if _, ok := templates[tmpl.ID]; ok {
			return ErrBadSnapshot
		}
		parts, _, _, err := parseTemplate(tmpl.Source)
		if err != nil {
			return ErrBadSnapshot
		}
		info := TemplateInfo{ID: tmpl.ID, Source: tmpl.Source, NodeCount: tmpl.NodeCount, MaxDepth: tmpl.MaxDepth}
		templates[tmpl.ID] = &compiledTemplate{info: info, parts: parts}
	}

	renderedTemplates := make(map[string]struct{}, len(snapshot.RenderedTemplates))
	for _, id := range snapshot.RenderedTemplates {
		if strings.TrimSpace(id) == "" {
			return ErrBadSnapshot
		}
		renderedTemplates[id] = struct{}{}
	}
	rejections := append([]Rejection(nil), snapshot.Rejections...)
	suppressedRendered := make(map[string]struct{}, len(renderedTemplates))
	for id := range renderedTemplates {
		suppressedRendered[id] = struct{}{}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.templates = templates
	g.policy = clonePolicy(snapshot.Policy)
	g.rejections = rejections
	g.rendered = snapshot.Rendered
	g.renderedTemplates = renderedTemplates
	g.suppressedRendered = suppressedRendered
	g.rejected = snapshot.Rejected
	g.rejectedTemplates = snapshot.RejectedTemplates
	return nil
}

type compiledTemplate struct {
	info  TemplateInfo
	parts []templatePart
}

type templatePart struct {
	text      string
	expr      *expression
	exprIndex int
}

type expression struct {
	base    *exprNode
	filters []filterNode
}

type nodeKind int

const (
	nodeKindPath nodeKind = iota
	nodeKindCall
	nodeKindLiteral
)

type exprNode struct {
	kind      nodeKind
	segments  []pathSegment
	callName  string
	args      []*expression
	literal   string
	nodeIndex int
}

type pathSegment struct {
	name      string
	nodeIndex int
}

type filterNode struct {
	name      string
	nodeIndex int
}

func parseTemplate(source string) ([]templatePart, int, int, error) {
	var parts []templatePart
	nodeCount := 0
	maxDepth := 0
	exprIndex := 0
	pos := 0

	for {
		startRel := strings.Index(source[pos:], "{{")
		if startRel < 0 {
			rest := source[pos:]
			if strings.Contains(rest, "}}") {
				return nil, 0, 0, ErrBadTemplate
			}
			if rest != "" {
				parts = append(parts, templatePart{text: rest})
			}
			break
		}
		start := pos + startRel
		if start > pos {
			text := source[pos:start]
			if strings.Contains(text, "}}") {
				return nil, 0, 0, ErrBadTemplate
			}
			parts = append(parts, templatePart{text: text})
		}

		bodyStart := start + 2
		endRel := strings.Index(source[bodyStart:], "}}")
		if endRel < 0 {
			return nil, 0, 0, ErrBadTemplate
		}
		body := source[bodyStart : bodyStart+endRel]
		if strings.TrimSpace(body) == "" {
			return nil, 0, 0, ErrBadTemplate
		}

		expr, nodes, depth, err := parseExpression(body)
		if err != nil {
			return nil, 0, 0, err
		}
		parts = append(parts, templatePart{expr: expr, exprIndex: exprIndex})
		exprIndex++
		nodeCount += nodes
		if depth > maxDepth {
			maxDepth = depth
		}
		pos = bodyStart + endRel + 2
	}
	return parts, nodeCount, maxDepth, nil
}

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokIdent
	tokString
	tokNumber
	tokDot
	tokPipe
	tokLParen
	tokRParen
	tokLBracket
	tokRBracket
	tokComma
)

type token struct {
	kind tokenKind
	text string
}

func lexExpression(input string) ([]token, error) {
	tokens := make([]token, 0, len(input)/2)
	for i := 0; i < len(input); {
		r, size := utf8.DecodeRuneInString(input[i:])
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		switch r {
		case '.':
			tokens = append(tokens, token{kind: tokDot})
			i += size
		case '|':
			tokens = append(tokens, token{kind: tokPipe})
			i += size
		case '(':
			tokens = append(tokens, token{kind: tokLParen})
			i += size
		case ')':
			tokens = append(tokens, token{kind: tokRParen})
			i += size
		case '[':
			tokens = append(tokens, token{kind: tokLBracket})
			i += size
		case ']':
			tokens = append(tokens, token{kind: tokRBracket})
			i += size
		case ',':
			tokens = append(tokens, token{kind: tokComma})
			i += size
		case '"', '\'':
			text, next, err := lexQuoted(input, i, r)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, token{kind: tokString, text: text})
			i = next
		default:
			if unicode.IsLetter(r) || r == '_' || r == '$' {
				start := i
				i += size
				for i < len(input) {
					r2, size2 := utf8.DecodeRuneInString(input[i:])
					if !unicode.IsLetter(r2) && !unicode.IsDigit(r2) && r2 != '_' && r2 != '$' {
						break
					}
					i += size2
				}
				tokens = append(tokens, token{kind: tokIdent, text: input[start:i]})
				continue
			}
			if unicode.IsDigit(r) {
				start := i
				i += size
				for i < len(input) {
					r2, size2 := utf8.DecodeRuneInString(input[i:])
					if !unicode.IsDigit(r2) {
						break
					}
					i += size2
				}
				tokens = append(tokens, token{kind: tokNumber, text: input[start:i]})
				continue
			}
			return nil, ErrBadTemplate
		}
	}
	tokens = append(tokens, token{kind: tokEOF})
	return tokens, nil
}

func lexQuoted(input string, start int, quote rune) (string, int, error) {
	var out strings.Builder
	i := start + utf8.RuneLen(quote)
	for i < len(input) {
		r, size := utf8.DecodeRuneInString(input[i:])
		if r == quote {
			return out.String(), i + size, nil
		}
		if r == '\\' {
			i += size
			if i >= len(input) {
				return "", 0, ErrBadTemplate
			}
			escaped, escapedSize := utf8.DecodeRuneInString(input[i:])
			switch escaped {
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case '\\':
				out.WriteByte('\\')
			case '"':
				out.WriteByte('"')
			case '\'':
				out.WriteByte('\'')
			default:
				out.WriteRune(escaped)
			}
			i += escapedSize
			continue
		}
		out.WriteRune(r)
		i += size
	}
	return "", 0, ErrBadTemplate
}

type parser struct {
	tokens    []token
	pos       int
	nodeCount int
}

func parseExpression(source string) (*expression, int, int, error) {
	tokens, err := lexExpression(source)
	if err != nil {
		return nil, 0, 0, err
	}
	p := &parser{tokens: tokens}
	expr, err := p.parsePipeline()
	if err != nil {
		return nil, 0, 0, err
	}
	if p.peek().kind != tokEOF {
		return nil, 0, 0, ErrBadTemplate
	}
	pathDepth, callDepth := expressionDepth(expr)
	depth := pathDepth
	if callDepth > depth {
		depth = callDepth
	}
	return expr, p.nodeCount, depth, nil
}

func (p *parser) peek() token {
	if p.pos >= len(p.tokens) {
		return token{kind: tokEOF}
	}
	return p.tokens[p.pos]
}

func (p *parser) next() token {
	t := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return t
}

func (p *parser) parsePipeline() (*expression, error) {
	base, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	expr := &expression{base: base}
	for p.peek().kind == tokPipe {
		p.next()
		name := p.peek()
		if name.kind != tokIdent {
			return nil, ErrBadTemplate
		}
		p.next()
		idx := p.nodeCount
		p.nodeCount++
		expr.filters = append(expr.filters, filterNode{name: name.text, nodeIndex: idx})
	}
	return expr, nil
}

func (p *parser) parsePrimary() (*exprNode, error) {
	t := p.peek()
	switch t.kind {
	case tokString, tokNumber:
		p.next()
		return &exprNode{kind: nodeKindLiteral, literal: t.text}, nil
	case tokIdent:
		p.next()
		if p.peek().kind == tokLParen {
			return p.parseCall(t.text)
		}
		return p.parsePath(t.text)
	default:
		return nil, ErrBadTemplate
	}
}

func (p *parser) parseCall(name string) (*exprNode, error) {
	p.next() // (
	callIndex := p.nodeCount
	p.nodeCount++
	node := &exprNode{kind: nodeKindCall, callName: name, nodeIndex: callIndex}

	if p.peek().kind == tokRParen {
		p.next()
		return node, nil
	}
	for {
		arg, err := p.parsePipeline()
		if err != nil {
			return nil, err
		}
		node.args = append(node.args, arg)

		switch p.peek().kind {
		case tokComma:
			p.next()
			if p.peek().kind == tokRParen || p.peek().kind == tokEOF {
				return nil, ErrBadTemplate
			}
		case tokRParen:
			p.next()
			return node, nil
		default:
			return nil, ErrBadTemplate
		}
	}
}

func (p *parser) parsePath(first string) (*exprNode, error) {
	node := &exprNode{kind: nodeKindPath}
	idx := p.nodeCount
	p.nodeCount++
	node.segments = append(node.segments, pathSegment{name: first, nodeIndex: idx})

	for {
		switch p.peek().kind {
		case tokDot:
			p.next()
			name := p.peek()
			if name.kind != tokIdent {
				return nil, ErrBadTemplate
			}
			p.next()
			idx = p.nodeCount
			p.nodeCount++
			node.segments = append(node.segments, pathSegment{name: name.text, nodeIndex: idx})
		case tokLBracket:
			p.next()
			key := p.peek()
			switch key.kind {
			case tokString, tokNumber, tokIdent:
				p.next()
			default:
				return nil, ErrBadTemplate
			}
			if p.peek().kind != tokRBracket {
				return nil, ErrBadTemplate
			}
			p.next()
			idx = p.nodeCount
			p.nodeCount++
			node.segments = append(node.segments, pathSegment{name: key.text, nodeIndex: idx})
		default:
			return node, nil
		}
	}
}

func expressionDepth(expr *expression) (int, int) {
	pathDepth, callDepth := nodeDepth(expr.base)
	return pathDepth, callDepth
}

func nodeDepth(node *exprNode) (int, int) {
	switch node.kind {
	case nodeKindPath:
		return len(node.segments), 0
	case nodeKindLiteral:
		return 0, 0
	case nodeKindCall:
		pathDepth := 0
		nestedCallDepth := 0
		for _, arg := range node.args {
			argPathDepth, argCallDepth := expressionDepth(arg)
			if argPathDepth > pathDepth {
				pathDepth = argPathDepth
			}
			if argCallDepth > nestedCallDepth {
				nestedCallDepth = argCallDepth
			}
		}
		return pathDepth, nestedCallDepth + 1
	default:
		return 0, 0
	}
}

type valueKind int

const (
	valueString valueKind = iota
	valueInt
	valueBool
)

type evalValue struct {
	kind valueKind
	str  string
	num  int64
	flag bool
}

func stringValue(s string) evalValue { return evalValue{kind: valueString, str: s} }
func intValue(n int64) evalValue     { return evalValue{kind: valueInt, num: n} }
func boolValue(b bool) evalValue     { return evalValue{kind: valueBool, flag: b} }

func formatValue(v evalValue) string {
	switch v.kind {
	case valueInt:
		return strconv.FormatInt(v.num, 10)
	case valueBool:
		return strconv.FormatBool(v.flag)
	default:
		return v.str
	}
}

type evalContext struct {
	values         map[string]string
	policy         EvalPolicy
	allowedFuncs   map[string]struct{}
	allowedFilters map[string]struct{}
	deniedMembers  map[string]struct{}
	nodes          int
}

type evalError struct {
	err       error
	nodeIndex int
}

func (e *evalError) Error() string { return e.err.Error() }
func (e *evalError) Unwrap() error { return e.err }

func evalFailure(err error, nodeIndex int) error {
	return &evalError{err: err, nodeIndex: nodeIndex}
}

func evaluateExpression(expr *expression, ctx *evalContext) (evalValue, error) {
	value, err := evaluateNode(expr.base, ctx)
	if err != nil {
		return evalValue{}, err
	}
	for _, filter := range expr.filters {
		ctx.nodes++
		if _, ok := ctx.allowedFilters[filter.name]; !ok {
			return evalValue{}, evalFailure(ErrFilterDenied, filter.nodeIndex)
		}
		impl, ok := filterImpls[filter.name]
		if !ok {
			return evalValue{}, evalFailure(ErrUnknownFilter, filter.nodeIndex)
		}
		next, err := impl(value)
		if err != nil {
			return evalValue{}, evalFailure(err, filter.nodeIndex)
		}
		value = next
	}
	return value, nil
}

func evaluateNode(node *exprNode, ctx *evalContext) (evalValue, error) {
	switch node.kind {
	case nodeKindLiteral:
		return stringValue(node.literal), nil
	case nodeKindPath:
		return evaluatePath(node, ctx)
	case nodeKindCall:
		return evaluateCall(node, ctx)
	default:
		return evalValue{}, ErrBadTemplate
	}
}

func evaluatePath(node *exprNode, ctx *evalContext) (evalValue, error) {
	for _, segment := range node.segments {
		ctx.nodes++
		if _, denied := ctx.deniedMembers[segment.name]; denied {
			return evalValue{}, evalFailure(ErrDeniedMember, segment.nodeIndex)
		}
	}

	names := make([]string, 0, len(node.segments))
	for _, segment := range node.segments {
		names = append(names, segment.name)
	}
	key := strings.Join(names, ".")
	if value, ok := ctx.values[key]; ok {
		return stringValue(value), nil
	}
	return evalValue{}, evalFailure(ErrUnknownVariable, node.segments[0].nodeIndex)
}

func evaluateCall(node *exprNode, ctx *evalContext) (evalValue, error) {
	ctx.nodes++
	if _, ok := ctx.allowedFuncs[node.callName]; !ok {
		return evalValue{}, evalFailure(ErrFunctionDenied, node.nodeIndex)
	}
	impl, ok := functionImpls[node.callName]
	if !ok {
		return evalValue{}, evalFailure(ErrUnknownFunction, node.nodeIndex)
	}
	if len(node.args) < impl.minArgs || (impl.maxArgs >= 0 && len(node.args) > impl.maxArgs) {
		return evalValue{}, evalFailure(ErrBadCall, node.nodeIndex)
	}

	args := make([]string, 0, len(node.args))
	for _, arg := range node.args {
		value, err := evaluateExpression(arg, ctx)
		if err != nil {
			return evalValue{}, err
		}
		args = append(args, formatValue(value))
	}
	text, err := impl.call(args)
	if err != nil {
		return evalValue{}, evalFailure(err, node.nodeIndex)
	}
	return stringValue(text), nil
}

type functionImpl struct {
	minArgs int
	maxArgs int
	call    func([]string) (string, error)
}

var functionImpls = map[string]functionImpl{
	"upper":      {1, 1, func(args []string) (string, error) { return strings.ToUpper(args[0]), nil }},
	"lower":      {1, 1, func(args []string) (string, error) { return strings.ToLower(args[0]), nil }},
	"trim":       {1, 1, func(args []string) (string, error) { return strings.TrimSpace(args[0]), nil }},
	"title":      {1, 1, func(args []string) (string, error) { return titleString(args[0]), nil }},
	"capitalize": {1, 1, func(args []string) (string, error) { return capitalizeString(args[0]), nil }},
	"reverse":    {1, 1, func(args []string) (string, error) { return reverseString(args[0]), nil }},
	"length":     {1, 1, func(args []string) (string, error) { return strconv.Itoa(utf8.RuneCountInString(args[0])), nil }},
	"len":        {1, 1, func(args []string) (string, error) { return strconv.Itoa(utf8.RuneCountInString(args[0])), nil }},
	"concat":     {2, -1, func(args []string) (string, error) { return strings.Join(args, ""), nil }},
	"repeat": {2, 2, func(args []string) (string, error) {
		n, err := strconv.Atoi(strings.TrimSpace(args[1]))
		if err != nil || n < 0 {
			return "", ErrTypeMismatch
		}
		return strings.Repeat(args[0], n), nil
	}},
	"replace": {3, 3, func(args []string) (string, error) {
		return strings.ReplaceAll(args[0], args[1], args[2]), nil
	}},
	"default": {2, 2, func(args []string) (string, error) {
		if args[0] == "" {
			return args[1], nil
		}
		return args[0], nil
	}},
}

type filterImpl func(evalValue) (evalValue, error)

var filterImpls = map[string]filterImpl{
	"upper":      stringFilter(func(s string) string { return strings.ToUpper(s) }),
	"lower":      stringFilter(func(s string) string { return strings.ToLower(s) }),
	"trim":       stringFilter(strings.TrimSpace),
	"title":      stringFilter(titleString),
	"capitalize": stringFilter(capitalizeString),
	"reverse":    stringFilter(reverseString),
	"escape":     stringFilter(html.EscapeString),
	"html":       stringFilter(html.EscapeString),
	"urlencode":  stringFilter(url.QueryEscape),
	"length": stringFilterInt(func(s string) (int64, error) {
		return int64(utf8.RuneCountInString(s)), nil
	}),
	"len": stringFilterInt(func(s string) (int64, error) {
		return int64(utf8.RuneCountInString(s)), nil
	}),
	"int": stringFilterInt(func(s string) (int64, error) {
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil {
			return 0, ErrTypeMismatch
		}
		return n, nil
	}),
	"atoi": stringFilterInt(func(s string) (int64, error) {
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil {
			return 0, ErrTypeMismatch
		}
		return n, nil
	}),
	"string": func(v evalValue) (evalValue, error) { return stringValue(formatValue(v)), nil },
}

func stringFilter(fn func(string) string) filterImpl {
	return func(v evalValue) (evalValue, error) {
		if v.kind != valueString {
			return evalValue{}, ErrTypeMismatch
		}
		return stringValue(fn(v.str)), nil
	}
}

func stringFilterInt(fn func(string) (int64, error)) filterImpl {
	return func(v evalValue) (evalValue, error) {
		if v.kind != valueString {
			return evalValue{}, ErrTypeMismatch
		}
		n, err := fn(v.str)
		if err != nil {
			return evalValue{}, err
		}
		return intValue(n), nil
	}
}

func titleString(s string) string {
	start := true
	var out strings.Builder
	out.Grow(len(s))
	for _, r := range s {
		if unicode.IsSpace(r) {
			start = true
			out.WriteRune(r)
			continue
		}
		if start {
			out.WriteRune(unicode.ToUpper(r))
			start = false
		} else {
			out.WriteRune(unicode.ToLower(r))
		}
	}
	return out.String()
}

func capitalizeString(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && size == 0 {
		return s
	}
	return strings.ToUpper(string(r)) + strings.ToLower(s[size:])
}

func reverseString(s string) string {
	runes := []rune(s)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return string(runes)
}

func rejectionDetails(err error) (string, int) {
	code := "render_error"
	switch {
	case errors.Is(err, ErrDeniedMember):
		code = "denied_member"
	case errors.Is(err, ErrUnknownVariable):
		code = "unknown_variable"
	case errors.Is(err, ErrFunctionDenied):
		code = "function_denied"
	case errors.Is(err, ErrUnknownFunction):
		code = "unknown_function"
	case errors.Is(err, ErrFilterDenied):
		code = "filter_denied"
	case errors.Is(err, ErrUnknownFilter):
		code = "unknown_filter"
	case errors.Is(err, ErrTypeMismatch):
		code = "type_mismatch"
	case errors.Is(err, ErrBadCall):
		code = "bad_call"
	}
	var evalErr *evalError
	if errors.As(err, &evalErr) {
		return code, evalErr.nodeIndex
	}
	return code, 0
}

func unwrapEvalError(err error) error {
	var evalErr *evalError
	if errors.As(err, &evalErr) {
		return evalErr.err
	}
	return err
}

func nodePath(exprIndex, nodeIndex int) string {
	return fmt.Sprintf("%d.%d", exprIndex, nodeIndex)
}

func clonePolicy(policy EvalPolicy) EvalPolicy {
	cloned := EvalPolicy{
		Generation:       policy.Generation,
		AllowedFunctions: append([]string(nil), policy.AllowedFunctions...),
		AllowedFilters:   append([]string(nil), policy.AllowedFilters...),
		DeniedMembers:    append([]string(nil), policy.DeniedMembers...),
	}
	return cloned
}

func stringSet(items []string) map[string]struct{} {
	set := make(map[string]struct{}, len(items))
	for _, item := range items {
		set[item] = struct{}{}
	}
	return set
}
