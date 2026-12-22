// SPDX-License-Identifier: Apache-2.0

package remote

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"sync"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan"
)

const (
	symlinkMode = "120000"

	// maxRepoMiB limits what one repository keeps in memory.
	maxRepoMiB = 256
)

// entry is one line of a git tree.
type entry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	Type string `json:"type"`
	SHA  string `json:"sha"`
	Size int64  `json:"size"`
}

// file is the outcome of a download.
type file struct {
	data []byte
	err  error
}

// download holds the files of one repository.
type download struct {
	client *client
	name   string
	blobs  map[string]entry
	mu     sync.Mutex
	files  map[string]file
}

// read downloads the files of one repository that the scan needs. It returns
// no repository when the tree cannot be read, when the repository is empty and
// when the rate limit leaves it unfinished.
func (c *client) read(ctx context.Context, r repository, extraIgnore []byte) (*model.Repo, []model.Warning) {
	entries, truncated, err := c.tree(ctx, r)
	if err != nil {
		var failed *requestError
		if errors.As(err, &failed) && failed.status == http.StatusConflict {
			return nil, nil // GitHub's answer for a repository without a commit
		}
		return nil, []model.Warning{failure(r.FullName, "", err)}
	}

	d := &download{client: c, name: r.FullName, blobs: map[string]entry{}, files: map[string]file{}}
	var paths, links, submodules []string
	for _, e := range entries {
		switch {
		case e.Type == "commit":
			submodules = append(submodules, e.Path)
		case e.Type != "blob":
		case e.Mode == symlinkMode:
			links = append(links, e.Path)
		default:
			paths = append(paths, e.Path)
			d.blobs[e.Path] = e
		}
	}
	// The ignore file first: what it names is never requested.
	if _, ok := d.blobs[scan.IgnoreFile]; ok {
		d.fetch(ctx, scan.IgnoreFile)
	}
	ignore := d.files[scan.IgnoreFile].data
	paths = scan.Filter(paths, ignore, extraIgnore)
	warnings := sharedPaths(r.FullName, paths)
	paths, cut := d.withinTotal(slices.Compact(paths))
	warnings = append(warnings, cut...)
	for _, link := range scan.Filter(links, ignore, extraIgnore) {
		warnings = append(warnings, model.Warning{
			Code: model.NoteSymlink, Repo: r.FullName, File: link, Message: "symbolic link not followed",
		})
	}
	for _, dir := range submodules {
		// Filter knows files, so it is asked about some inside.
		inside := []string{dir + "/Dockerfile", dir + "/package.json", dir + "/main.tf"}
		if len(scan.Filter(inside, ignore, extraIgnore)) > 0 {
			warnings = append(warnings, model.Warning{
				Code: model.NoteNested, Repo: r.FullName, File: dir, Message: "submodule not read; scan its repository as well",
			})
		}
	}
	parallel(maxRequests, paths, func(path string) {
		if path != scan.IgnoreFile {
			d.fetch(ctx, path)
		}
	})

	if truncated {
		warnings = append(warnings, model.Warning{
			Code: model.WarnTruncated, Repo: r.FullName,
			Message: "GitHub returned only a part of the file tree; the other files were not scanned",
		})
	}
	failed, err := d.failures(ctx)
	if err != nil {
		return nil, []model.Warning{failure(r.FullName, "", err)}
	}
	return &model.Repo{Name: r.FullName, Files: paths, Read: d.read}, append(warnings, failed...)
}

// failures describes the files that were not downloaded, in no order. The
// error says that the repository was left unfinished.
func (d *download) failures(ctx context.Context) ([]model.Warning, error) {
	var warnings []model.Warning
	for path, f := range d.files {
		switch {
		case f.err == nil:
		case errors.Is(f.err, errRateLimit) || ctx.Err() != nil:
			return nil, f.err
		case errors.Is(f.err, model.ErrTooLarge):
			// Word for word what an extractor reports, so that the two become one.
			warning := model.ReadWarning(path, f.err)
			warning.Repo = d.name
			warnings = append(warnings, warning)
		default:
			warnings = append(warnings, failure(d.name, path, f.err))
		}
	}
	return warnings, nil
}

// tree lists the default branch, by its full name: a tag can have the same short
// one. A slash in it must be escaped.
func (c *client) tree(ctx context.Context, r repository) (entries []entry, truncated bool, err error) {
	u, err := c.url("/repos/" + r.FullName + "/git/trees/" + url.PathEscape("refs/heads/"+r.DefaultBranch) + "?recursive=1")
	if err != nil {
		return nil, false, err
	}
	var answer struct {
		Tree      []entry `json:"tree"`
		Truncated bool    `json:"truncated"`
	}
	if _, err = c.getJSON(ctx, u, &answer); err != nil {
		return nil, false, err
	}
	if answer.Tree == nil {
		return nil, false, unexpected(u)
	}
	return answer.Tree, answer.Truncated, nil
}

// sharedPaths warns about paths that occur more than once. Git allows any byte
// in a path, JSON does not: names that differ only in bytes that are not UTF-8
// become equal.
func sharedPaths(repo string, sorted []string) []model.Warning {
	var warnings []model.Warning
	for i := 1; i < len(sorted); i++ {
		if sorted[i] == sorted[i-1] {
			warnings = append(warnings, failure(repo, sorted[i],
				errors.New("several files have this path in the answer of GitHub; only one was read")))
		}
	}
	return warnings
}

// withinTotal cuts the sorted paths where their sizes add up to more than
// maxRepoMiB. CODEOWNERS and the ignore file count first and always stay: they
// decide about all the others.
func (d *download) withinTotal(paths []string) ([]string, []model.Warning) {
	var total int64
	isMeta := func(path string) bool { return model.Classify(path) == model.FileMeta }
	add := func(path string) {
		if size := d.blobs[path].Size; size <= model.MaxFileSize { // a larger one is not downloaded
			total += size
		}
	}
	for _, path := range paths {
		if isMeta(path) {
			add(path)
		}
	}
	var kept, left []string
	for _, path := range paths {
		if isMeta(path) {
			kept = append(kept, path)
			continue
		}
		if add(path); total > maxRepoMiB<<20 {
			left = append(left, path)
		} else {
			kept = append(kept, path)
		}
	}
	if len(left) == 0 {
		return kept, nil
	}
	return kept, []model.Warning{{
		Code: model.WarnTruncated, Repo: d.name, File: left[0],
		Message: fmt.Sprintf("the files to scan add up to more than %d MiB; "+
			"this file and all later ones in path order were not scanned (%d files)", maxRepoMiB, len(left)),
	}}
}

func (d *download) fetch(ctx context.Context, path string) {
	var f file
	if blob := d.blobs[path]; blob.Size > model.MaxFileSize {
		f.err = model.ErrTooLarge
	} else {
		f.data, f.err = d.client.blob(ctx, d.name, blob.SHA)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.files[path] = f
}

func (c *client) blob(ctx context.Context, repo, sha string) ([]byte, error) {
	u, err := c.url("/repos/" + repo + "/git/blobs/" + url.PathEscape(sha))
	if err != nil {
		return nil, err
	}
	a, err := c.get(ctx, u, "application/vnd.github.raw+json", model.MaxFileSize)
	return a.body, err
}

// read is model.Repo.Read. The reason of a failed download is in the warning
// that Each returns.
func (d *download) read(path string) ([]byte, error) {
	f, ok := d.files[path]
	switch {
	case !ok:
		return nil, fs.ErrNotExist
	case f.err != nil && !errors.Is(f.err, model.ErrTooLarge):
		return nil, errors.New("download failed")
	}
	return f.data, f.err
}
