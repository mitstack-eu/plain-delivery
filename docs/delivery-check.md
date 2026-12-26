# Sorting files and placed releases

`pr-delivery` sorts each changed file to decide whether a test has to come first, by the rules
in `classRules` in `cmd/pr-delivery/classify.go`.

## Which class a file gets

The first row that fits decides.

| Class | Files |
|---|---|
| Other, at any depth | `*.md`, `go.mod`, `go.sum`, `package.json`, `package-lock.json` and a submodule's pin |
| Other, at the repository's root | `docs/`, `product/`, `.shared/`, `blocks/pins/`, `blocks/capability-pins/`, `LICENSE`, `.gitmodules`, and three seeded paths of mitstack's own that `classRules` lists |
| Test, by folder | `testdata/`, `__tests__/` and `repotest/` at any depth, and `app/src/test/`, `app/e2e/` and `scripts/test/` at the root |
| Test, by name | `*_test` with the ending `.go`, `.py`, `.sh`, `.js`, `.jsx`, `.ts` or `.tsx`; `*.test` with `.sh` or one of the last four; `*.spec` with one of the last four; `test_*.py`, `testlib-*.sh`, `testlib_*.py`, `*.tftest.hcl` and `tests/terraform.tfvars` |
| Code | Everything else, a `Dockerfile.tmpl` included |

A file that only moved, with no edit, counts as neither a test nor code.

## When a workflow or a Dockerfile is no code

A change that only moves versions needs no test. Any other changed line keeps the whole file
code, for every author.

**In a workflow under `.github/workflows/`**, each changed line must replace one line, in one of
these forms:

- A `uses:` line where only the version after `@` and its comment differ.
- An `image:` line written `<image>:<tag>@sha256:<digest>`, where both the tag and the digest
  differ and the image itself stays the same. An image named by its tag alone stays code.

```diff
-      - uses: actions/checkout@34e114876b0b11c390a56381ad16ebd13914f8d5 # v7.0.0
+      - uses: actions/checkout@08c6903cd8c0fde910a37f88322edcfb5dd907a8 # v7.0.1
```

**In a file named `Dockerfile`**, each added or removed line must be one of these, where M is a
Go module and V a full version such as `v1.47.0`. `@latest` does not count.

- `--replace M=M@V`, with the same module on both sides.
- One or more `M@V` arguments of `go get`.
- A comment. One shaped like `# word=` stays code, since Docker may read it as an instruction
  about the file.

The line may end in `;`, `\` or both. A `RUN` line and a `--with` line stay code. So does a
change at line 1, or a line added or removed right below it, because Docker reads such
instructions at the top of the file.

## Which apps are spared a rule

GitHub gives a login ending in `[bot]` only to a GitHub App, so no person can take one. The
two lists are `keylessApps` and `releaseApps` in `cmd/pr-delivery/run.go`. Only a change to that
file adds an app to them.

| Author | Keys | Test before code |
|---|---|---|
| `dependabot[bot]`, `mitstack-ci[bot]` | Not judged, and the board is not asked | Judged, except for a placed release |
| `mitstack-platform[bot]`, on a placed release | Judged. The title must name a claimed issue, and a commit may name none | Not judged |
| Everybody else, and `mitstack-platform[bot]` on any other pull request | Judged | Judged |

## What counts as a placed release

A placed release only copies the finished files that another repository released into one
folder of yours. The command proves that from a lock file, a list of the files with their
digests. It runs nothing from the pull request. All of this must hold at the head commit:

- One folder below the repository's root holds every changed path. When several do, the
  deepest one with a lock counts.
- That folder's root holds exactly one `*.lock` file. Each line, other than a `#` comment, is a
  sha256 in hex, two spaces and a path inside the folder.
- The lock lists every other file in the folder with its right digest, and nothing else.
- Each file is a plain file, and never an executable, a link or a submodule.

When the lock does not match, the command prints why and judges the pull request in full. When
git cannot read the folder, the run fails. A person's pull request is never spared this way,
since a person can rewrite the lock to match a hand edit.

A pipeline that files the issue for a release first asks whether it is one.
`--placed-release` judges nothing else. It exits 0 only for a placed release by an app in
`releaseApps`, and 1 for any other pull request:

```sh
PR_AUTHOR="mitstack-platform[bot]" \
  go run github.com/mitstack-eu/plain-delivery/cmd/pr-delivery@<tag> \
  --repo . --base origin/main --head HEAD --placed-release
```
