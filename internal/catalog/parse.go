// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/alexremn/fleet-bom/internal/model"
)

const (
	schemaVersion = "1"

	// The decoder compares the keys of a mapping pairwise, so a mapping with
	// many keys would keep it busy for minutes. A rule has seven.
	maxKeys = 32
	// maxDepth is far above the six levels of a rule file.
	maxDepth = 20
)

// parseFile decodes and validates one file. Every error names the rule and the
// field; the caller adds the file. The rules are returned even when there are
// errors, so that the caller can look for duplicate IDs.
func parseFile(data []byte) ([]*model.Rule, []error) {
	root, err := parseTree(data)
	if err != nil {
		return nil, []error{err}
	}
	var tree treeCheck
	if err := tree.walk(root, "", 0); err != nil {
		return nil, []error{err}
	}
	if err := checkSchemaVersion(root); err != nil {
		return nil, []error{err}
	}
	errs := tree.errs

	// The strict decoder works on bytes only, hence the second pass.
	var file model.CatalogFile
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	var typeError *yaml.TypeError
	switch err := decoder.Decode(&file); {
	case errors.As(err, &typeError):
		for _, text := range typeError.Errors {
			errs = append(errs, tree.locate(text))
		}
	case err != nil:
		return nil, []error{trimYAML(err)}
	}

	if len(file.Rules) == 0 {
		errs = append(errs, errors.New("rules: at least one is required"))
	}
	var rules []*model.Rule
	for i := range file.Rules {
		rule := &file.Rules[i]
		for _, err := range validateRule(rule) {
			errs = append(errs, fmt.Errorf("%s: %w", ruleLabel(rule.ID, i), err))
		}
		rules = append(rules, rule)
	}
	return rules, errs
}

// parseTree reads the only document of a file.
func parseTree(data []byte) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document, second yaml.Node
	err := decoder.Decode(&document)
	if errors.Is(err, io.EOF) {
		return nil, errors.New("the file is empty")
	}
	if err != nil {
		return nil, trimYAML(err)
	}
	if err := decoder.Decode(&second); err == nil {
		return nil, errors.New("more than one YAML document")
	} else if !errors.Is(err, io.EOF) {
		return nil, trimYAML(err)
	}
	root := document.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("expected a mapping with schema_version and rules")
	}
	return root, nil
}

func trimYAML(err error) error {
	return errors.New(strings.TrimPrefix(err.Error(), "yaml: "))
}

// checkSchemaVersion runs before the strict decoder: a file of a later format
// should be reported as that and not as a list of unknown fields.
func checkSchemaVersion(root *yaml.Node) error {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "schema_version" {
			continue
		}
		if value := root.Content[i+1].Value; value != schemaVersion {
			return fmt.Errorf("schema_version: %s is not supported; this fleet-bom reads %s", plain(value), schemaVersion)
		}
		return nil
	}
	return errors.New("schema_version: is required (the current one is " + schemaVersion + ")")
}

// plain quotes a value unless it is a short number.
func plain(value string) string {
	if _, err := strconv.ParseUint(value, 10, 32); err == nil {
		return value
	}
	return strconv.Quote(value)
}

// treeCheck finds what the decoder accepts in silence although it changes the
// meaning of a rule, and bounds what the decoder has to do.
type treeCheck struct {
	errs  []error
	rules []rulePosition
}

type rulePosition struct {
	line  int
	label string
}

// walk returns an error only when the decoder must not see the file. Aliases
// are not followed: the node they point to is visited where it is defined.
func (c *treeCheck) walk(n *yaml.Node, path string, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("line %d: nested too deeply", n.Line)
	}
	if n.Kind == yaml.MappingNode && len(n.Content) > 2*maxKeys {
		return fmt.Errorf("line %d: more than %d keys in one mapping", n.Line, maxKeys)
	}
	if tag := n.ShortTag(); n.Style&yaml.TaggedStyle != 0 && !strings.HasPrefix(tag, "!!") {
		// An unquoted "!=2 <4" is the tag "!=2" and the value "<4".
		c.errs = append(c.errs, fmt.Errorf("%sunexpected YAML tag %q; put the value in quotes", path, tag))
	}
	for i, child := range n.Content {
		childPath := path
		switch {
		case n.Kind == yaml.SequenceNode && path == "rules: ":
			label := ruleLabel(ruleID(child), i)
			c.rules = append(c.rules, rulePosition{child.Line, label})
			childPath = label + ": "
		case n.Kind == yaml.SequenceNode:
			childPath = fmt.Sprintf("%s[%d]: ", strings.TrimSuffix(path, ": "), i)
		case n.Kind == yaml.MappingNode && i%2 == 1:
			childPath = path + n.Content[i-1].Value + ": "
			c.checkEmpty(n.Content[i-1].Value, child, childPath)
		}
		if err := c.walk(child, childPath, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// checkEmpty reports an optional field of a matcher that is present without a
// value. Decoded it would look absent, and an absent version means every version.
func (c *treeCheck) checkEmpty(key string, value *yaml.Node, path string) {
	switch key {
	case "kind", "version", "severity", "note":
	default:
		return
	}
	if !strings.Contains(path, "matchers[") {
		return
	}
	if value.Kind == yaml.AliasNode {
		value = value.Alias
	}
	isEmpty := value.ShortTag() == "!!null" || (value.Value == "" && strings.HasPrefix(value.ShortTag(), "!!"))
	if value.Kind == yaml.ScalarNode && isEmpty {
		c.errs = append(c.errs, fmt.Errorf("%sis empty; give a value or remove the key", path))
	}
}

func ruleID(rule *yaml.Node) string {
	for i := 0; i+1 < len(rule.Content) && rule.Kind == yaml.MappingNode; i += 2 {
		if rule.Content[i].Value == "id" {
			return rule.Content[i+1].Value
		}
	}
	return ""
}

// ruleLabel names a rule in an error: by ID when it has a valid one.
func ruleLabel(id string, index int) string {
	if idPattern.MatchString(id) {
		return "rule " + id
	}
	return fmt.Sprintf("rules[%d]", index)
}

var (
	errorLine    = regexp.MustCompile(`^line (\d+): `)
	unknownField = regexp.MustCompile(`(?s)^(line \d+: )field (.*) not found in type \S+$`)
)

// locate adds the rule to a decoder error such as
// "line 9: field versions not found in type model.Matcher".
func (c *treeCheck) locate(text string) error {
	label := ""
	if m := errorLine.FindStringSubmatch(text); m != nil {
		line, _ := strconv.Atoi(m[1]) // digits only; 0 on overflow matches no rule
		for _, rule := range c.rules {
			if rule.line <= line {
				label = rule.label + ": "
			}
		}
	}
	if m := unknownField.FindStringSubmatch(text); m != nil {
		text = m[1] + "unknown field " + strconv.Quote(m[2])
	}
	return errors.New(label + text)
}
