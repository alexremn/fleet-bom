// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"text/template/parse"

	"github.com/alexremn/fleet-bom/internal/model"
)

const (
	// maxActions bounds the recursion of the template parser.
	maxActions = 100_000
	// maxAlternatives bounds how often a file is rendered, once for every
	// alternative of its longest inline condition.
	maxAlternatives = 16
	// maxComputed bounds the text that values add to the templates of a file.
	maxComputed = 4 << 20
	// maxKey is how much of a line is searched for the key at its end.
	maxKey = 256
)

// render turns a Go template into YAML without executing it. Conditions that
// stand alone on their lines keep all their branches. An inline condition
// cannot: the template is rendered once per alternative. ok is false when the
// file is not a Go template.
func (e *extractor) render(in *input, src string) (texts []*text, ok bool) {
	if strings.Count(src, "{{") > maxActions {
		e.warn(model.WarnParse, in.path, 0, "too many template actions")
		return nil, false
	}
	const main = "\x00" // not the name of a defined template
	trees := map[string]*parse.Tree{}
	tree := parse.New(main)
	tree.Mode = parse.SkipFuncCheck
	if _, err := tree.Parse(src, "{{", "}}", trees); err != nil {
		return nil, false
	}
	roots := []*parse.ListNode{tree.Root}
	for name, defined := range trees {
		if name != main {
			roots = append(roots, defined.Root)
		}
	}
	slices.SortFunc(roots[1:], func(a, b *parse.ListNode) int { return cmp.Compare(a.Pos, b.Pos) })

	s := &sanitiser{src: src, chart: in.chart, alone: map[int]bool{}}
	if in.chart != nil {
		s.values = e.valuesOf(in.chart.values)
	}
	lines := fileLines(src)
	for _, root := range roots {
		if root == nil {
			continue
		}
		alternatives := 1
		for pass := 0; pass < min(alternatives, maxAlternatives); pass++ {
			s.output = output{pass: pass}
			s.walk(root)
			t := newText(src, lines, s.out.String(), s.segments)
			t.hidden = s.hidden
			for _, n := range s.notes {
				e.warn(model.NoteUnresolved, in.path, t.sourceLine(n.offset), n.message)
			}
			texts = append(texts, t)
			alternatives = max(alternatives, s.alternatives)
		}
		if alternatives > maxAlternatives {
			e.warn(model.WarnParse, in.path, 0, "too many alternatives in one inline condition")
		}
	}
	if s.computed > maxComputed {
		e.warn(model.WarnParse, in.path, 0, "the values make the template too large")
	}
	return texts, true
}

// sanitiser writes the YAML of the templates in one file.
type sanitiser struct {
	src      string
	chart    *chart
	values   *valuesFile  // nil without a chart
	alone    map[int]bool // what standsAlone found, by position
	computed int          // bytes written that are not in the source
	output
}

// output is what the sanitiser knows about the text it is writing.
type output struct {
	out      strings.Builder
	segments []segment
	notes    []sourceNote
	hidden   []hiddenValue

	moved        int // how many "with" and "range" bodies we are in
	pass         int // which alternative of inline conditions to write
	alternatives int // the most alternatives seen
}

type sourceNote struct {
	offset  int
	message string
}

func (s *sanitiser) walk(list *parse.ListNode) {
	if list == nil {
		return
	}
	for _, n := range list.Nodes {
		switch n := n.(type) {
		case *parse.TextNode:
			s.write(string(n.Text), int(n.Pos), len(n.Text))
		case *parse.ActionNode:
			s.action(n)
		case *parse.TemplateNode:
			s.unresolved(int(n.Pos), false)
		case *parse.IfNode:
			s.condition(&n.BranchNode, false)
		case *parse.WithNode:
			s.condition(&n.BranchNode, true)
		case *parse.RangeNode:
			s.condition(&n.BranchNode, true)
		}
	}
}

// write adds YAML that was copied from the source, or computed at src.
func (s *sanitiser) write(yaml string, src, copied int) {
	s.segments = append(s.segments, segment{s.out.Len(), src, copied})
	s.out.WriteString(yaml)
}

func (s *sanitiser) newline() {
	if out := s.out.String(); out != "" && !strings.HasSuffix(out, "\n") {
		s.write("\n", s.segments[len(s.segments)-1].src, 0)
	}
}

func (s *sanitiser) action(n *parse.ActionNode) {
	if len(n.Pipe.Decl) > 0 {
		return
	}
	start, _ := s.span(int(n.Pos))
	if literal, ok := rawLiteral(n.Pipe); ok {
		s.write(literal.Text, int(literal.Pos)+1, len(literal.Text))
	} else if v, ok := s.resolve(n.Pipe); ok && v.text != "" && s.compute(len(v.text)) {
		s.write(v.text, start, 0)
	} else {
		out := s.out.Len()
		s.unresolved(int(n.Pos), isBlock(n.Pipe))
		if v.hidden != nil && strings.HasSuffix(s.out.String()[out:], model.Unknown) {
			s.hidden = append(s.hidden, hiddenValue{out, v.hidden.key, v.hidden.text})
		}
	}
}

