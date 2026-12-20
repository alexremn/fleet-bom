// SPDX-License-Identifier: Apache-2.0

// Package model holds the types every other package exchanges: the BOM
// (components), the catalog (rules), findings, warnings and the report.
package model

import (
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/alexremn/fleet-bom/internal/redact"
	"github.com/alexremn/fleet-bom/internal/version"
)

// Kind is the user-visible type of a component. It is the prefix of a query
// selector and the "kind" of a catalog matcher.
type Kind string

const (
	KindRuntime       Kind = "runtime"            // language runtime or tool: node, php, python, go
	KindImage         Kind = "image"              // container image reference
	KindAction        Kind = "gha-action"         // GitHub Actions "uses:" target
	KindActionRuntime Kind = "gha-runtime"        // "runs.using" of a local action.yml (node20)
	KindFeatureGate   Kind = "k8s-feature-gate"   // Kubernetes feature gate that is set anywhere
	KindAPI           Kind = "k8s-api"            // apiVersion/Kind of a manifest: policy/v1beta1/PodDisruptionBudget
	KindPlatform      Kind = "platform"           // managed service version: eks, postgres, aurora-postgresql
	KindProvider      Kind = "terraform-provider" // hashicorp/aws
	KindChart         Kind = "helm-chart"         // a chart or a chart dependency
)

// Kinds lists every Kind in display order.
var Kinds = []Kind{
	KindRuntime, KindImage, KindAction, KindActionRuntime, KindFeatureGate,
	KindAPI, KindPlatform, KindProvider, KindChart,
}

// Unknown marks a part of a value that could not be resolved statically (a
// template action, an expression, a variable without a default). Extractors
// substitute it before parsing; it never reaches output.
const Unknown = "\uFFFD"

// Source names where a component was declared.
const (
	SourceDockerfile = "dockerfile"
	SourceKubernetes = "kubernetes"
	SourceHelm       = "helm"
	SourceTerraform  = "terraform"
	SourceTerragrunt = "terragrunt"
	SourceActions    = "github-actions"
	SourceManifest   = "manifest"
	SourceYAML       = "yaml" // neither a Kubernetes manifest nor part of a chart
)

// MaxComponents is how many components an extractor reports for one repository.
// Real repositories have thousands; without a limit a hostile one could fill the
// memory. An extractor that stops here gives one WarnTooLarge warning.
const MaxComponents = 200_000

// Component is one BOM entry: something that runs, at one place.
type Component struct {
	Kind      Kind
	Name      string       // canonical name, see New
	Qualified string       // images only: registry and path, "docker.io/library/node"
	Partial   bool         // images only: the registry or the start of the path of Qualified (of Hidden when set) is not known
	Version   string       // version text after resolution; "" when none
	Spec      version.Spec // Version parsed; zero value means unknown
	Raw       string       // the reference as written in the file, at most 200 bytes
	Via       string       // how the value was derived: "ARG NODE_VERSION", "matrix.node"
	Source    string       // one of the Source constants
	Repo      string       // set by scan.Run
	File      string       // repo-relative, slash-separated
	Line      int          // 1-based
	Owners    []string     // set by scan.Run from CODEOWNERS
	Assumed   string       // why Kind and Name are a guess, "" when they are not; such a finding is never Confirmed

	// Hidden is the real name (for an image the qualified reference without
	// tag) when Name must not be shown, else "". A value from a variable file
	// can be a secret, so Name and Qualified hold the expression ("${var.b}");
	// yet a name that is not shown must still match, or the scan reads as clean.
	// Only catalog.Match and the removal of duplicates use it. It must never
	// reach an output, an error, a warning or a visible order.
	Hidden string `json:"-"`
}

// New builds a component without a location. For KindRuntime the name goes
// through CanonicalName; for KindAPI and KindFeatureGate it is kept as written;
// every other kind is lower-cased. Raw defaults to ver.
func New(kind Kind, name, ver string, spec version.Spec) Component {
	switch kind {
	case KindRuntime:
		name = CanonicalName(name)
	case KindAPI, KindFeatureGate:
	default:
		name = strings.ToLower(name)
	}
	ver = strings.ReplaceAll(ver, Unknown, "?")
	return Component{Kind: kind, Name: name, Version: ver, Spec: spec, Raw: ClipRaw(ver)}
}

// NewGate builds a feature-gate component; value is "true", "false" or "".
func NewGate(name, value string) Component {
	c := New(KindFeatureGate, name, "", version.Spec{})
	c.Raw = name
	if value != "" {
		c.Raw += "=" + value
	}
	return c
}

