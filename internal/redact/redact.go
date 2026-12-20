// SPDX-License-Identifier: Apache-2.0

// Package redact removes credentials from text of scanned files.
package redact

import (
	"regexp"
	"strings"
)

// user is "token@" or "user:password@" at the start of a word that is no URL.
const user = `(^|[\s"'])(?:[^\s"':]*|[^\s"':]+:(?:[^\s"'/][^\s"']*)?)[^\s"':}]@`

var (
	address = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"<>]*`)
	// userInfo is "user:password@" before a host with a path, without a scheme,
	// as in an image reference. A digest (@sha256:...) has no "/".
	userInfo = regexp.MustCompile(`(^|[\s"'=,(\[{])[^\s"'/@:=,(\[{]+:[^\s"/][^\s"]*@([\w.-]+(?::\d+)?/)`)
	// userName is the same without a password, where a token can stand. The host
	// must look like one, because "name@1.2.3/path" is a version.
	userName = regexp.MustCompile(`(^|[\s"'=,(\[{])[^\s"'/@:=,(\[{]+@((?:(?:[\w-]+\.)+[a-zA-Z][\w-]+|\d+(?:\.\d+){3}|localhost|[\w.-]+:\d+)(?::\d+)?/)`)
	// parameters are "?name=value" after a path or name without a scheme, but
	// not the message in "${NAME:?text}".
	parameters = regexp.MustCompile(`([^\s"?:])\?[\w.%\[\]-]+=[^\s"]*`)
	// referenceUser is what stands before the host in an image or chart
	// reference, where "@" before a "/" has no other meaning. The host can be a
	// variable. What ends an expression, "${USER}@", is no secret.
	referenceUser = regexp.MustCompile(user + `((?:[\w.-]|\$|\$\{[^\s"'@}]*\}|\[[0-9a-fA-F:]+\])+(?::\d+)?/)`)
	// referenceHost is the same when only a host follows. It must look like one,
	// because "name@text" can be a wrong version.
	referenceHost = regexp.MustCompile(user + `((?:[\w-]+\.)+[a-zA-Z][a-zA-Z-]+(?::[\w.-]+)?(?:[\s"']|$))`)
	// imageUser is the same after "docker://" or "oci://". A token can hold "/",
	// and nothing after "?" or "#" is a host.
	imageUser = regexp.MustCompile(`^[^?#]*@([^@?#/]*/|(?:[\w-]+\.)+[a-zA-Z][a-zA-Z-]+(?::[\w.-]+)?(?:[^\w.:@-]|$))`)
	digest    = regexp.MustCompile(`@[a-z0-9]+:[0-9a-fA-F]+[^/@]*$`)
	// port is what may follow the host: a number or a placeholder.
	port = regexp.MustCompile(`:(?:\d*|[$%{\x{FFFD}].*)$`)
)

// URLs returns the text with every address in it cut down to what names the
// place: without user name, password, query and fragment.
func URLs(s string) string {
	if !strings.ContainsAny(s, "@?") && !strings.Contains(s, "://") {
		return s
	}
	s = address.ReplaceAllStringFunc(s, cleaned)
	s = userInfo.ReplaceAllString(s, "$1$2")
	s = userName.ReplaceAllString(s, "$1$2")
	return parameters.ReplaceAllString(s, "$1")
}

// Reference is URLs for text that holds references to images or charts. There a
// token can stand before any host: "token@registry/node". In other text that
// could be a version, "node@latest/bin", or a mail address.
func Reference(s string) string {
	s = URLs(s)
	if !strings.Contains(s, "@") {
		return s
	}
	s = referenceUser.ReplaceAllString(s, "$1$2")
	return referenceHost.ReplaceAllString(s, "$1$2")
}

// Repository is Reference for the address of a chart repository and nothing
// else, so that also "token@registry" has a host.
func Repository(s string) string {
	if strings.HasSuffix(s, "/") {
		return Reference(s)
	}
	return strings.TrimSuffix(Reference(s+"/"), "/")
}

func cleaned(url string) string {
	scheme, rest, _ := strings.Cut(url, "://")
	scheme += "://"
	isImage := strings.HasSuffix(scheme, "docker://") || strings.HasSuffix(scheme, "oci://")
	pin := ""
	if at := digest.FindStringIndex(rest); at != nil && isImage {
		rest, pin = rest[:at[0]], rest[at[0]:]
	}
	if isImage {
		rest = imageUser.ReplaceAllString(rest, "$1")
	}
	host := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		host = rest[:end]
	}
	isHost := !strings.Contains(host, "@") && (!strings.Contains(host, ":") || isImage || port.MatchString(host))
	if at := strings.LastIndexByte(rest, '@'); at >= 0 && !isHost {
		rest = rest[at+1:] // a password can hold "/", "?" and "#"
	} else if !isHost {
		rest = rest[len(host):] // what follows the password was cut off
	}
	if end := strings.IndexAny(rest, "?#"); end >= 0 {
		closing := rest[len(strings.TrimRight(rest, "')]},;")):]
		rest = rest[:end] + closing
	}
	return scheme + rest + pin
}
