// SPDX-License-Identifier: Apache-2.0

package dockerfile_test

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/dockerfile"
)

// extract runs the extractor over one Dockerfile. A component is rendered as
// "line kind name version | spec | raw | via", a warning as "line code message".
func extract(t *testing.T, content string) (components, warnings []string) {
	t.Helper()
	repo := &model.Repo{
		Files: []string{"Dockerfile"},
		Read:  func(string) ([]byte, error) { return []byte(content), nil },
	}
	comps, warns := dockerfile.Extract(repo)
	for _, c := range model.SortComponents(comps) {
		if c.File != "Dockerfile" || c.Source != model.SourceDockerfile {
			t.Errorf("component without file or source: %+v", c)
		}
		if strings.Contains(c.Version+c.Raw+c.Via+c.Qualified, model.Unknown) || len(c.Raw) > 200 {
			t.Errorf("component not fit for output: %+v", c)
		}
		spec := "range"
		if c.Spec.Exact() {
			spec = "exact"
		} else if !c.Spec.Known() {
			spec = c.Spec.Reason()
		}
		components = append(components, strings.TrimRight(
			fmt.Sprintf("%d %s %s %s | %s | %s | %s", c.Line, c.Kind, c.Name, c.Version, spec, c.Raw, c.Via), " |"))
	}
	for _, w := range model.SortWarnings(warns) {
		if w.File != "Dockerfile" || strings.Contains(w.Message, model.Unknown) {
			t.Errorf("warning not fit for output: %+v", w)
		}
		warnings = append(warnings, fmt.Sprintf("%d %s %s", w.Line, w.Code, w.Message))
	}
	return components, warnings
}

