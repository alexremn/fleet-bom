// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"cmp"
	"path"
	"regexp"
	"strings"

	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

// A variable can hold a secret, in a file that is not even committed, and the
// expression that refers to it can come from a pull request. So a value that
// came through a reference is shown only when it has the form of what it
// stands for. Otherwise the component stays, with an unknown version or with
// the expression as its name.

const (
	// maxVersion is longer than any ordinary version or constraint.
	maxVersion = 64

	number = `\d{1,9}`
	// suffix are the words that may follow a version. Any other could be a
	// secret that "26-${var.password}" makes look like a version.
	suffix = `(?:alpha|beta|rc|pre|dev|snapshot|final|ga|lts|ltsc|r|p|build|eksbuild|eks|gke|aks|hotfix|patch|` +
		`alpine|slim|minimal|debian|ubuntu|trixie|bookworm|bullseye|buster|stretch|noble|jammy|focal|bionic|ubi|el|al|` +
		`distroless|nonroot|debug|headless|jdk|jre|fpm|cli|apache|zts|perl|management|otp|mysql|aurora|postgresql|` +
		`windowsservercore|nanoserver|linux|amd|arm|x)[0-9.]{0,6}`
	// release is a version with the suffixes that are common: "26.1.0-alpine3.19",
	// "8.0.mysql_aurora.3.05.2", "1.29.4-gke.1200", "1.2.3-rc1".
	release = `v?` + number + `(?:\.(?:` + number + `|[xX*]))*(?:[-_+.](?:` + suffix + `|` + number + `(?:\.` + number + `)*))*`
)

var (
	releases = regexp.MustCompile(`^\s*[<>=!~^]{0,2}\s*` + release + `(?:(?:\s*(?:,|\|\|)\s*|\s+(?:-\s+)?)[<>=!~^]{0,2}\s*` + release + `)*\s*$`)
	aliases  = words(`latest|stable|oldstable|current|nightly|lts`)

	knownEngine = regexp.MustCompile(`^(?:aurora(?:-mysql|-postgresql)?|postgres|postgresql|mysql|mariadb|docdb|neptune|db2-(?:ae|se)|` +
		`(?:custom-)?oracle-(?:ee|se|se1|se2)(?:-cdb)?|(?:custom-)?sqlserver-(?:ee|se|ex|web|dev))$`)
	// rdsEngine is an engine that says by itself that a module is an RDS database.
	rdsEngine = regexp.MustCompile(`^(?:postgres|mysql|mariadb|aurora(?:-mysql|-postgresql)?|(?:oracle|sqlserver|custom|db2)-[a-z0-9-]+)$`)
	// engineName is the form of a name that is hidden, not left out.
	engineName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,62}$`)
	// knownImage are names that say nothing when they are in a variable file.
	knownImage = regexp.MustCompile(`^(?:node|nodejs|python|php|php-fpm|golang|go|java|openjdk|eclipse-temurin|amazoncorretto|ruby|dotnet|aspnet|` +
		`rust|perl|elixir|erlang|deno|bun|nginx|httpd|caddy|traefik|haproxy|envoy|redis|valkey|memcached|postgres|mysql|mariadb|mongo|` +
		`elasticsearch|opensearch|kibana|logstash|kafka|zookeeper|rabbitmq|nats|vault|consul|etcd|coredns|pause|kube-apiserver|` +
		`kube-controller-manager|kube-scheduler|kube-proxy|kubectl|alpine|debian|ubuntu|busybox|amazonlinux|fluentd|fluent-bit|` +
		`grafana|prometheus|alertmanager|loki|tempo|datadog-agent|aws-xray-daemon|wordpress|tomcat|jenkins|sonarqube|keycloak)$`)

	gateWord = regexp.MustCompile(`[A-Za-z0-9]+`)
	// gatePair is a feature gate with its value, in a list or a map.
	gatePair = regexp.MustCompile(`\b[A-Z][A-Za-z0-9]*["']?\s*[=:]\s*["']?(?:true|false)\b`)
)

const noteNotGate = "a value in the feature gate list is not one, not shown"

// versionFrom returns what may be shown of a version, and its Spec. refs are
// the references it came through.
func versionFrom(t text, parse func(string) version.Spec, refs string) (shown string, spec version.Spec) {
	spec = parse(t.value)
	switch {
	case !t.isReferenced() || strings.TrimSpace(t.value) == "":
		return shownVersion(t.value), spec
	case t.why != "":
		return shownVersion(t.own()), parse(unresolved)
	case isVersion(t.value, spec):
		return shownVersion(t.value), spec
	}
	return "", version.Unknown("value of " + cmp.Or(refs, "a variable") + " is not a version, not shown")
}

// isVersion reports whether a value with the given Spec has the form of a version.
func isVersion(value string, spec version.Spec) bool {
	return len(value) <= maxVersion && (spec.Known() && releases.MatchString(value) || isAlias(value))
}

