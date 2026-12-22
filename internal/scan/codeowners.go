// SPDX-License-Identifier: Apache-2.0

package scan

import (
	"regexp"
	"slices"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/pathmatch"
)

// codeownersLocations in GitHub's order; only the first that exists counts.
var codeownersLocations = []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}

// maxCodeowners is GitHub's limit: a file that is not under 3 MB is not loaded.
const maxCodeowners = 3 << 20

// ownerSyntax accepts @user, @org/team and an e-mail address.
var ownerSyntax = regexp.MustCompile(`\A(?:@[\w-]+(?:/[\w.-]+)?|[^@\s]+@[^@\s]+)\z`)

type ownerLine struct {
	pattern *pathmatch.Pattern
	owners  []string
}

// Owners parses a CODEOWNERS file and returns a lookup from path to owners.
// The last matching line wins; a line GitHub calls invalid is skipped.
func Owners(codeowners []byte) func(path string) []string {
	var lines []ownerLine
	if len(codeowners) < maxCodeowners {
		for text := range strings.Lines(strings.TrimPrefix(string(codeowners), "\uFEFF")) {
			if line, ok := parseOwnerLine(text); ok {
				lines = append(lines, line)
			}
		}
	}
	return func(path string) []string {
		for _, line := range slices.Backward(lines) {
			if line.pattern.Match(path, false) {
				return line.owners
			}
		}
		return nil
	}
}

func parseOwnerLine(text string) (ownerLine, bool) {
	words := ownerWords(strings.TrimRight(text, "\r\n"))
	// GitHub documents that "\#" does not escape a comment.
	if len(words) == 0 || strings.HasPrefix(words[0], `\#`) {
		return ownerLine{}, false
	}
	owners := words[1:]
	if slices.ContainsFunc(owners, func(owner string) bool { return !ownerSyntax.MatchString(owner) }) {
		return ownerLine{}, false
	}
	pattern, err := pathmatch.Compile(words[0], pathmatch.Codeowners)
	return ownerLine{pattern: pattern, owners: owners}, err == nil
}

// ownerWords splits on blanks that no backslash escapes, up to a "#" at the
// start of a word. Backslashes stay: they belong to the pattern.
func ownerWords(line string) []string {
	var words []string
	start := -1
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case c == ' ' || c == '\t':
			if start >= 0 {
				words = append(words, line[start:i])
				start = -1
			}
			continue
		case c == '#' && start < 0:
			return words
		case c == '\\':
			if start < 0 {
				start = i
			}
			i++ // the escaped character
		case start < 0:
			start = i
		}
	}
	if start >= 0 {
		words = append(words, line[start:])
	}
	return words
}

// repoOwners finds and parses the CODEOWNERS file of a repository.
func repoOwners(repo *model.Repo) (func(path string) []string, []model.Warning) {
	for _, path := range codeownersLocations {
		if !repo.Has(path) {
			continue
		}
		content, err := repo.Read(path)
		if err != nil {
			return Owners(nil), []model.Warning{model.ReadWarning(path, err)}
		}
		return Owners(content), nil
	}
	return Owners(nil), nil
}
