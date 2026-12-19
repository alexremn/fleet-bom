// SPDX-License-Identifier: Apache-2.0

package dockerfile_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alexremn/fleet-bom/internal/model"
	"github.com/alexremn/fleet-bom/internal/scan/dockerfile"
)

// numbered returns format applied to 0, 1, 2, ... n-1.
func numbered(n int, format string) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, format, i)
	}
	return b.String()
}

// Each input is up to a megabyte or so. Work that grows with its square takes
// minutes; the bound leaves room for the race detector on a busy machine.
func TestHostileFilesTakeLinearTime(t *testing.T) {
	const bound = 15 * time.Second
	long := "ARG A=" + strings.Repeat("a", 8000) + "\n"
	for name, content := range map[string]string{
		"package managers as variables": "RUN " + strings.Repeat("$apt \\\n", 200_000) + "true",
		"package managers as values":    "RUN " + strings.Repeat("apt -o \\\n", 60_000) + "true",
		"many ARGs and many RUNs":       numbered(20_000, "ARG A%d=1\n") + strings.Repeat("RUN true\n", 20_000),
		"many ARGs and unknown words":   numbered(20_000, "ARG A%d=1\n") + "RUN apk add " + numbered(40_000, "a$b%d \\\n") + "x",
		"many ENVs":                     "FROM scratch\n" + numbered(20_000, "ENV A%d=1\n"),
		"many stages":                   numbered(25_000, "FROM scratch AS stage-%d\n") + numbered(25_000, "COPY --from=stage-${X}-%d a b\n"),
		"pins that are not verbatim":    "RUN apk add " + numbered(25_000, "nodejs\"=\"1.0.%d \\\n") + "x",
		"growing values":                long + numbered(25_000, "ARG B%d=$A$A\n"),
		"growing shell variables":       "RUN " + numbered(25_000, "v+=\" a%d\"; \\\n") + "true",
		"patterns":                      long + strings.Repeat("ARG B=${A%%"+strings.Repeat("*a", 3500)+"b}\n", 150),
		"nested scripts":                "RUN " + strings.Repeat("sh -c \\\n", 60_000) + "true",
		"nested ONBUILD":                strings.Repeat("ONBUILD \\\n", 60_000) + "RUN true",
	} {
		t.Run(name, func(t *testing.T) {
			repo := &model.Repo{
				Files: []string{"Dockerfile"},
				Read:  func(string) ([]byte, error) { return []byte(content), nil },
			}
			start := time.Now()

			dockerfile.Extract(repo)

			if took := time.Since(start); took > bound {
				t.Errorf("%d bytes took %v", len(content), took)
			} else {
				t.Logf("%d bytes took %v", len(content), took)
			}
		})
	}
}