// selector returns the key of a table as it may be used. One from a variable
// file counts as unknown unless it has the form of a version: a table of guesses
// in a pull request, local.guesses[var.password], would tell which one is right.
// To hide only the value is not enough, since a finding tells it too.
func selector(key text, expr hclsyntax.Expression) text {
	if len(expr.Variables()) == 0 || !strings.ContainsRune(key.marked, variableStart) || key.why != "" || isVersion(key.value, version.ParseTag(key.value)) {
		return key
	}
	return text{value: unresolved, why: "key " + cmp.Or(references(expr), aVariable) + " comes from a variable file, not used"}
}

func isAlias(s string) bool { return aliases.FindString(s) == s && s != "" }

func semver(s string) version.Spec { return version.ParseSpec(s, version.Semver) }

// shownVersion is the Version of a component: "" when nothing is known.
func shownVersion(value string) string {
	if strings.Trim(value, unresolved+".-_ ") == "" {
		return ""
	}
	return clean(value)
}

// newImage is model.NewImage for a text of which parts came through references
// or from an inserted file; refs are the references. A name that may not be
// shown is hidden behind shown, the expression. ok is also false for what does
// not have the form of an image reference.
func (x *extraction) newImage(t text, file, shown, refs string) (c model.Component, ok bool) {
	value := strings.TrimSpace(t.value)
	if x.isInserted(file) {
		shown, refs = aVariable, aVariable
		if len(value) > maxReference || !imageReference.MatchString(value) {
			return model.Component{}, false
		}
	}
	if c, ok = model.NewImage(t.value); !ok || !t.isReferenced() {
		return c, ok
	}
	realName := c.Qualified
	repository, tag := cutTag(strings.TrimPrefix(value, "docker://"))
	name := shownRepository(t, repository)
	if known, ok := model.NewImage(name); ok {
		c.Name, c.Qualified, c.Raw = known.Name, known.Qualified, known.Raw
	} else if len(value) > maxReference {
		return c, false
	} else {
		c = hide(c, realName, shown)
	}
	if c.Qualified != realName {
		c.Hidden = realName
	}
	isShown := strings.HasSuffix(t.own(), tag) || strings.Contains(tag, unresolved)
	if c.Version != "" && (!isShown || ":"+c.Version != tag) { // the name can have a version too: php-82
		ver, spec := versionFrom(referenced(text{value: c.Version}), version.ParseTag, refs)
		c.Version, c.Spec, isShown = ver, spec, isShown || ":"+ver == tag
	}
	if isShown && c.Raw != shown {
		c.Raw = model.ClipReference(name + tag)
	}
	return c, true
}

// aVariable stands for an expression that is itself text of an inserted file.
const aVariable = "a variable"

// hide shows an expression in place of the name of a component. The name is
// still matched, or the scan would read as clean.
func hide(c model.Component, name, shown string) model.Component {
	if c.Kind == model.KindImage {
		c.Qualified = shown
	}
	c.Name, c.Raw, c.Hidden = shown, shown, name
	return c
}

// cutTag separates the repository from ":tag", "@digest" or both.
func cutTag(reference string) (repository, rest string) {
	end := len(reference)
	if at := strings.LastIndexByte(reference, '@'); at > strings.LastIndexByte(reference, '/') { // else a user name
		end = at
	}
	if colon := strings.LastIndexByte(reference[:end], ':'); colon > strings.LastIndexByte(reference[:end], '/') {
		end = colon
	}
	return reference[:end], reference[end:]
}

// shownRepository returns the repository of an image as far as it may be shown:
// what is written at the place itself; what comes from committed code and has
// the form of a repository; the last segment when everybody knows it.
func shownRepository(t text, repository string) string {
	trim := func(s string) string { return strings.TrimPrefix(strings.TrimSpace(s), "docker://") }
	own, committed := trim(t.own()), trim(t.committed())
	if strings.HasPrefix(own, repository) {
		return repository
	}
	for _, candidate := range []string{committed, own} {
		masked, _ := cutTag(candidate)
		if _, ok := model.NewImage(masked); ok && (candidate == own || len(masked) <= maxReference && imageReference.MatchString(masked)) {
			return masked
		}
	}
	if last := path.Base(repository); knownImage.MatchString(last) {
		return unresolved + "/" + last
	}
	return unresolved
}

// shownGates returns which gates in a text may be shown: all that are written at
// the place itself, and of a reference the complete ones. It reads the text
// once, because the text can have very many gates.
func shownGates(t text) func(name string) bool {
	if !t.isReferenced() {
		return func(string) bool { return true }
	}
	shown := map[string]bool{}
	text := t.reduced(func(s string) string { return strings.Join(gatePair.FindAllString(s, -1), ",") })
	for _, word := range gateWord.FindAllString(text, -1) {
		shown[word] = true
	}
	return func(name string) bool { return shown[name] }
}
