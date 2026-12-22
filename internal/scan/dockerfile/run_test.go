// SPDX-License-Identifier: Apache-2.0

package dockerfile_test

import (
	"testing"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/dockerfile"
	"github.com/alexremn/fleet-bom/internal/version"
)

func TestPackageNameAndPinGiveTheVersion(t *testing.T) {
	for word, want := range map[string]string{
		"nodejs":                   "node  | " + notPinned,
		"nodejs-current":           "node  | " + notPinned,
		"nodejs=26.3.0-r0":         "node 26.3.0-r0 | exact",
		"nodejs~=26.3":             "node 26.3 | range",
		"nodejs~26":                "node 26 | range",
		"nodejs=26.*":              "node 26.* | range",
		"nodejs=26.3.0*":           "node 26.3.0* | exact",
		"'nodejs>=26.1'":           "node >=26.1 | range",
		"nodejs@edge":              "node  | " + notPinned,
		"nodejs=26.3.0-r0@edge":    "node 26.3.0-r0 | exact",
		"nodejs:amd64=26.3.0-1":    "node 26.3.0-1 | exact",
		"nodejs/trixie":            "node  | " + notPinned,
		"nodejs=$UNSET":            "node  | not resolved statically",
		"nodejs=$(cat version)":    "node  | not resolved statically",
		"python3=3.11.2-1+b1":      "python 3.11.2-1+b1 | exact",
		"python3.12":               "python 3.12 | range",
		"python3.12-venv":          "python 3.12 | range",
		"python3.12=3.12.3-1":      "python 3.12.3-1 | exact",
		"python$UNSET":             "python  | not resolved statically",
		"php=2:8.2+93":             "php 8.2+93 | range",
		"php-cli":                  "php  | " + notPinned,
		"php-fpm":                  "php  | " + notPinned,
		"php-cgi":                  "php  | " + notPinned,
		"php-apache2":              "php  | " + notPinned,
		"libapache2-mod-php":       "php  | " + notPinned,
		"libapache2-mod-php8.2":    "php 8.2 | range",
		"python3-minimal":          "python  | " + notPinned,
		"php82":                    "php 8.2 | range",
		"php82-fpm=8.2.10-r0":      "php 8.2.10-r0 | exact",
		"php82-pecl-redis=6.0.2-r": "php 8.2 | range",
		"php8.2-fpm":               "php 8.2 | range",
		"php8.2-{cli,fpm}":         "php 8.2 | range",
		"php8.2-fpm=$UNSET":        "php 8.2 | range",
		"php7-fpm":                 "php 7 | range",
		"php$UNSET-fpm":            "php  | not resolved statically",
		"nodejs-doc":               "",
		"python3-pip":              "",
		"php-mysql":                "",
		"nodejs-26":                "node 26 | range",
		"nodejs-26=26.3.0-r0":      "node 26.3.0-r0 | exact",
		"nodejs-26-minimal":        "node 26 | range",
		"nodejs-26-minimal-compat": "node 26 | range",
		"nodejs-26-doc":            "",
		"php-8.$UNSET":             "php  | not resolved statically",
		"php-8.2":                  "php 8.2 | range",
		"php-8.2-fpm":              "php 8.2 | range",
		"php-8.2-redis=6.0.2-r0":   "php 8.2 | range",
		"python-3.12":              "python 3.12 | range",
		"python-3.12-dev~3.12.4":   "python 3.12.4 | exact",
		"nodejs=26.1*":             "node 26.1* | range",
		"libphp$UNSET":             "",
		"!nodejs":                  "",
	} {
		t.Run(word, func(t *testing.T) {
			components, warnings := extract(t, "RUN apk add "+word)
			if want == "" {
				assertLines(t, "components", components, nil)
			} else {
				raw := word
				switch word {
				case "'nodejs>=26.1'":
					raw = "nodejs>=26.1"
				case "nodejs=$(cat version)":
					raw = "nodejs=$(cat"
				}
				assertLines(t, "components", components, []string{"1 runtime " + want + " | " + raw + " | apk add"})
			}
			assertLines(t, "warnings", warnings, nil)
		})
	}
}