// maxRaw is the length of Component.Raw in bytes.
const maxRaw = 200

// maxRedacted is how much of a text is searched for credentials before it is
// cut: more than any address needs.
const maxRedacted = 16 << 10

// ClipRaw makes source text fit for Component.Raw and messages: addresses
// without credentials, "?" for Unknown, and at most 200 bytes, cut between two
// characters.
func ClipRaw(s string) string { return clip(redact.URLs(s[:min(len(s), maxRedacted)])) }

// ClipReference is ClipRaw for text that holds references to images or charts.
func ClipReference(s string) string {
	return clip(redact.Reference(s[:min(len(s), maxRedacted)]))
}

func clip(s string) string {
	s = strings.ReplaceAll(s, Unknown, "?")
	if len(s) <= maxRaw {
		return s
	}
	end := maxRaw
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

// Warning is something the scan could not do, or could only do in part.
type Warning struct {
	Code    string
	Repo    string
	File    string
	Line    int // 0 when not known
	Message string
}

// Codes for which Incomplete is true: the scan result cannot be called clean.
const (
	WarnParse     = "parse-error"
	WarnRead      = "read-error"
	WarnTooLarge  = "file-too-large"
	WarnFetch     = "fetch-error"
	WarnTruncated = "tree-truncated"
	WarnInternal  = "internal-error" // a defect of fleet-bom itself
)

// Codes that are notes: inherent limits of static analysis.
const (
	NoteUnresolved = "unresolved"        // a reference whose name could not be resolved
	NoteFallback   = "template-fallback" // a templated document read line by line
	NoteNested     = "nested-repository" // a repository inside another one
	NoteSymlink    = "symlink-skipped"   // a symbolic link the walk did not follow
	NoteEmpty      = "nothing-to-scan"   // an argument that holds no supported file
)

// Redact removes the credentials from what an output shows of the component.
func (c *Component) Redact() {
	for _, text := range []*string{&c.Name, &c.Qualified, &c.Version, &c.Raw, &c.Via} {
		*text = redact.URLs(*text)
	}
}

// Redact removes the credentials from the message.
func (w *Warning) Redact() { w.Message = redact.URLs(w.Message) }

// Incomplete reports whether the warning means part of the input was not scanned.
func (w Warning) Incomplete() bool {
	switch w.Code {
	case NoteUnresolved, NoteFallback, NoteNested, NoteSymlink, NoteEmpty:
		return false
	}
	return true
}

// MaxFileSize is the largest file an extractor reads.
const MaxFileSize = 10 << 20

// ErrTooLarge is returned by Repo.Read for a file above MaxFileSize.
var ErrTooLarge = errors.New("file is larger than 10 MiB")

// ErrIgnored is returned by Repo.Read for a path that the ignore rules exclude.
// The user decided not to scan it, so callers treat the file as not there. They
// do not pass this error to ReadWarning, which would make the scan incomplete.
var ErrIgnored = errors.New("file is excluded by the ignore rules")

// Repo is a read-only view of one repository, local or remote.
type Repo struct {
	Name  string
	Files []string // sorted; only paths for which Classify is not FileNone
	Read  func(path string) ([]byte, error)
}

// Has reports whether path is in Files.
func (r *Repo) Has(path string) bool {
	_, found := slices.BinarySearch(r.Files, path)
	return found
}

// InDir returns the files directly inside dir ("" or "." is the root).
func (r *Repo) InDir(dir string) []string {
	prefix := ""
	if dir = path.Clean(dir); dir != "." {
		prefix = dir + "/"
	}
	first, _ := slices.BinarySearch(r.Files, prefix)
	var files []string
	for _, file := range r.Files[first:] {
		base, inside := strings.CutPrefix(file, prefix)
		if !inside {
			break
		}
		if !strings.Contains(base, "/") {
			files = append(files, file)
		}
	}
	return files
}

// ReadWarning turns a Repo.Read error into WarnTooLarge or WarnRead. Check for
// ErrIgnored first: it deserves no warning.
func ReadWarning(file string, err error) Warning {
	if errors.Is(err, ErrTooLarge) {
		return Warning{Code: WarnTooLarge, File: file, Message: ErrTooLarge.Error()}
	}
	// A path error repeats the path, which may be absolute.
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return Warning{Code: WarnRead, File: file, Message: "cannot read file: " + err.Error()}
}

// Extractor turns the files of one repository into components. It sets File,
// Line, Source and, when useful, Raw and Via; it never sets Repo or Owners.
type Extractor func(repo *Repo) ([]Component, []Warning)
