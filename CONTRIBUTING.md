# Contributing

Run the checks in [AGENTS.md](AGENTS.md) from the repository root. See [the release guide](docs/quality-and-release.md) for contract tests and image builds.

Keep the Go client independent of Docker Compose. Change the HTTP contract and its tests together. Use a disposable lab for live tests. Keep credentials and test data out of Git.

