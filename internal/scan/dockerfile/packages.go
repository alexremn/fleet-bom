// SPDX-License-Identifier: Apache-2.0

package dockerfile

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/redact"
	"github.com/alexremn/fleet-bom/internal/shellwords"
	"github.com/alexremn/fleet-bom/internal/version"
)

// manager is a package manager. The flags are those whose value is the next
// word: read as a package, the value would be a false finding.
type manager struct {
	install    string
	via        string
	shortFlags string
	longFlags  string // separated by spaces
}

var managers = map[string]manager{
	"apk": {
		install: "add", via: "apk add", shortFlags: "ptX",
		longFlags: " --root --virtual --repository --repositories-file --arch --keys-dir --cache-dir --cache-max-age --progress-fd --timeout --wait ",
	},
	"apt-get": {install: "install", via: "apt-get install", shortFlags: aptShort, longFlags: aptLong},
	"apt":     {install: "install", via: "apt install", shortFlags: aptShort, longFlags: aptLong},
}

const (
	aptShort = "acoPt"
	aptLong  = " --option --config-file --target-release --default-release --host-architecture --build-profiles --with-source --solver --planner "
)

// packages returns the words of a package list; ok is false when args are not
// those of an install command. read is the number of args looked at.
func (m manager) packages(args []shellwords.Word) (list []shellwords.Word, read int, ok bool) {
	for i := 0; i < len(args); i++ {
		text := args[i].Text
		switch {
		case strings.HasPrefix(text, "-"):
			if m.takesNext(text) {
				i++
			}
		case ok:
			list = append(list, args[i])
		case text == m.install:
			ok = true
		case !strings.HasPrefix(text, "$"): // "apt-get $OPTS install"
			return nil, i, false
		}
	}
	return list, len(args), ok
}

// takesNext reports whether the value of a flag is the next word.
func (m manager) takesNext(flag string) bool {
	if strings.HasPrefix(flag, "--") {
		return strings.Contains(m.longFlags, " "+flag+" ")
	}
	// In "-yt release" the value follows; in "-oX=Y" it is the rest of the word.
	first := strings.IndexAny(flag, m.shortFlags+"=")
	return first == len(flag)-1 && flag[first] != '='
}

var (
	epoch = regexp.MustCompile(`^\d+:`)
	// lastNumber is a pin that can go on with another digit: "26.1*" is 26.10 too.
	lastNumber = regexp.MustCompile(`^(?:\d+\.){1,2}[1-9]\d*$`)
	// The version is in the name: php82-fpm, php7, php8.2-cli, python3.12-venv,
	// and in Wolfi php-8.2-fpm, python-3.12, nodejs-26.
	phpPackage    = regexp.MustCompile(`^(?:libapache2-mod-)?php-?(\d)\.?(\d*)(?:-.+)?$`)
	pythonPackage = regexp.MustCompile(`^python-?(\d\.\d+)(?:-.+)?$`)
	nodePackage   = regexp.MustCompile(`^nodejs-(\d+)(?:-minimal(?:-compat)?)?$`)
	// openPackage is the name of a runtime with an unknown rest: php${V}-fpm.
	openPackage = regexp.MustCompile(`^(?:libapache2-mod-)?(nodejs|php|python)(?:-?\d[\d.]*)?` + model.Unknown)
	// openName can be a runtime of Wolfi or an extension: php-$V.
	openName = regexp.MustCompile(`^(?:nodejs|php|python)-` + model.Unknown)
)

// runtimePackage reads name[=version] of apk or apt as the runtime it installs.
func runtimePackage(text string) (c model.Component, ok bool) {
	name, pin := cutPin(redact.URLs(text))
	runtime, named := "", ""
	switch name {
	case "nodejs", "nodejs-current":
		runtime = "node"
	case "python3", "python3-minimal":
		runtime = "python"
	case "php", "php-cli", "php-fpm", "php-cgi", "php-apache2", "libapache2-mod-php":
		runtime = "php"
	default:
		if m := phpPackage.FindStringSubmatch(name); m != nil {
			runtime, named = "php", strings.TrimSuffix(m[1]+"."+m[2], ".")
		} else if m := pythonPackage.FindStringSubmatch(name); m != nil {
			runtime, named = "python", m[1]
		} else if m := nodePackage.FindStringSubmatch(name); m != nil {
			runtime, named = "node", m[1]
		} else if m := openPackage.FindStringSubmatch(name); m != nil {
			runtime, pin = m[1], model.Unknown
		} else {
			return model.Component{}, false
		}
	}
	if pin == "" && named == "" {
		return model.New(model.KindRuntime, runtime, "",
			version.Unknown("no version pinned: the base image's package index decides")), true
	}
	spec := pinSpec(pin)
	// php82-redis=6.0.2 pins the extension, not PHP.
	if named != "" && (!spec.Known() || !strings.HasPrefix(pin, named+".")) {
		pin, spec = named, version.ParseTag(named)
	}
	if strings.Contains(pin, model.Unknown) {
		pin = ""
	}
	return model.New(model.KindRuntime, runtime, pin, spec), true
}

// cutPin splits name[@repository][:arch][/release][op version[@repository]].
// The pin keeps an operator that makes it a range.
func cutPin(text string) (name, pin string) {
	end := strings.IndexAny(text, "<>=~@:/")
	if end < 0 {
		return text, ""
	}
	name, rest := text[:end], text[end:]
	start := strings.IndexAny(rest, "<>=~")
	if start < 0 {
		return name, ""
	}
	rest, _, _ = strings.Cut(rest[start:], "@")
	pin = strings.TrimLeft(rest, "<>=~")
	operator := rest[:len(rest)-len(pin)]
	pin = epoch.ReplaceAllString(pin, "")
	if pin != "" && strings.ContainsAny(operator, "<>") {
		pin = operator + pin
	}
	return name, pin
}

func pinSpec(pin string) version.Spec {
	if strings.HasPrefix(pin, "<") || strings.HasPrefix(pin, ">") {
		return version.ParseSpec(pin, version.Semver)
	}
	// apt accepts a wildcard: "26.*", "26.3.0*".
	start, isWildcard := strings.CutSuffix(pin, "*")
	if isWildcard && lastNumber.MatchString(start) {
		return version.ParseSpec(fmt.Sprintf("%s || >=%[1]s0 <=%[1]s9", start), version.Semver)
	}
	return version.ParseTag(strings.TrimSuffix(start, "."))
}
