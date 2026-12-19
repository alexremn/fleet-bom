# Contributing to fleet-bom

The worst thing fleet-bom can do is report "nothing found" when there is something. The second worst is noise. When
a value cannot be read with certainty, report it as possible or as a warning; never drop it silently.

## Development

You need make, git and Docker. Every target runs in a container:

```bash
make ci                                  # all checks; run it before a pull request
make test PKG=./internal/scan/hcl/...    # go test -race, for some packages
make lint
make build                               # a Linux binary in bin/
make run ARGS="query node examples/fleet/payments-api"
```

## Ground rules

- Write the failing test first. Name it as a sentence about the behaviour and test through the exported surface.
- Parse a file with a parser for its format, not with regular expressions.
- Text from a scanned file is untrusted. Escape it for every output, stderr included.
- The same input gives the same bytes: no map order, time or absolute path in an output.
- Every `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- A rule in `catalog/` needs a primary source in `references` for every version and date it states.
- `examples/expected/findings.tsv` is written by hand. When a change adds or removes a finding there, say why in the
  pull request. The reports next to it are generated; see [examples/README.md](examples/README.md).

## Commits and pull requests

- Conventional commits: `feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`.
- Contributions are licensed under Apache-2.0.
- Participation is governed by the [Code of Conduct](CODE_OF_CONDUCT.md).
