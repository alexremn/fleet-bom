// SPDX-License-Identifier: Apache-2.0

// Package catalog loads, validates and applies rules.
package catalog

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	seeds "github.com/alexremn/fleet-bom/catalog"
	"github.com/alexremn/fleet-bom/internal/model"
)

// maxFileSize bounds one catalog file. A rule has about one KiB.
const maxFileSize = 1 << 20

// Embedded returns the seed rules, validated, sorted by ID.
func Embedded() ([]*model.Rule, error) {
	entries, err := seeds.FS.ReadDir(".")
	if err != nil {
		return nil, err
	}
	var l loader
	for _, entry := range entries {
		if !isYAML(entry.Name()) {
			continue
		}
		file := "catalog/" + entry.Name()
		data, err := seeds.FS.ReadFile(entry.Name())
		if err != nil {
			return nil, err
		}
		l.add(file, "embedded", data)
	}
	return l.result()
}

// Load reads custom rules from files and directories (a directory is read one
// level deep, *.yaml and *.yml in name order). Every error found is joined.
func Load(paths []string) ([]*model.Rule, error) {
	var l loader
	for _, path := range paths {
		files, err := ruleFiles(path)
		if err != nil {
			l.errs = append(l.errs, err)
			continue
		}
		for _, file := range files {
			data, err := readFile(file)
			if err != nil {
				l.errs = append(l.errs, err)
				continue
			}
			l.add(file, path, data)
		}
	}
	return l.result()
}

// loader collects the rules and errors of one set of files.
type loader struct {
	rules []*model.Rule
	files map[string]string // rule ID to the file that defines it
	errs  []error
}

func (l *loader) add(file, source string, data []byte) {
	rules, errs := parseFile(data)
	for i, rule := range rules {
		rule.Source = source
		if first, taken := l.files[rule.ID]; taken {
			errs = append(errs, fmt.Errorf("%s: id: already used in %s", ruleLabel(rule.ID, i), first))
		} else if idPattern.MatchString(rule.ID) {
			if l.files == nil {
				l.files = map[string]string{}
			}
			l.files[rule.ID] = file
		}
	}
	l.rules = append(l.rules, rules...)
	for i, err := range errs {
		if i == maxErrors {
			l.errs = append(l.errs, fmt.Errorf("%s: %d more errors", file, len(errs)-maxErrors))
			break
		}
		l.errs = append(l.errs, fmt.Errorf("%s: %w", file, err))
	}
}

// maxErrors bounds what one file can print.
const maxErrors = 100

func (l *loader) result() ([]*model.Rule, error) {
	if len(l.errs) > 0 {
		return nil, errors.Join(l.errs...)
	}
	sortByID(l.rules)
	return l.rules, nil
}

// ruleFiles returns the files behind one --catalog argument. A directory
// without rule files is an error: it would pass for a catalog that finds nothing.
func ruleFiles(path string) ([]string, error) {
	if path == "" {
		return nil, errors.New("empty catalog path")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	entries, err := os.ReadDir(path) // sorted by name
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if isYAML(entry.Name()) && !entry.IsDir() {
			files = append(files, filepath.Join(path, entry.Name()))
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s: no *.yaml or *.yml file in this directory", path)
	}
	return files, nil
}

func isYAML(name string) bool {
	return slices.Contains([]string{".yaml", ".yml"}, strings.ToLower(filepath.Ext(name)))
}

func readFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("%s: larger than %d MiB", path, maxFileSize>>20)
	}
	return data, nil
}
