// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/remote"
	"github.com/alexremn/fleet-bom/internal/scan"
)

// source says which repositories to read: directories, or GitHub.
type source struct {
	paths       []string
	isRemote    bool
	org         string
	repos       []string
	extraIgnore []byte
}

// sourceFlags are the flags that scan and query share for it.
type sourceFlags struct {
	ignoreFile string
	org        string
	repos      []string
}

func (f *sourceFlags) add(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVar(&f.ignoreFile, "ignore-file", "",
		"extra ignore `file` (.gitignore syntax) for every repository, besides its own .fleet-bom-ignore")
	flags.StringVar(&f.org, "org", "",
		"read every repository of a GitHub `organisation` that GITHUB_TOKEN can see, without cloning")
	flags.StringSliceVar(&f.repos, "repos", nil, "read these GitHub repositories (`owner/name,...`), without cloning")
}

// source checks the flags together with the positional paths. A flag that was
// given but is empty (an unset shell variable) is an error further down, never
// a scan of something else.
func (f *sourceFlags) source(cmd *cobra.Command, paths []string) (source, error) {
	src := source{paths: paths, org: f.org, repos: f.repos}
	src.isRemote = cmd.Flags().Changed("org") || cmd.Flags().Changed("repos")
	if src.isRemote && len(paths) > 0 {
		return source{}, fmt.Errorf("--org and --repos read from GitHub and take no path: %s", strings.Join(paths, " "))
	}
	// Next to the other flag an empty one would go unnoticed.
	if f.org != "" && cmd.Flags().Changed("repos") && len(f.repos) == 0 {
		return source{}, errors.New("--repos is empty")
	}
	if len(f.repos) > 0 && cmd.Flags().Changed("org") && strings.TrimSpace(f.org) == "" {
		return source{}, errors.New("--org is empty")
	}
	if !src.isRemote && len(paths) == 0 {
		src.paths = []string{"."}
	}
	if cmd.Flags().Changed("ignore-file") {
		content, err := os.ReadFile(f.ignoreFile)
		if err != nil {
			return source{}, fmt.Errorf("--ignore-file: %w", err)
		}
		src.extraIgnore = content
	}
	return src, nil
}

// String names the source as the user gave it.
func (s source) String() string {
	if !s.isRemote {
		return strings.Join(s.paths, ", ")
	}
	var parts []string
	if s.org != "" {
		parts = append(parts, "--org "+s.org)
	}
	if len(s.repos) > 0 {
		parts = append(parts, "--repos "+strings.Join(s.repos, ","))
	}
	return strings.Join(parts, " ")
}

// inventory collects the results of repositories that are scanned in parallel.
type inventory struct {
	mu         sync.Mutex
	repos      []string
	files      int
	components []model.Component
	warnings   []model.Warning
}

// add scans one repository.
func (inv *inventory) add(repo *model.Repo) {
	comps, warnings := scan.Run(repo, extractors)
	files := 0
	for _, path := range repo.Files {
		// The others only say something about the files that are scanned.
		if t := model.Classify(path); t != model.FileMeta && t != model.FileTerraformVars {
			files++
		}
	}
	inv.mu.Lock()
	defer inv.mu.Unlock()
	inv.repos = append(inv.repos, repo.Name)
	inv.files += files
	inv.components = append(inv.components, comps...)
	inv.warnings = append(inv.warnings, warnings...)
}

// collect reads and scans the source. It returns as soon as ctx is cancelled;
// the work that is still running is abandoned, because the program ends.
func (c *cli) collect(ctx context.Context, src source) (*inventory, error) {
	inv := &inventory{}
	done := make(chan error, 1)
	go func() { done <- c.read(ctx, src, inv) }()
	select {
	case <-ctx.Done():
	case err := <-done:
		if ctx.Err() == nil {
			return inv, err
		}
	}
	return nil, errors.New("interrupted")
}

func (c *cli) read(ctx context.Context, src source, inv *inventory) (err error) {
	defer recoverTo(&err)
	read := c.readLocal
	if src.isRemote {
		read = c.readGitHub
	}
	warnings, err := read(ctx, src, inv)
	inv.warnings = model.SortWarnings(append(inv.warnings, warnings...))
	return err
}

func (c *cli) readLocal(ctx context.Context, src source, inv *inventory) ([]model.Warning, error) {
	repos, warnings, err := scan.Discover(src.paths, scan.Options{ExtraIgnore: src.extraIgnore})
	if err != nil {
		return nil, err
	}
	return warnings, inv.addAll(ctx, repos)
}

// addAll scans several repositories at a time.
func (inv *inventory) addAll(ctx context.Context, repos []*model.Repo) error {
	var running sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	errs := make([]error, len(repos))
	for i, repo := range repos {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		running.Go(func() {
			defer func() { <-slots }()
			defer recoverTo(&errs[i])
			inv.add(repo)
		})
	}
	running.Wait()
	return cmp.Or(errs...)
}

func (c *cli) readGitHub(ctx context.Context, src source, inv *inventory) ([]model.Warning, error) {
	return remote.Each(ctx, remote.Config{
		BaseURL:     c.getenv("GITHUB_API_URL"),
		Token:       cmp.Or(c.getenv("GITHUB_TOKEN"), c.getenv("GH_TOKEN")),
		Org:         src.org,
		Repos:       src.repos,
		ExtraIgnore: src.extraIgnore,
		UserAgent:   "fleet-bom/" + version,
		Log:         c.stderr,
	}, inv.add)
}
