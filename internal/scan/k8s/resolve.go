// SPDX-License-Identifier: Apache-2.0

package k8s

import (
	"strconv"
	"strings"
	"text/template/parse"

	"go.yaml.in/yaml/v3"
)

// value is the result of a pipeline. isEmpty is what the "default" function
// calls empty: "", 0, false and a missing key. hidden is a value that
// must not be shown.
type value struct {
	text    string
	isEmpty bool
	hidden  *hiddenValue
}

// resolve evaluates a pipeline of literals, chart values and the functions
// that only choose or format them. Anything else is not resolved.
func (s *sanitiser) resolve(p *parse.PipeNode) (value, bool) {
	if len(p.Decl) > 0 || len(p.Cmds) == 0 {
		return value{}, false
	}
	v, ok := s.command(p.Cmds[0].Args)
	for _, c := range p.Cmds[1:] {
		if !ok {
			break
		}
		function, isFunction := c.Args[0].(*parse.IdentifierNode)
		if !isFunction {
			return value{}, false
		}
		v, ok = s.apply(function.Ident, c.Args[1:], v)
	}
	return v, ok
}

// command evaluates the first command of a pipeline, where the value is the
// last argument of the function instead of being piped into it.
func (s *sanitiser) command(args []parse.Node) (value, bool) {
	v, ok := s.argument(args[len(args)-1])
	if len(args) == 1 || !ok {
		return v, ok
	}
	function, isFunction := args[0].(*parse.IdentifierNode)
	if !isFunction {
		return value{}, false
	}
	return s.apply(function.Ident, args[1:len(args)-1], v)
}

func (s *sanitiser) apply(function string, args []parse.Node, v value) (value, bool) {
	if function == "default" && len(args) == 1 {
		if v.isEmpty {
			return s.argument(args[0])
		}
		return v, true
	}
	if len(args) != 0 {
		return value{}, false
	}
	switch function {
	case "toString":
	case "trim":
		v.text = strings.TrimSpace(v.text)
	case "quote":
		if v.text != "" {
			v.text = strconv.Quote(v.text)
		}
	case "squote":
		if v.text != "" {
			v.text = "'" + v.text + "'"
		}
	default:
		return value{}, false
	}
	return v, true
}

func (s *sanitiser) argument(n parse.Node) (value, bool) {
	switch n := n.(type) {
	case *parse.StringNode:
		return value{text: n.Text, isEmpty: n.Text == ""}, true
	case *parse.NumberNode:
		return value{text: n.Text, isEmpty: n.Text == "0"}, true
	case *parse.FieldNode:
		if s.moved == 0 { // inside "with" and "range" the dot is something else
			return s.lookUp(n.Ident)
		}
	case *parse.VariableNode:
		if n.Ident[0] == "$" {
			return s.lookUp(n.Ident[1:])
		}
	case *parse.PipeNode:
		return s.resolve(n)
	}
	return value{}, false
}

// lookUp reads .Values.a.b or .Chart.Name from the chart.
func (s *sanitiser) lookUp(keys []string) (value, bool) {
	if s.chart == nil || len(keys) < 2 {
		return value{}, false
	}
	values, isShown := s.values, false
	switch {
	case keys[0] == "Values":
		keys = keys[1:]
	case keys[0] == "Chart" && len(keys) == 2 && (keys[1] == "Name" || keys[1] == "Version" || keys[1] == "AppVersion"):
		values, isShown = s.chart.meta, true
		keys = []string{strings.ToLower(keys[1][:1]) + keys[1][1:]}
	default:
		return value{}, false
	}
	n, known := values.at(keys)
	switch {
	case !known:
		return value{}, false
	case n == nil || n.Tag == "!!null":
		return value{isEmpty: true}, true
	case n.Kind != yaml.ScalarNode || len(n.Value) > maxReference || strings.Contains(n.Value, "{{"):
		return value{}, false
	}
	if !isShown && !values.shows(keys, n.Value) {
		return value{hidden: &hiddenValue{key: ".Values." + strings.Join(keys, "."), text: strings.TrimSpace(n.Value)}}, true
	}
	isZero := n.Value == "" || n.Tag == "!!bool" && strings.EqualFold(n.Value, "false") || n.Tag == "!!int" && n.Value == "0"
	return value{text: n.Value, isEmpty: isZero}, true
}
