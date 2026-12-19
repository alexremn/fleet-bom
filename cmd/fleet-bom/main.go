// SPDX-License-Identifier: Apache-2.0

// Command fleet-bom finds where an affected runtime, a deprecated platform
// version or a removed Kubernetes feature gate is used across repositories.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/dockerfile"
	"github.com/alexremn/fleet-bom/internal/scan/gha"
	"github.com/alexremn/fleet-bom/internal/scan/hcl"
	"github.com/alexremn/fleet-bom/internal/scan/k8s"
	"github.com/alexremn/fleet-bom/internal/scan/manifest"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func init() {
	if info, ok := debug.ReadBuildInfo(); ok {
		version = versionOf(version, info.Main.Version)
	}
}

// versionOf prefers the stamped version; go install sets none, but records the
// version of the module.
func versionOf(stamped, module string) string {
	if stamped != "dev" || module == "" || module == "(devel)" {
		return stamped
	}
	return strings.TrimPrefix(module, "v")
}

// Exit codes.
const (
	exitClean    = 0
	exitError    = 1
	exitFindings = 2
)

// extractors is the fixed order in which extractors run.
var extractors = []model.Extractor{dockerfile.Extract, k8s.Extract, hcl.Extract, gha.Extract, manifest.Extract}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	context.AfterFunc(ctx, stop) // a second interrupt ends the process at once
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

// run is the whole program; tests call it directly.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	c := &cli{stdout: stdout, stderr: stderr, getenv: getenv, code: exitClean}
	if err := c.execute(ctx, args); err != nil {
		c.printError(err)
		return exitError
	}
	return c.code
}

func (c *cli) execute(ctx context.Context, args []string) (err error) {
	defer recoverTo(&err)
	root := c.rootCommand()
	root.SetArgs(append([]string{}, args...)) // cobra reads os.Args when it gets nil
	return root.ExecuteContext(ctx)
}

// recoverTo, when deferred, turns a panic into an error. Go ends a program that
// panics with code 2, which means "matches found" here. Every goroutine needs it.
func recoverTo(err *error) {
	caught := recover()
	if caught == nil {
		return
	}
	// Only the runtime's own words: another value can hold anything, a path of this machine included.
	reason := "panic"
	if runtimeErr, ok := caught.(runtime.Error); ok {
		reason = runtimeErr.Error()
	}
	*err = fmt.Errorf("internal error, a defect of fleet-bom: %s", reason)
}
