// SPDX-License-Identifier: Apache-2.0

package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

// Merge returns embedded plus custom, sorted by ID. A custom rule replaces the
// embedded rule with the same ID.
func Merge(embedded, custom []*model.Rule) []*model.Rule {
	merged := slices.Clone(custom)
	for _, rule := range embedded {
		if findRule(custom, rule.ID) == nil {
			merged = append(merged, rule)
		}
	}
	sortByID(merged)
	return merged
}

func sortByID(rules []*model.Rule) {
	slices.SortStableFunc(rules, func(a, b *model.Rule) int { return strings.Compare(a.ID, b.ID) })
}

func findRule(rules []*model.Rule, id string) *model.Rule {
	i := slices.IndexFunc(rules, func(r *model.Rule) bool { return r.ID == id })
	if i < 0 {
		return nil
	}
	return rules[i]
}

// Select keeps the rules whose ID is listed; an unknown ID is an error, and so
// is an empty list, which would select nothing and look clean.
func Select(rules []*model.Rule, ids []string) ([]*model.Rule, error) {
	if len(ids) == 0 {
		return nil, errors.New("no advisory ID given")
	}
	wanted := map[string]bool{}
	var errs []error
	for _, id := range ids {
		id = strings.TrimSpace(id)
		switch {
		case id == "":
			errs = append(errs, errors.New("empty advisory ID"))
		case findRule(rules, id) == nil:
			errs = append(errs, fmt.Errorf("no advisory %q in the catalog%s", id, didYouMean(rules, id)))
		}
		wanted[id] = true
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	var selected []*model.Rule
	for _, rule := range rules {
		if wanted[rule.ID] {
			selected = append(selected, rule)
		}
	}
	return selected, nil
}

func didYouMean(rules []*model.Rule, text string) string {
	if ids := similarIDs(rules, text); len(ids) > 0 {
		return "; did you mean " + strings.Join(ids, " or ") + "?"
	}
	return ""
}

const (
	maxTypos  = 2
	minLength = 8 // shorter texts are within two typos of too much
)

// cveID is the start of an identifier that is never a component name.
var cveID = regexp.MustCompile(`^(?i:cve|ghsa)[^A-Za-z]`)

// similarIDs returns the rules a mistyped advisory can mean: the same letters
// and digits, the CVE a rule mentions, at least two words of the ID, or an ID
// within two typos.
func similarIDs(rules []*model.Rule, text string) []string {
	if strings.Contains(text, "/") {
		return nil
	}
	words := idWords(text)
	key := strings.Join(words, "")
	var ids []string
	for _, rule := range rules {
		ruleWords := idWords(rule.ID)
		ruleKey := strings.Join(ruleWords, "")
		if key != "" && key == ruleKey {
			return []string{rule.ID}
		}
		isPart := len(words) > 1 && !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(ruleWords, w) })
		isTypo := len(key) >= minLength && withinTypos(key, ruleKey)
		if isPart || isTypo || (cveID.MatchString(text) && mentions(rule, words)) {
			ids = append(ids, rule.ID)
		}
	}
	return ids
}

func idWords(text string) []string {
	return strings.FieldsFunc(strings.ToUpper(text), func(r rune) bool {
		return (r < 'A' || r > 'Z') && (r < '0' || r > '9')
	})
}

// mentions reports whether the text of a rule names the CVE.
func mentions(rule *model.Rule, words []string) bool {
	texts := append([]string{rule.Title, rule.Remediation}, rule.References...)
	for _, matcher := range rule.Matchers {
		texts = append(texts, matcher.Note)
	}
	id := regexp.MustCompile(`(?i)\b` + strings.Join(words, "-") + `\b`)
	return id.MatchString(strings.Join(texts, "\n"))
}

// withinTypos reports whether a becomes b with at most maxTypos inserted,
// removed or changed characters (Levenshtein distance).
func withinTypos(a, b string) bool {
	if len(a)-len(b) > maxTypos || len(b)-len(a) > maxTypos {
		return false
	}
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			changed := diagonal
			if a[i] != b[j] {
				changed++
			}
			diagonal = row[j+1]
			row[j+1] = min(changed, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)] <= maxTypos
}