// The "*" of apt stands for any text, so "26.1*" is 26.10 as well.
func TestWildcardPinCanGoOnWithAnotherDigit(t *testing.T) {
	for _, tc := range []struct {
		pin, constraint string
		want            version.Outcome
	}{
		{"26.1*", "26.1", version.Possible},
		{"26.1*", ">=26.15.1", version.Possible},
		{"26.1*", "<26.20", version.Confirmed},
		{"26.1*", "26.2", version.NoMatch},
		{"26.1.*", "26.1", version.Confirmed},
		{"26.3.0*", "26.3.0", version.Confirmed},
		{"26.3.1*", "26.3.12", version.Possible},
		{"26.3.1-1*", "26.3.1", version.Confirmed},
		{"26*", "26", version.Confirmed},
	} {
		t.Run(tc.pin+" "+tc.constraint, func(t *testing.T) {
			components, _ := dockerfile.Extract(&model.Repo{
				Files: []string{"Dockerfile"},
				Read:  func(string) ([]byte, error) { return []byte("RUN apt-get install nodejs=" + tc.pin), nil },
			})
			constraint, err := version.ParseConstraint(tc.constraint)
			if err != nil || len(components) != 1 {
				t.Fatal(err, components)
			}
			if got := version.Match(components[0].Spec, constraint).Outcome; got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestInstallCommandIsRecognisedInEveryPosition(t *testing.T) {
	for command, via := range map[string]string{
		"apk add php82":                                             "apk add",
		"apk --no-cache add php82":                                  "apk add",
		"apk -X https://x/nodejs --root /r add php82":               "apk add",
		"/sbin/apk add php82":                                       "apk add",
		"xx-apk add php82":                                          "apk add",
		"apk add -U -t nodejs php82":                                "apk add",
		"apk add -Ut nodejs php82":                                  "apk add",
		"apk add --virtual nodejs --repository python3 php82":       "apk add",
		"apk add --virtual=nodejs php82":                            "apk add",
		"apk add --no-cache -- php82":                               "apk add",
		"apt install php8.2-cli":                                    "apt install",
		"apt-get -y install php8.2-cli":                             "apt-get install",
		"apt-get -o X=Y install php8.2-cli":                         "apt-get install",
		"apt-get -oX=Y -qq install php8.2-cli":                      "apt-get install",
		"apt-get $OPTS install php8.2-cli":                          "apt-get install",
		"apt-get install -yqqt nodejs php8.2-cli":                   "apt-get install",
		"apt-get install -t=nodejs php8.2-cli":                      "apt-get install",
		"apt-get install --target-release nodejs php8.2-cli -y":     "apt-get install",
		"DEBIAN_FRONTEND=noninteractive apt-get install php8.2-cli": "apt-get install",
		"sudo -E env DEBIAN_FRONTEND=x apt-get install php8.2-cli":  "apt-get install",
		"timeout 60 apt-get install php8.2-cli":                     "apt-get install",
		"if ! apt-get install php8.2-cli; then exit 1; fi":          "apt-get install",
		"if true; then apk add php82; else true; fi":                "apk add",
		"for i in 1 2; do apk add php82 && break; done":             "apk add",
		"{ apk add php82; }":                                        "apk add",
		"(apk add php82)":                                           "apk add",
		"( apk add php82 )":                                         "apk add",
		"case $ID in alpine) apk add php82 ;; esac":                 "apk add",
		"[ -f /x ] && apk add php82":                                "apk add",
		"sh -ec 'apk update && apk add php82'":                      "apk add",
		`["apk", "add", "php82"]`:                                   "apk add",
		`["/bin/sh", "-c", "apk update && apk add php82"]`:          "apk add",
		"--network=none apk add php82":                              "apk add",
		"apk add php82 >/dev/null 2>&1":                             "apk add",
	} {
		t.Run(command, func(t *testing.T) {
			raw := "php82"
			if via != "apk add" {
				raw = "php8.2-cli"
			}

			components, warnings := extract(t, "RUN "+command)

			assertLines(t, "components", components, []string{"1 runtime php 8.2 | range | " + raw + " | " + via})
			assertLines(t, "warnings", warnings, nil)
		})
	}
}

func TestOtherCommandsInstallNothing(t *testing.T) {
	for _, command := range []string{
		"apk del nodejs", "apt-get remove nodejs", "apt-get update", "npm install nodejs", "echo apk add nodejs",
		`echo "apk add nodejs"`, "true # apk add nodejs", "command -v apk", "$apt install nodejs", "apk info nodejs",
	} {
		t.Run(command, func(t *testing.T) {
			components, warnings := extract(t, "RUN "+command)
			assertLines(t, "components", components, nil)
			assertLines(t, "warnings", warnings, nil)
		})
	}
}

func TestRunReportsTheLineOfThePackage(t *testing.T) {
	check(t, []example{
		{"continuations, comments and blank lines", "RUN echo php82 \\\n# php82\n\n && apk add curl \\\n  # php82\n  php82 \\\n  nodejs",
			[]string{"6 runtime php 8.2 | range | php82 | apk add", "7 runtime node  | " + notPinned + " | nodejs | apk add"}, nil},
		{"another escape character", "# escape=`\nRUN apk add `\n  curl `\n  php82",
			[]string{"4 runtime php 8.2 | range | php82 | apk add"}, nil},
		{"heredoc", "RUN --mount=type=cache,target=/c \\\n  <<-EOF\n\tapk add \\\n\t  curl php82\n\tEOF\nRUN apk add php83",
			[]string{"4 runtime php 8.2 | range | php82 | apk add", "6 runtime php 8.3 | range | php83 | apk add"}, nil},
		{"heredoc for a shell", "RUN bash -e <<'EOF'\napk add php82\nEOF", []string{"2 runtime php 8.2 | range | php82 | apk add"}, nil},
		{"nested shell", "RUN sh -c \"apk update && \\\n  apk add php82\"", []string{"2 runtime php 8.2 | range | php82 | apk add"}, nil},
		{"exec form", "RUN [\"apk\", \\\n  \"add\", \\\n  \"php82\"]", []string{"3 runtime php 8.2 | range | php82 | apk add"}, nil},
		{"one component per version", "RUN apk add php82 \\\n php82-fpm php83 \\\n && apk add php82-curl",
			[]string{"1 runtime php 8.2 | range | php82 | apk add", "2 runtime php 8.3 | range | php83 | apk add"}, nil},
		{"quote in a file that a script writes", "RUN <<EOF\ncat > /etc/motd <<MOTD\nDon't edit\nMOTD\napk add php82\nEOF\nRUN apk add php83",
			[]string{"5 runtime php 8.2 | range | php82 | apk add", "7 runtime php 8.3 | range | php83 | apk add"}, nil},
		{"script that a script writes", "RUN cat > /x.sh <<EOF && sh /x.sh\napk add php82\nEOF",
			[]string{"2 runtime php 8.2 | range | php82 | apk add"}, nil},
		{"heredoc of COPY is a file", "COPY <<EOF /x\napk add php82\nEOF", nil, nil},
	})
}

func TestVariablesInPackagesAreResolved(t *testing.T) {
	check(t, []example{
		{"stage ARG", "ARG V=24\nFROM scratch\nARG V=26.3.0\nRUN apk add nodejs=${V}-r0",
			[]string{"4 runtime node 26.3.0-r0 | exact | nodejs=${V}-r0 | apk add"}, nil},
		{"global ARG that is not redeclared", "ARG V=26.3.0\nFROM scratch\nRUN apk add nodejs=$V",
			[]string{"3 runtime node  | not resolved statically | nodejs=$V | apk add"}, nil},
		{"fallback, because the base image can set the variable", "FROM node:26\nRUN apk add nodejs=${NODE_VERSION:-26.3.0}",
			[]string{"1 image node 26 | range | node:26", "2 runtime node  | not resolved statically | nodejs=${NODE_VERSION:-26.3.0} | apk add"}, nil},
		{"ENV wins over ARG", "FROM scratch\nENV V 8.2\nARG V=8.3\nRUN apt install php$V-cli",
			[]string{"4 runtime php 8.2 | range | php$V-cli | apt install"}, nil},
		{"shell variable", "RUN set -x; deps=' \\\n   curl \\\n   nodejs=26.3.0-r0 \\\n  ' \\\n  && apk add $deps",
			[]string{"3 runtime node 26.3.0-r0 | exact | $deps | apk add"}, nil},
		{"shell list that grows", "RUN deps=curl; deps+=' php82'; deps=\"$deps nodejs=26.3.0-r0\"; apk add $deps",
			[]string{"1 runtime node 26.3.0-r0 | exact | $deps | apk add", "1 runtime php 8.2 | range | $deps | apk add"}, nil},
		{"shell variable with two values", "RUN case $(arch) in x86) v=26.1.0;; arm) v=26.9.0;; esac; apk add nodejs=$v",
			[]string{"1 runtime node  | not resolved statically | nodejs=$v | apk add"}, nil},
		{"ARG overwritten in the shell", "ARG V=24.1.0\nRUN V=$(cat version) && apk add nodejs=$V",
			[]string{"2 runtime node  | not resolved statically | nodejs=$V | apk add"}, nil},
		{"a shell variable ends with its RUN", "RUN V=26.1.0\nRUN apk add nodejs=$V",
			[]string{"2 runtime node  | not resolved statically | nodejs=$V | apk add"}, nil},
		{"unknown list", "FROM scratch\nRUN apk add $DEPS nodejs",
			[]string{"2 runtime node  | " + notPinned + " | nodejs | apk add"},
			[]string{`2 unresolved packages "$DEPS" of apk add are not resolved`}},
		{"runtime or extension", "RUN apk add php-$V php-$V-fpm", nil,
			[]string{`1 unresolved packages "php-$V" of apk add are not resolved`, `1 unresolved packages "php-$V-fpm" of apk add are not resolved`}},
		{"list from a file", "RUN cat list | xargs apt-get install -y", nil,
			[]string{`1 unresolved packages "xargs" of apt-get install are not resolved`}},
	})
}
