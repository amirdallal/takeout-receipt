# Contributing

Thank you for wanting to help. Issues and pull requests are welcome.

## Before you start

- For anything larger than a small fix, open an issue first so we can agree on the approach.
- Keep a pull request to one change. Small pull requests are reviewed faster.
- Run the project checks before you open the pull request, the same ones CI runs:
  `gofmt -l .` (prints nothing), `go vet ./...`, `go tool staticcheck ./...` and `go test ./...`.
- A change to the HTML report changes its golden files: run `go test ./internal/render -update`
  and include the diff of `internal/render/testdata/` in the pull request.
- Test data is synthetic only. Never add a real person's photos, names or Takeout files.

## AI-assisted contributions

AI tools are welcome here. This project was built with them too, and its README says how. The rules are the same
for every line, however it was written:

1. **Disclose it.** Say in the pull request which parts an AI tool generated or changed, and which tool you used.
2. **Understand every line you submit.** You should be able to explain any line in review without asking the tool.
   If you cannot, do not submit it.
3. **Own it.** You are responsible for the change: its correctness, its tests, and its licence. Do not submit code
   or text that an AI tool reproduced from a source you cannot license under this project's licence.
4. **Test it.** Every behaviour the change adds or alters is covered by a test or a demo in the pull request.

Pull requests that look generated and unreviewed (unrelated churn, invented APIs, tests that do not run) are closed
without detailed review.

## Reporting security problems

Do not open a public issue for a vulnerability. Follow [SECURITY.md](SECURITY.md).

## Licence

By contributing, you agree that your contribution is licensed under this repository's licence (see `LICENSE`).
