// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"path"
	"regexp"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// place is what tells the platform of a module: its source, the name of the
// call and the directory of the file. For Terragrunt the directory is a name too.
type place struct {
	source, name, dir string
	isNamedByDir      bool
}

var (
	// eksVersion is the form of a version that EKS takes.
	eksVersion = regexp.MustCompile(`^1\.\d\d$`)
	// otherKubernetes names other platforms that run Kubernetes. Only whole
	// words count, here and below: "brokers" is not OKE.
	otherKubernetes = words(`gke|aks|doks|oke|lke|openshift`)
	// weakEvidence names what else can have a cluster version. It does not
	// count when the input, the name or the source has a word of unless.
	weakEvidence = []struct{ names, unless *regexp.Regexp }{
		{words(`google|azure|azurerm|digitalocean|linode`), words(`aws`)},
		{words(`kafka|msk|redis|memcached|aurora|rds|redshift|postgres|postgresql|mysql|mariadb|mongodb|documentdb|cassandra|` +
			`opensearch|elasticsearch|vault|consul|nomad|istio`), words(`k8s|kubernetes`)},
	}

	sourceScheme     = regexp.MustCompile(`^(?:[a-z0-9]+::)?(?:[a-z0-9+]+://)?`)
	registryAddress  = regexp.MustCompile(`^(?:[\w.\-]+\.[\w.\-]+/)?[\w\-]+/[\w\-]+/[a-z0-9]+$`)
	gitHostShorthand = regexp.MustCompile(`^(?:github\.com|gitlab\.com|bitbucket\.org)/`)
)

func words(alternatives string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[^a-z])(?:` + alternatives + `)(?:[^a-z]|$)`)
}

func namesEKS(s string) bool { return strings.Contains(strings.ToLower(s), "eks") }

func (p place) isEKS() bool {
	return namesEKS(p.source) || namesEKS(p.name) || p.isNamedByDir && namesEKS(p.dir)
}

// isOther is asked after isEKS, for the module input with the given name. A
// directory says less than a name: much else can be in it.
func (p place) isOther(input string) bool {
	if otherKubernetes.MatchString(p.dir) && !namesEKS(p.dir) {
		return true
	}
	source, dir := sourceNames(p.source)
	names, all := p.name+" "+source, input+" "+p.name+" "+p.source
	for _, evidence := range weakEvidence {
		if evidence.names.MatchString(names) && !evidence.unless.MatchString(all) {
			return true
		}
	}
	return otherKubernetes.MatchString(names) || otherKubernetes.MatchString(dir)
}

// sourceNames returns the part of a module source that names the module, and
// for a local path its directories. That is all of a registry address without
// its host; of a git address the repository and the path in it, because host
// and organisation say nothing about the module.
func sourceNames(source string) (name, dir string) {
	source, _, _ = strings.Cut(source, "?")
	if strings.HasPrefix(source, ".") || strings.HasPrefix(source, "/") {
		return path.Base(source), path.Dir(source)
	}
	isRegistry := strings.HasPrefix(source, "tfr://")
	address := sourceScheme.ReplaceAllString(source, "")
	isRegistry = isRegistry || address == source
	address, inner, _ := strings.Cut(address, "//")
	if isRegistry && registryAddress.MatchString(strings.TrimPrefix(address, "/")) && !gitHostShorthand.MatchString(address) {
		parts := strings.Split(address, "/")
		return strings.Join(parts[len(parts)-3:], "/") + "//" + inner, ""
	}
	return address[strings.LastIndexAny(address, "/:")+1:] + "//" + inner, ""
}

// clusterVersion reads the Kubernetes version a module is called with.
func (x *extraction) clusterVersion(s settings, p place) {
	for _, name := range []string{"eks_version", "eks_cluster_version"} {
		if v, ok := s[name]; ok {
			x.eksReference(v)
		}
	}
	for _, name := range []string{"cluster_version", "kubernetes_version", "k8s_version"} {
		v, ok := s[name]
		switch {
		case !ok:
		case p.isEKS():
			x.eksReference(v)
		case !p.isOther(name):
			x.assumedEKS(name, v)
		}
	}
}

// assumedEKS reports the version of a cluster that nothing names.
func (x *extraction) assumedEKS(name string, v entry) {
	if x.noteClusterReference(v) {
		return
	}
	t := x.versionOf(v)
	ver, spec := versionFrom(t, semver, references(v.expr))
	isShown := !t.isReferenced() || ver != ""
	if t.why == "" && isShown && !eksVersion.MatchString(t.value) {
		return
	}
	c := model.New(model.KindPlatform, "eks", ver, spec)
	c.Raw = x.raw(v.expr)
	c.Assumed = "assumed to be EKS: nothing names the platform of " + name
	how := name + " input, assumed eks"
	if from := via(v.expr, t.why); from != "" {
		how += " (" + from + ")"
	}
	rng := v.expr.Range()
	x.add(c, rng.Filename, rng.Start.Line, how)
}

func (x *extraction) eksCluster(block *hclsyntax.Block, s settings) {
	if v, ok := s["version"]; ok {
		x.eks(v)
		return
	}
	rng := block.DefRange()
	c := model.New(model.KindPlatform, "eks", "", version.Unknown("no version set (AWS picks the default)"))
	c.Raw = clean(x.resolver.source(rng))
	x.add(c, rng.Filename, rng.Start.Line, "")
}

// eksReference reports the version of something that belongs to a cluster. One
// that is only copied from the cluster is a note: the cluster has its own entry.
func (x *extraction) eksReference(v entry) {
	if !x.noteClusterReference(v) {
		x.eks(v)
	}
}

func (x *extraction) noteClusterReference(v entry) bool {
	if v.why != "" || !isClusterReference(v.expr) {
		return false
	}
	x.note(v.expr.Range(), "eks version is that of a cluster declared elsewhere: "+x.raw(v.expr))
	return true
}

func (x *extraction) eks(v entry) {
	t := x.versionOf(v)
	ver, spec := versionFrom(t, semver, references(v.expr))
	x.addVersion(model.New(model.KindPlatform, "eks", ver, spec), v, t.why)
}

// isClusterReference reports whether an expression only refers to a module
// output or to an aws_eks_cluster resource or data source.
func isClusterReference(expr hclsyntax.Expression) bool {
	switch e := expr.(type) {
	case *hclsyntax.ParenthesesExpr:
		return isClusterReference(e.Expression)
	case *hclsyntax.TemplateWrapExpr:
		return isClusterReference(e.Wrapped)
	case *hclsyntax.RelativeTraversalExpr:
		return isClusterReference(e.Source)
	case *hclsyntax.IndexExpr:
		return isClusterReference(e.Collection)
	case *hclsyntax.ScopeTraversalExpr:
		switch e.Traversal.RootName() {
		case "module", "aws_eks_cluster":
			return true
		case "data":
			return len(e.Traversal) > 1 && render(e.Traversal[:2]) == "data.aws_eks_cluster"
		}
	}
	return false
}
