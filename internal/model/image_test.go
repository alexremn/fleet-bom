// SPDX-License-Identifier: Apache-2.0

package model_test

import (
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/version"
)

const (
	noTag      = "no tag (defaults to latest)"
	digestOnly = "pinned by digest only"
	digest     = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

// selects reports the outcome of a component's version against a constraint.
func selects(t *testing.T, c model.Component, constraint string) version.Outcome {
	t.Helper()
	parsed, err := version.ParseConstraint(constraint)
	if err != nil {
		t.Fatal(err)
	}
	return version.Match(c.Spec, parsed).Outcome
}

func TestImageReferenceIsReadIntoItsParts(t *testing.T) {
	for _, tc := range []struct{ ref, name, qualified, version string }{
		{"node:26.1.0", "node", "docker.io/library/node", "26.1.0"},
		{"  node:26.1.0\n", "node", "docker.io/library/node", "26.1.0"},
		{"docker.io/library/node:26", "node", "docker.io/library/node", "26"},
		{"public.ecr.aws/docker/library/node:24-alpine", "node", "public.ecr.aws/docker/library/node", "24-alpine"},
		{"mirror.gcr.io/library/node:26", "node", "mirror.gcr.io/library/node", "26"},
		{"ghcr.io/x/node:26", "node", "ghcr.io/x/node", "26"},
		{"123.dkr.ecr.eu-west-1.amazonaws.com/base/node:26", "node", "123.dkr.ecr.eu-west-1.amazonaws.com/base/node", "26"},
		{"registry:5000/team/node:26", "node", "registry:5000/team/node", "26"},
		{"localhost/node:26", "node", "localhost/node", "26"},
		{"localhost:5000/node:26", "node", "localhost:5000/node", "26"},
		{"bitnami/node:26", "node", "docker.io/bitnami/node", "26"},
		{"docker://node:26-alpine", "node", "docker.io/library/node", "26-alpine"},
		{"GHCR.io/Acme/Node:26-Alpine", "node", "ghcr.io/acme/node", "26-Alpine"},
		{"node:26.1.0" + digest, "node", "docker.io/library/node", "26.1.0"},
		{"envoyproxy/envoy:v1.31.0", "envoy", "docker.io/envoyproxy/envoy", "v1.31.0"},
		// canonical runtime names
		{"nodejs:26", "node", "docker.io/library/nodejs", "26"},
		{"golang:1.26.3", "go", "docker.io/library/golang", "1.26.3"},
		{"acme/php-fpm:8.2", "php", "docker.io/acme/php-fpm", "8.2"},
		// namesakes are not Node.js
		{"quay.io/calico/node:v3.28.2", "calico-node", "quay.io/calico/node", "v3.28.2"},
		{"calico/node:v3.28.2", "calico-node", "docker.io/calico/node", "v3.28.2"},
		{"kindest/node:v1.38.0", "kind-node", "docker.io/kindest/node", "v1.38.0"},
		// distroless: the tag wins when it is a version
		{"gcr.io/distroless/nodejs22-debian12:22.3.0", "node", "gcr.io/distroless/nodejs22-debian12", "22.3.0"},
		{"gcr.io/distroless/static-debian12:nonroot", "static-debian12", "gcr.io/distroless/static-debian12", "nonroot"},
	} {
		t.Run(tc.ref, func(t *testing.T) {
			c, ok := model.NewImage(tc.ref)
			if !ok {
				t.Fatal("refused")
			}
			if c.Kind != model.KindImage || c.Name != tc.name || c.Qualified != tc.qualified || c.Version != tc.version {
				t.Errorf("got %s %q %q %q", c.Kind, c.Name, c.Qualified, c.Version)
			}
			if c.Partial {
				t.Error("a complete name is partial")
			}
			if want := strings.TrimSpace(tc.ref); c.Raw != want {
				t.Errorf("Raw = %q, want %q", c.Raw, want)
			}
		})
	}
}

func TestImageTagDecidesTheVersion(t *testing.T) {
	c, _ := model.NewImage("node:26.1.0-alpine" + digest)
	if selects(t, c, "=26.1.0") != version.Confirmed {
		t.Error("tag and digest: the tag is the version")
	}
}

func TestCompleteVersionBeforeAnUnresolvedVariantIsTheVersion(t *testing.T) {
	const affected = ">=26.0.0 <26.15.1"
	for tag, want := range map[string]version.Outcome{
		"24.1.0-" + model.Unknown:                  version.NoMatch,
		"26.3.1-" + model.Unknown:                  version.Confirmed,
		"v26.3.1-" + model.Unknown + "-slim":       version.Confirmed,
		"26.15.1-" + model.Unknown + model.Unknown: version.NoMatch,
		"24.1-" + model.Unknown:                    version.Possible,
		"24-" + model.Unknown:                      version.Possible,
		"24.1.0" + model.Unknown:                   version.Possible, // 24.1.07 or 24.1.0-rc.1
		"24.1." + model.Unknown + "-alpine":        version.Possible,
		"24.1.0-rc" + model.Unknown:                version.Possible,
		"2024.11.30-" + model.Unknown:              version.Possible,
		model.Unknown + "24.1.0-" + model.Unknown:  version.Possible,
		"24.1.0.5" + model.Unknown + "-x":          version.Possible,
	} {
		c, ok := model.NewImage("node:" + tag)
		if got := selects(t, c, affected); !ok || got != want || strings.Contains(c.Version, model.Unknown) {
			t.Errorf("%q: ok=%v version %q is %s, want %s", tag, ok, c.Version, got, want)
		}
	}
	if c, _ := model.NewImage("node:26.3.1-" + model.Unknown); c.Version != "26.3.1" {
		t.Errorf("Version = %q", c.Version)
	}
}

func TestImageWithoutAUsableTagHasAnUnknownVersion(t *testing.T) {
	for _, tc := range []struct{ ref, version, reason string }{
		{"node", "", noTag},
		{"node:", "", noTag},
		{"registry:5000/node", "", noTag},
		{"node" + digest, "", digestOnly},
		{"registry:5000/node" + digest, "", digestOnly},
		{"node:latest", "latest", `"latest" is not a version`},
		{"node:20241130", "20241130", `"20241130" looks like a date or build number`},
		{"node:" + model.Unknown, "", "tag not resolved statically"},
		{"node:" + model.Unknown + "-alpine", "", "tag not resolved statically"},
		{"node:26-" + model.Unknown, "", "tag not resolved statically"},
		{"node:${TAG}", "${TAG}", "not resolved statically"},
		{"node:${TAG:-26}", "${TAG:-26}", "not resolved statically"},
	} {
		t.Run(tc.ref, func(t *testing.T) {
			c, ok := model.NewImage(tc.ref)
			if !ok || c.Name != "node" {
				t.Fatalf("ok=%v name=%q", ok, c.Name)
			}
			if c.Spec.Known() || c.Spec.Reason() != tc.reason || c.Version != tc.version {
				t.Errorf("known=%v reason=%q version=%q", c.Spec.Known(), c.Spec.Reason(), c.Version)
			}
		})
	}
}

func TestVersionInTheNameGivesTheVersionWhenTheTagDoesNot(t *testing.T) {
	for _, tc := range []struct{ ref, name, version, inside, outside string }{
		{"gcr.io/distroless/nodejs22-debian12:nonroot", "node", "22", "22.x", "26.x"},
		{"gcr.io/distroless/nodejs26-debian12", "node", "26", "26.x", "22.x"},
		{"gcr.io/distroless/nodejs26-debian12:" + model.Unknown, "node", "26", "26.x", "22.x"},
		{"gcr.io/distroless/nodejs26" + digest, "node", "26", "26.x", "22.x"},
		{"gcr.io/distroless/python3-debian12:debug", "python", "3", "3.x", "2.x"},
		{"gcr.io/distroless/java21-debian12:nonroot", "java", "21", "21.x", "17.x"},
		{"registry.access.redhat.com/ubi9/nodejs-22", "node", "22", "22.x", "26.x"},
		{"ubi9/nodejs-22:1-1730", "node", "22", "22.x", "1.x"}, // the tag counts image builds
		{"ubi9/nodejs-22:9.5", "node", "22", "22.x", "9.x"},
		{"registry.access.redhat.com/ubi9/nodejs-22-minimal:1-1730", "node", "22", "22.x", "1.x"},
		{"ubi9/python-312-minimal", "python", "3.12", "3.12.x", "3.11.x"},
		{"acme/node26-alpine-slim:latest", "node", "26", "26.x", "22.x"},
		{"acme/java21-runtime:latest", "java", "21", "21.x", "17.x"},
		{"acme/node26:latest", "node", "26", "26.x", "22.x"},
		{"acme/node-26:20241130", "node", "26", "26.x", "22.x"},
		{"ubi9/php-82:1-25", "php", "8.2", "8.2.x", "8.3.x"},
		{"acme/php8:3", "php", "8", "8.x", "3.x"},
		{"acme/php8.2", "php", "8.2", "8.2.x", "8.3.x"},
		{"ubi9/python-312:1", "python", "3.12", "3.12.x", "3.11.x"},
		{"acme/python3.12:3", "python", "3.12", "3.12.x", "3.11.x"}, // the name is more precise
		{"acme/java-17:1.2.3", "java", "17", "17.x", "1.x"},
		// python312 is Python 3.12; "312" would read as clean for every Python rule.
		{"acme/python312:latest", "python", "3.12", "3.12.x", "3.11.x"},
	} {
		t.Run(tc.ref, func(t *testing.T) {
			c, ok := model.NewImage(tc.ref)
			if !ok || c.Name != tc.name || c.Version != tc.version {
				t.Fatalf("ok=%v name=%q version=%q", ok, c.Name, c.Version)
			}
			if selects(t, c, tc.inside) != version.Confirmed || selects(t, c, tc.outside) != version.NoMatch {
				t.Error("wrong version set")
			}
		})
	}
}

func TestTagWinsWhenItAgreesWithTheVersionInTheName(t *testing.T) {
	for _, tc := range []struct{ ref, version, exact string }{
		{"acme/node-26-slim:26.15.1", "26.15.1", "26.15.1"},
		{"acme/node26:26.15.1-alpine", "26.15.1-alpine", "26.15.1"},
		{"acme/nodejs-26:26.0.0-rc.1", "26.0.0-rc.1", "26.0.0-rc.1"},
		{"acme/python-312:3.12.4", "3.12.4", "3.12.4"},
		{"acme/php82:8.2.27-fpm", "8.2.27-fpm", "8.2.27"},
	} {
		c, ok := model.NewImage(tc.ref)
		if !ok || c.Version != tc.version || !c.Spec.Exact() || selects(t, c, "="+tc.exact) != version.Confirmed {
			t.Errorf("%s: ok=%v version=%q exact=%v", tc.ref, ok, c.Version, c.Spec.Exact())
		}
	}
}

func TestVariantSuffixAfterARuntimeNameIsIgnored(t *testing.T) {
	for ref, name := range map[string]string{
		"acme/node-alpine:26.1.0": "node", "acme/node-slim:26.1.0": "node", "acme/nodejs-minimal:26.1.0": "node",
		"acme/python-slim:26.1.0": "python", "acme/php-fpm-alpine:26.1.0": "php", "acme/golang-alpine:26.1.0": "go",
		"acme/java-runtime:26.1.0": "java", "acme/node-debian12:26.1.0": "node", "acme/node-alpine-slim:26.1.0": "node",
	} {
		c, ok := model.NewImage(ref)
		if !ok || c.Name != name || c.Version != "26.1.0" || selects(t, c, "=26.1.0") != version.Confirmed {
			t.Errorf("%s: ok=%v name=%q version=%q", ref, ok, c.Name, c.Version)
		}
	}
	if c, _ := model.NewImage("acme/node-slim"); c.Name != "node" || c.Spec.Reason() != noTag {
		t.Errorf("got %q, %q", c.Name, c.Spec.Reason())
	}
}

func TestOtherProductsNamedAfterARuntimeKeepTheirName(t *testing.T) {
	for _, name := range []string{
		"node-exporter", "node-problem-detector", "node-feature-discovery", "go-getter", "node-driver-registrar",
		"node-local-dns", "php-fpm-exporter", "python-app", "node-slimmer", "node-debian", "node-alpine-exporter",
		"node22-exporter", "slim", "alpine", "java-app-runtime", "ruby-slim",
	} {
		if c, ok := model.NewImage("quay.io/prometheus/" + name + ":v1.8.2"); !ok || c.Name != name || c.Version != "v1.8.2" {
			t.Errorf("%s: ok=%v name=%q version=%q", name, ok, c.Name, c.Version)
		}
	}
}

func TestNumberThatIsNoRuntimeVersionStaysInTheName(t *testing.T) {
	for ref, name := range map[string]string{
		"acme/node-1234:26": "node-1234", "acme/node-exporter:1": "node-exporter", "acme/my-node22:1": "my-node22",
		"acme/node22-app:1": "node22-app", "acme/ruby33:1": "ruby33",
	} {
		if c, ok := model.NewImage(ref); !ok || c.Name != name {
			t.Errorf("%s: ok=%v name=%q", ref, ok, c.Name)
		}
	}
}

func TestLiteralAfterAnUnresolvedRegistryIsTheName(t *testing.T) {
	for ref, want := range map[string][3]string{
		model.Unknown + "node:26.1.0":          {"node", "node", "26.1.0"},
		"ghcr.io/" + model.Unknown + "node:26": {"node", "node", "26"},
		model.Unknown + "Golang:1.26":          {"go", "golang", "1.26"},
		model.Unknown + "nodejs-22:1-5":        {"node", "nodejs-22", "22"},
	} {
		c, ok := model.NewImage(ref)
		if got := [3]string{c.Name, c.Qualified, c.Version}; !ok || got != want || !c.Partial {
			t.Errorf("%q: ok=%v got %q, want %q", ref, ok, got, want)
		}
	}
}

func TestUnresolvedPrefixKeepsTheLiteralPathAfterIt(t *testing.T) {
	for _, tc := range []struct{ ref, name, qualified string }{
		{model.Unknown + "/node:26", "node", "node"},
		{"ghcr.io/" + model.Unknown + "/node:26", "node", "node"},
		{model.Unknown + "/calico/node:v3", "calico-node", "calico/node"},
		{model.Unknown + "/kindest/node:v1.38.0", "kind-node", "kindest/node"},
		{model.Unknown + "/acme/app:1.4.0", "app", "acme/app"},
		{model.Unknown + "/Team/Acme/App:1.4.0", "app", "team/acme/app"},
		{"ghcr.io/" + model.Unknown + "/acme/app", "app", "acme/app"},
		{model.Unknown + "/x/" + model.Unknown + "/acme/app", "app", "acme/app"},
		{"ghcr.io/team-" + model.Unknown + "/acme/app", "app", "acme/app"},
		{model.Unknown + "acme/app", "app", "app"},
		{model.Unknown + "/acme/" + model.Unknown + "app", "app", "app"},
		{model.Unknown + "/docker.io/library/node:26", "node", "docker.io/library/node"},
	} {
		c, ok := model.NewImage(tc.ref)
		if !ok || c.Name != tc.name || c.Qualified != tc.qualified || !c.Partial {
			t.Errorf("%q: ok=%v name=%q qualified=%q partial=%v", tc.ref, ok, c.Name, c.Qualified, c.Partial)
		}
	}
}

func TestPlaceholderNeverStaysInAnImage(t *testing.T) {
	c, _ := model.NewImage(model.Unknown + "/node:" + model.Unknown)
	for _, s := range []string{c.Raw, c.Version, c.Qualified, c.Name, c.Spec.Reason()} {
		if strings.Contains(s, model.Unknown) {
			t.Errorf("placeholder in %q", s)
		}
	}
}

func TestUnusableImageNameIsRefused(t *testing.T) {
	for _, ref := range []string{
		"", "   ", ":26", "@sha256:ab", "/node:26", "acme/:26", "acme//node", "https://example.com/node",
		model.Unknown, model.Unknown + ":26", "acme/app-" + model.Unknown + ":26", "node" + model.Unknown,
		model.Unknown + "-node:26", model.Unknown + model.Unknown + "node:26", model.Unknown + "node" + model.Unknown + ":26",
		"{{ .Values.image }}:26", "${REGISTRY}/node:26", "some text", "no de:26", "a,b", "node\x00:1", "acme/-", "./", "..",
	} {
		if c, ok := model.NewImage(ref); ok {
			t.Errorf("NewImage(%q) accepted as %q", ref, c.Name)
		}
	}
}

func TestLongRawIsCutOnARuneBoundary(t *testing.T) {
	c, ok := model.NewImage("node:" + strings.Repeat("é", 300))
	if !ok || len(c.Raw) > 200 || !strings.HasPrefix(c.Raw, "node:é") || strings.ToValidUTF8(c.Raw, "") != c.Raw {
		t.Errorf("ok=%v len=%d", ok, len(c.Raw))
	}
}