func assertLines(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s\n got:\n  %s\nwant:\n  %s", what, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// example is a Dockerfile with everything the extractor must say about it.
type example struct {
	name       string
	content    string
	components []string
	warnings   []string
}

func check(t *testing.T, examples []example) {
	t.Helper()
	for _, e := range examples {
		t.Run(e.name, func(t *testing.T) {
			components, warnings := extract(t, e.content)
			assertLines(t, "components", components, e.components)
			assertLines(t, "warnings", warnings, e.warnings)
		})
	}
}

const notPinned = "no version pinned: the base image's package index decides"

func TestRealisticDockerfilesGiveEveryRuntimeWithItsLine(t *testing.T) {
	for file, want := range map[string][]string{
		"payments": {
			"9 image node 26.1.0-alpine3.20 | exact | node:${NODE_TAG} | ARG NODE_TAG",
			"18 image go 1.26.3 | exact | ${REGISTRY}/golang:${GO_VERSION} | ARG GO_VERSION, ARG REGISTRY has no default",
			"22 image alpine 3.20 | range | alpine:3.20",
			"31 runtime node 26.1.0-r0 | exact | nodejs=${NODE_PKG} | apk add",
			"34 runtime python  | " + notPinned + " | python3 | apk add",
			"39 image grpc-health-probe v0.4.28 | exact | ghcr.io/grpc-ecosystem/grpc-health-probe:v0.4.28",
		},
		"web": {
			"2 image node 24.11.0-bookworm-slim | exact | node:24.11.0-bookworm-slim",
			"5 image debian bookworm-slim | \"bookworm-slim\" is not a version | debian:bookworm-slim",
			"13 runtime php 8.2 | range | php${PHP_VERSION}-fpm | apt-get install",
			"15 runtime node 26.3.0-1nodesource1 | exact | nodejs=1:26.3.0-1nodesource1 | apt-get install",
			"19 image composer 2.8 | range | composer:2.8",
		},
	} {
		t.Run(file, func(t *testing.T) {
			content, err := os.ReadFile("testdata/" + file + ".Dockerfile")
			if err != nil {
				t.Fatal(err)
			}
			components, warnings := extract(t, string(content))
			assertLines(t, "components", components, want)
			assertLines(t, "warnings", warnings, nil)
		})
	}
}

func TestFromNamesAnImage(t *testing.T) {
	const digest = "@sha256:0123456789012345678901234567890123456789012345678901234567890123"
	check(t, []example{
		{"tag", "FROM node:26.1.0-alpine", []string{"1 image node 26.1.0-alpine | exact | node:26.1.0-alpine"}, nil},
		{"no tag", "FROM node", []string{"1 image node  | no tag (defaults to latest) | node"}, nil},
		{"digest", "FROM node" + digest, []string{"1 image node  | pinned by digest only | node" + digest}, nil},
		{"platform and name", "FROM --platform=linux/amd64 node:26 AS build", []string{"1 image node 26 | range | node:26"}, nil},
		{"quoted", `FROM "node:26"`, []string{`1 image node 26 | range | "node:26"`}, nil},
		{"lower case", "from node:26 as build\ncopy --from=build /a /b", []string{"1 image node 26 | range | node:26"}, nil},
		{"byte order mark and CRLF", "\ufeffFROM node:26\r\nRUN apk add \\\r\n  php82\r\n", []string{
			"1 image node 26 | range | node:26", "3 runtime php 8.2 | range | php82 | apk add"}, nil},
	})
}

func TestArgDefaultsResolveReferences(t *testing.T) {
	check(t, []example{
		{"chained", "ARG V=26.1.0\nARG TAG=$V-alpine\nFROM node:${TAG}",
			[]string{"3 image node 26.1.0-alpine | exact | node:${TAG} | ARG TAG"}, nil},
		{"several in one instruction", "ARG A=26 B=\"slim\"\nFROM node:$A-$B",
			[]string{"2 image node 26-slim | range | node:$A-$B | ARG A, ARG B"}, nil},
		{"whole reference", "ARG BASE=node:26.1.0\nFROM $BASE",
			[]string{"2 image node 26.1.0 | exact | $BASE | ARG BASE"}, nil},
		{"no default keeps the name", "ARG V\nFROM node:${V}-alpine",
			[]string{"2 image node  | tag not resolved statically | node:${V}-alpine | ARG V has no default"}, nil},
		{"a default made of a variable without one", "ARG V\nARG TAG=$V-slim\nFROM node:$TAG",
			[]string{"3 image node  | tag not resolved statically | node:$TAG | ARG TAG"}, nil},
		{"unknown whole reference", "ARG BASE\nFROM ${BASE}", nil,
			[]string{`2 unresolved image "${BASE}" of FROM is not resolved: ARG BASE has no default`}},
		{"unknown registry", "ARG REG\nFROM ${REG}/node:26",
			[]string{"2 image node 26 | range | ${REG}/node:26 | ARG REG has no default"}, nil},
		{"empty registry", "ARG REG=\nFROM ${REG}/node:26",
			[]string{"2 image node 26 | range | ${REG}/node:26 | ARG REG"}, nil},
		{"a prefix that is empty by default", "ARG PREFIX\nARG V\nFROM ${PREFIX}node:$V",
			[]string{"3 image node  | tag not resolved statically | ${PREFIX}node:$V | ARG PREFIX has no default, ARG V has no default"}, nil},
		{"fallback in the reference", "ARG BASE\nFROM ${BASE:-node:26.1.0}",
			[]string{"2 image node 26.1.0 | exact | ${BASE:-node:26.1.0} | fallback of BASE"}, nil},
		{"unknown end of the name", "ARG NAME\nFROM node${NAME}:26.3.5", nil,
			[]string{`2 unresolved image "node${NAME}:26.3.5" of FROM is not resolved: ARG NAME has no default`}},
		{"unknown middle of the name", "FROM acme/my${NAME}node:26.3.5", nil,
			[]string{`1 unresolved image "acme/my${NAME}node:26.3.5" of FROM is not resolved: ARG NAME has no default`}},
		{"unknown name", "FROM acme/${NAME}:26.3.5", nil,
			[]string{`1 unresolved image "acme/${NAME}:26.3.5" of FROM is not resolved: ARG NAME has no default`}},
		{"unknown prefix after a registry", "FROM ghcr.io/${PREFIX}node:26.3.5",
			[]string{"1 image node 26.3.5 | exact | ghcr.io/${PREFIX}node:26.3.5 | ARG PREFIX has no default"}, nil},
		{"end of the name with an empty default", "ARG NAME=\nFROM node${NAME}:26.3.5",
			[]string{"2 image node 26.3.5 | exact | node${NAME}:26.3.5 | ARG NAME"}, nil},
		{"end of the name with an empty fallback", "FROM node${NAME:-}:26.3.5",
			[]string{"1 image node 26.3.5 | exact | node${NAME:-}:26.3.5 | fallback of NAME"}, nil},
		{"name with a fallback in a stage", "FROM scratch\nCOPY --from=${IMAGE:-node}:26.3.5 a b\nCOPY --from=node${NAME}:26.3.5 a b",
			[]string{"2 image node 26.3.5 | exact | ${IMAGE:-node}:26.3.5 | ARG IMAGE has no default"},
			[]string{`3 unresolved image "node${NAME}:26.3.5" of COPY --from is not resolved: ARG NAME has no default`}},
		{"fallback of a name that is not declared", "FROM node:${UNSET:-26.5.0}",
			[]string{"1 image node 26.5.0 | exact | node:${UNSET:-26.5.0} | fallback of UNSET"}, nil},
		{"fallback of an ARG without a default", "ARG V\nFROM node:${V-26}",
			[]string{"2 image node 26 | range | node:${V-26} | fallback of V"}, nil},
		{"fallback of an ARG with a default", "ARG V=24\nFROM node:${V:-26}",
			[]string{"2 image node 24 | range | node:${V:-26} | ARG V"}, nil},
		{"fallback in a global ARG", "ARG TAG=${V:-26.5.0}-slim\nFROM node:$TAG",
			[]string{"2 image node 26.5.0-slim | exact | node:$TAG | ARG TAG"}, nil},
		{"fallback to a variable without a value", "FROM node:${A:-$B}",
			[]string{"1 image node  | tag not resolved statically | node:${A:-$B} | ARG B has no default, fallback of A"}, nil},
		{"a name with and without a fallback", "FROM node:${A:-26}-$A",
			[]string{"1 image node  | tag not resolved statically | node:${A:-26}-$A | ARG A has no default"}, nil},
		{"whole reference with a fallback", "FROM ${BASE:-node:26.1.0}",
			[]string{"1 image node 26.1.0 | exact | ${BASE:-node:26.1.0} | fallback of BASE"}, nil},
		{"an expansion Docker rejects", "ARG V=26.1.0\nFROM node:${V:0:2}",
			[]string{"2 image node  | tag not resolved statically | node:${V:0:2}"}, nil},
		{"stage scope does not reach FROM", "FROM alpine:3\nARG V=26\nFROM node:$V",
			[]string{"1 image alpine 3 | range | alpine:3", "3 image node  | tag not resolved statically | node:$V | ARG V has no default"}, nil},
	})
}

func TestStageReferencesAndScratchAreNotImages(t *testing.T) {
	check(t, []example{
		{"scratch", "FROM scratch\nCOPY a b", nil, nil},
		{"names and indexes", "FROM node:26 AS Base\nFROM base AS next\nCOPY --from=0 a b\nCOPY --from=BASE a b",
			[]string{"1 image node 26 | range | node:26"}, nil},
		{"a later stage", "FROM node:26 AS a\nCOPY --from=b x y\nFROM php:8.3 AS b",
			[]string{"1 image node 26 | range | node:26", "3 image php 8.3 | range | php:8.3"}, nil},
		{"FROM of a later name is an image", "FROM node\nFROM php:8.3 AS node",
			[]string{"1 image node  | no tag (defaults to latest) | node", "2 image php 8.3 | range | php:8.3"}, nil},
		{"a stage per architecture", "FROM node:26 AS base-amd64\nFROM node:24 AS base-arm64\nARG TARGETARCH\nFROM base-${TARGETARCH}",
			[]string{"1 image node 26 | range | node:26", "2 image node 24 | range | node:24"}, nil},
	})
}

func TestCopyAndMountFromNameImages(t *testing.T) {
	const alpine = "1 image alpine 3 | range | alpine:3"
	check(t, []example{
		{"COPY", "FROM alpine:3\nCOPY --chown=1 --from=node:26.1.0 /a /b", []string{alpine, "2 image node 26.1.0 | exact | node:26.1.0"}, nil},
		{"ADD", "FROM alpine:3\nADD --from=node:26.1.0 /a /b", []string{alpine, "2 image node 26.1.0 | exact | node:26.1.0"}, nil},
		{"COPY without from", "FROM alpine:3\nCOPY --chown=1 a b", []string{alpine}, nil},
		{"stage ARG", "ARG V=24\nFROM alpine:3\nARG V=26.1.0\nCOPY --from=node:$V /a /b",
			[]string{"2 image alpine 3 | range | alpine:3", "4 image node 26.1.0 | exact | node:$V | ARG V"}, nil},
		{"stage ARG with the global default", "ARG V=26.1.0\nFROM alpine:3\nARG V\nCOPY --from=node:$V /a /b",
			[]string{"2 image alpine 3 | range | alpine:3", "4 image node 26.1.0 | exact | node:$V | ARG V"}, nil},
		{"unknown", "FROM alpine:3\nARG TOOLS\nCOPY --from=$TOOLS /a /b", []string{alpine},
			[]string{`3 unresolved image "$TOOLS" of COPY --from is not resolved: ARG TOOLS has no default`}},
		{"mounts", "FROM alpine:3 AS base\nRUN --mount=type=cache,target=/c \\\n  --mount=type=bind,from=node:26.1.0,source=/a,target=/b \\\n  --mount=from=base,target=/d make",
			[]string{alpine, "3 image node 26.1.0 | exact | node:26.1.0"}, nil},
		{"ONBUILD", "FROM alpine:3\nONBUILD COPY --from=node:26.1.0 /a /b\nONBUILD RUN apk add \\\n  php82",
			[]string{alpine, "2 image node 26.1.0 | exact | node:26.1.0", "4 runtime php 8.2 | range | php82 | apk add"}, nil},
	})
}

func TestUnreadableInputIsReported(t *testing.T) {
	const node = "2 image node 26 | range | node:26"
	check(t, []example{
		{"empty", "", nil, nil},
		{"comments only", "# syntax=docker/dockerfile:1\n\n  # nothing\n", nil, nil},
		{"unknown instruction", "FRMO php:8.2\nFROM node:26", []string{node},
			[]string{`1 unresolved unknown instruction "FRMO" is skipped (1 in this file)`}},
		{"unterminated heredoc", "FROM node:26\nRUN <<EOF\napk add nodejs\n", nil, []string{"2 parse-error unterminated heredoc"}},
		{"UTF-16", "F\x00R\x00O\x00M\x00", nil, []string{"0 parse-error not a UTF-8 text file"}},
		{"a line above the limit keeps what came before", "\nFROM node:26\nRUN " + strings.Repeat("x", 70000), []string{node},
			[]string{"2 parse-error dockerfile line greater than max allowed size of 65535"}},
		{"runaway ARG", "ARG A=aaaaaaaaaa\n" + strings.Repeat("ARG A=$A$A$A$A$A$A$A$A\n", 30) + "FROM node:$A",
			[]string{"32 image node  | tag not resolved statically | node:$A | ARG A"}, nil},
		{"long reference", "FROM node:" + strings.Repeat("é", 150),
			[]string{"1 image node " + strings.Repeat("é", 150) + " | \"" + strings.Repeat("é", 100) + "...\" is not a version | node:" + strings.Repeat("é", 97)}, nil},
	})
}

func TestTemplatedDockerfileKeepsWhatIsLiteral(t *testing.T) {
	check(t, []example{
		{"whole image", "FROM {{ base_image }}\nRUN true", nil, []string{`1 unresolved image "?" of FROM is not resolved`}},
		{"tag", "FROM node:{{ version }}-alpine AS build\nCOPY --from=build a b",
			[]string{"1 image node  | tag not resolved statically | node:?-alpine"}, nil},
		{"a flag", "FROM scratch\nCOPY --from=composer:{{ version }} a b\nRUN --mount=from=node:{{ version }},target=/x make",
			[]string{"2 image composer  | tag not resolved statically | composer:?", "3 image node  | tag not resolved statically | node:?"}, nil},
		{"ERB", "FROM ruby:<%= version %> AS build\nFROM build",
			[]string{"1 image ruby <%= | \"<%=\" is not a version | ruby:<%="}, nil},
		{"a jq template", "RUN \\\n{{ if is_alpine then ( -}}\n  apk add php82 \\\n{{ ) else ( -}}\n  curl; \\\n{{ ) end -}}\n  apk add php83\nFROM node:26",
			[]string{"3 runtime php 8.2 | range | php82 | apk add", "7 runtime php 8.3 | range | php83 | apk add", "8 image node 26 | range | node:26"}, nil},
		{"control lines do not end a RUN", "{% if slim %}FROM node:26{% endif %}\nRUN apk add \\\n{% if php %}\n  php82 \\\n{{- if .Python }}\n  python3={{ .Python }} \\\n{{- end }}\n  curl",
			[]string{"1 image node 26 | range | node:26", "4 runtime php 8.2 | range | php82 | apk add",
				"6 runtime python  | not resolved statically | python3=? | apk add"}, nil},
	})
}

func TestOnlyDockerfilesAreReadAndReadErrorsAreWarnings(t *testing.T) {
	repo := &model.Repo{
		Files: []string{"Containerfile", "big.Dockerfile", "deployment.yaml", "docker/Dockerfile.dev"},
		Read: func(path string) ([]byte, error) {
			switch path {
			case "Containerfile":
				return nil, errors.New("permission denied")
			case "big.Dockerfile":
				return nil, model.ErrTooLarge
			case "docker/Dockerfile.dev":
				return []byte("FROM node:26"), nil
			}
			t.Errorf("read %s", path)
			return nil, nil
		},
	}

	components, warnings := dockerfile.Extract(repo)

	if len(components) != 1 || components[0].File != "docker/Dockerfile.dev" {
		t.Errorf("components: %+v", components)
	}
	if len(warnings) != 2 || warnings[0].Code != model.WarnRead || warnings[1].Code != model.WarnTooLarge {
		t.Errorf("warnings: %+v", warnings)
	}
}
