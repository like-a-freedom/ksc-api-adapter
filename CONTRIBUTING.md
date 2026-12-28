# Contributing

Run the checks in [AGENTS.md](AGENTS.md) from the repository root. See [the release guide](docs/quality-and-release.md) for contract tests and image builds.

Keep the Go client independent of Docker Compose. Change the HTTP contract and its tests together. Use a disposable lab for live tests. Keep credentials and test data out of Git.

## Coverage

CI measures Go statement coverage even when Codecov is unavailable. The live tests skip calls that require lab credentials. CI runs the OpenAPI contract suite separately.

To publish coverage, enable the repository in Codecov. Add the upload token to GitHub Actions as the repository secret `CODECOV_TOKEN`. Set the repository variable `CODECOV_ENABLED` to `true`. Run Adapter CI on `main` to populate the badge. Pull requests never receive the upload token.