// compute reports whether a value of some bytes still fits.
func (s *sanitiser) compute(size int) bool {
	s.computed += size
	return s.computed <= maxComputed
}

// rawLiteral returns the string of {{`...`}}, which can hold whole manifests.
func rawLiteral(p *parse.PipeNode) (*parse.StringNode, bool) {
	if len(p.Cmds) != 1 || len(p.Cmds[0].Args) != 1 {
		return nil, false
	}
	literal, ok := p.Cmds[0].Args[0].(*parse.StringNode)
	return literal, ok && strings.HasPrefix(literal.Quoted, "`")
}

// isBlock reports whether a pipeline produces a YAML block, not a scalar.
func isBlock(p *parse.PipeNode) bool {
	for i, c := range p.Cmds {
		function, ok := c.Args[0].(*parse.IdentifierNode)
		if !ok {
			continue
		}
		isLast := i == len(p.Cmds)-1
		if function.Ident == "toYaml" || isLast && (function.Ident == "nindent" || function.Ident == "indent") {
			return true
		}
	}
	return false
}

var (
	// opensBlock matches output whose last line expects its value.
	opensBlock = regexp.MustCompile(`^\s*(?:-\s+)*(?:-|(?:"[^"]*"|'[^']*'|[^\s:"']+):)$`)
	// emptyKey finds the key of the last line when it has no value yet.
	emptyKey = regexp.MustCompile(`^\s*(?:-\s+)*["']?([A-Za-z_-]+)["']?:$`)
)

// unresolved handles an action whose result is not known. Where a block can
// stand it writes nothing, in the middle of a line it writes a placeholder.
func (s *sanitiser) unresolved(pos int, isBlock bool) {
	start, end := s.span(pos)
	out := s.out.String()
	trims := strings.HasPrefix(s.src[start:], "{{-") && opensBlock.MatchString(lastLine(out, maxKey))
	if !isBlock && !trims && !s.standsAlone(pos) {
		s.write(model.Unknown, start, 0)
		return
	}
	if strings.HasSuffix(s.src[:end], "-}}") {
		s.newline() // the block would have ended its line
	}
	// A whole image or gate list is missing here.
	key := emptyKey.FindStringSubmatch(lastLine(strings.TrimRight(out[max(0, len(out)-maxLine):], " \t\r\n"), maxKey))
	switch {
	case key == nil:
	case key[1] == "image":
		s.notes = append(s.notes, sourceNote{start, "image name is templated: " + model.ClipReference(restOfLine(s.src[start:]))})
	case isGateKey(key[1]):
		s.notes = append(s.notes, sourceNote{start, noteTemplatedGates})
	}
}

// condition writes the branches of an if, with or range.
func (s *sanitiser) condition(n *parse.BranchNode, moves bool) {
	if s.standsAlone(int(n.Pos)) {
		s.newline()
		s.branch(n.List, moves)
		s.newline()
		s.walk(n.ElseList)
		s.newline()
		return
	}
	// "else if" is an if in the else branch, where it is inline as well.
	alternatives := 1
	for e := n; e != nil; e = elseIf(e) {
		alternatives++
	}
	s.alternatives = max(s.alternatives, alternatives)
	e, skip := n, s.pass
	for ; skip > 0; skip-- {
		next := elseIf(e)
		if next == nil {
			s.walk(e.ElseList)
			return
		}
		e, moves = next, false
	}
	s.branch(e.List, moves)
}

func elseIf(n *parse.BranchNode) *parse.BranchNode {
	if n.ElseList == nil || len(n.ElseList.Nodes) != 1 {
		return nil
	}
	if next, ok := n.ElseList.Nodes[0].(*parse.IfNode); ok {
		return &next.BranchNode
	}
	return nil
}

func (s *sanitiser) branch(list *parse.ListNode, moves bool) {
	if moves {
		s.moved++
		defer func() { s.moved-- }()
	}
	s.walk(list)
}

// span returns the action around a position, from "{{" to after "}}".
func (s *sanitiser) span(pos int) (start, end int) {
	start = max(strings.LastIndex(s.src[:pos], "{{"), 0)
	if n := strings.Index(s.src[pos:], "}}"); n >= 0 {
		return start, pos + n + len("}}")
	}
	return start, len(s.src)
}

// standsAlone reports whether the lines of an action hold only actions.
func (s *sanitiser) standsAlone(pos int) bool {
	alone, seen := s.alone[pos]
	if !seen {
		start, end := s.span(pos)
		alone = onlyActions(lastLine(s.src[:start], maxLine)) && onlyActions(restOfLine(s.src[end:]))
		s.alone[pos] = alone
	}
	return alone
}

// onlyActions reports whether a part of a line is blank but for actions.
func onlyActions(part string) bool {
	for {
		part = strings.TrimSpace(part)
		if part == "" {
			return true
		}
		_, rest, closed := strings.Cut(part, "}}")
		if !closed || !strings.HasPrefix(part, "{{") {
			return false
		}
		part = rest
	}
}
