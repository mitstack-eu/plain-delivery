# plain-delivery

This repository holds the commands that connect mitstack's repositories to
the board, Plain, the work tracker where every piece of work is an issue with
a key such as `MIT-123`. Two commands judge a pull request before it merges,
and a third records on the board which issues a push to `main` delivered. A
fourth names the layer a repository belongs to, which is the part of
mitstack that owns its changes, such as the core platform or a builder's
block. This page is for the mitstack engineer who maintains those commands or
the CI that runs them.

| Path | What it does |
|---|---|
| `cmd/pr-keys` | Fails a pull request unless at least one of its commits and its title each name a board key |
| `cmd/pr-delivery` | Fails a pull request whose code lands before its tests, or whose keys are not issues claimed on the board |
| `cmd/board-delivery` | Records once, on the board's `/v1/delivered` endpoint, the keys a push to `main` delivered |
| `cmd/repo-layer` | Prints the layer a repository belongs to, and the table row or manifest line it read that from |
| `boardkeys` | Derives which keys a commit subject or body delivers, and which it only references |
| `layer` | Holds the one rule that places a repository in its layer |

## How a key counts

A key counts in two forms, and `boardkeys` is the one place that tells them
apart.

A delivering key leads the subject or title in a key list closed by a colon,
as in `MIT-123: fix the thing` or `MIT-123, MIT-124: fix two things`. It may
instead sit on its own `Jira:` trailer line in the body. A delivering key
moves its issue to Done once the change reaches `main`.

A reference closes the subject or title in a group, as in
`fix the thing (refs MIT-123)`, or sits on a `Jira-refs:` trailer line. It
names the issue and leaves its status alone. A change whose issue also needs a
release in another repository takes a reference, so the issue closes only when
that later delivery lands.

A key anywhere else, such as in the middle of a subject or inside a merge
commit's default branch name, is prose and counts as neither.

## How the key gate judges a pull request

`pr-keys` passes a pull request only when at least one commit in its
`base..head` range and its own title each name a key, delivering or
referencing. Both halves are checked because either can reach `main`: a merge
or a rebase lands the commits, while a squash lands only the title. The title
comes from `--title`, or from the `PR_TITLE` environment variable when the
flag is absent.

## How the delivery check judges a pull request

`pr-delivery` holds a pull request to two rules: its failing tests land
before the code that passes them, and every key it names is an issue someone
has claimed. It reads the commits from the merge base of `--base` and
`--head` to `--head`, oldest first, leaving out merge commits.

The first rule sorts each changed path into one of three classes, from the one
table in `cmd/pr-delivery/classify.go`.

| Class | Examples |
|---|---|
| test | `*_test.go`, `*_test.sh`, `*.test.ts`, an OpenTofu test `*.tftest.hcl`, the `terraform.tfvars` that `tofu test` loads from a `tests/` directory, a Playwright spec under `app/e2e/`, anything under a `testdata/` directory |
| other | Markdown, `docs/`, a block pin under `blocks/pins/`, a submodule pin, the root `.gitmodules` file that lists the submodules, `go.mod`, `go.sum`, `package-lock.json`, a workflow change that only moves action and image versions, and a Dockerfile change that only moves module versions |
| code | Every path the table does not name |

A workflow under `.github/workflows/` is code, with one exception that
`classifyPatch` in `cmd/pr-delivery/classify.go` reads from the commit's
patch. The file counts as other, like a `go.sum` line, when every changed
line is replaced one for one and each replacement moves only a version, in one
of two forms:

1. A `uses:` line where only the version after `@` and its trailing comment
   differ.
2. An `image:` line named by tag and digest, as `<image>:<tag>@sha256:<digest>`,
   where both the tag and the digest differ. Its trailing comment may differ
   too, while its registry, port, repository and indentation stay as they were.

Dependabot's Actions bump changes exactly the first form, as in this
illustration, whose hashes are placeholders rather than real releases:

```diff
-      - uses: actions/checkout@34e114876b0b11c390a56381ad16ebd13914f8d5 # v7.0.0
+      - uses: actions/checkout@08c6903cd8c0fde910a37f88322edcfb5dd907a8 # v7.0.1
```

An update of a test tool often moves the container image that carries the
tool, which is the second form:

```diff
-      image: mcr.microsoft.com/playwright:v1.65.1-noble@sha256:1507cbfc550a63a6b7396791ca4f00df17beb56342d2447b3f106c306f525579
+      image: mcr.microsoft.com/playwright:v1.65.2-noble@sha256:d25b33f3d4d72b7cdc149823ebe8ced8df5d9cd2ceb543cfc92e1bfac071d2e5
```

The rule holds for every author. Any other changed line, such as an added
`with:` input, a new step, a different action or an image named by its tag
alone, keeps the file code.

A file named `Dockerfile` is code too, with a second exception that
`modulePinsOnly` in `cmd/pr-delivery/classify.go` reads from the patch. A
module move often adds lines and rewraps the comment above them, so this rule
judges each added and removed line on its own. Below, M is a Go module path,
whose first element holds a dot as Go requires, and V a full version such as
`v1.47.0`, so `@latest` does not count. The file counts as other when every
added and removed line is one of three kinds:

1. A `--replace M=M@V` line for xcaddy, the tool that builds Caddy with
   chosen modules, naming the same module M on both sides of the `=`.
2. A line of one or more `M@V` arguments to `go get`, either on the
   `go get` line itself or on a line that continues it.
3. A comment, unless it is shaped like a parser directive, as the paragraph
   on directives below sets out.

A line may end in a semicolon, a backslash or both, since these lines sit
inside a multi-line `RUN` command. This patch, which adds a module after the
last `--replace` of a build, counts as other:

```diff
-      --replace github.com/go-jose/go-jose/v4=github.com/go-jose/go-jose/v4@v4.1.6
+      --replace github.com/go-jose/go-jose/v4=github.com/go-jose/go-jose/v4@v4.1.6 \
+      --replace go.opentelemetry.io/otel=go.opentelemetry.io/otel@v1.47.0
```

Any other changed line keeps the file code. That covers a `--replace` onto
another module, a `--with` line that adds a Caddy plugin, text after a
version and a `RUN` line.

A parser directive is a comment at the head of a Dockerfile, such as
`# syntax=`, that tells Docker how to read the rest of the file. Docker reads
directives only until the first other line, so adding or removing a comment
there can turn a directive into a plain comment or the reverse. A hunk, one
block of changed lines in the patch, that starts at or before line 1 of the
old file or the new one therefore keeps the file code. A comment shaped like
a directive, `#` then a word and `=`, keeps the file code wherever it sits,
since the patch does not show whether only directives sit above it.

A path whose name only starts with `Dockerfile`, such as a `Dockerfile.tmpl`
template, is code, as every path the table does not name is.

The check fails in three cases. The first commit to change a test or code
changes code alone. One commit changes a test and code together. Code changes
while no commit changes a test. A change of Markdown or pins alone has no
test commit and passes. A file moved with no edit counts as neither a test
nor code, since it changes no behaviour and no assertion.

The second rule takes every key the title and the commits name, delivering or
referencing, as `pr-keys` reads them. The title and at least one commit must
each name one, except where a placed release described below needs only the
title's. The command then asks the board for each key's status in one
`GET /v1/issues?keys=...&fields=status` request, and passes only a key that is
`In Progress` or `Pull Request`. A key the board does not hold fails, and so
does one in any other status, such as `Backlog`, `Ready`, `Done` or
`Removed`, by name and status. A run with no
`TRACKER_BASE_URL` fails too, because no board can then say the key is
claimed.

Two GitHub Apps open pull requests with no board issue behind them:
`dependabot[bot]`, which bumps dependencies, and `mitstack-ci[bot]`, which
moves the workspace's platform submodule pin. They are listed by login in
`keylessApps` in `cmd/pr-delivery/run.go`, the one place the list lives. The
workflow passes the author's login from the event as `PR_AUTHOR`, or the
command takes it as `--author`. For a listed login, the command judges
neither the keys nor their status and asks the board nothing, while it still
judges the commit order. Every other author is judged in full, another App
included, except for the placed releases described below. GitHub gives a login
ending in `[bot]` only to an App, so a person cannot open a pull request under
a listed login. Adding an App to the list takes a change to that file, and no
label, trailer or variable extends it.

A third App, `mitstack-platform[bot]`, stands in `releaseApps` in the same
file. Some of its pull requests place a release, which means that they only
copy the finished files another repository released, such as a new version of
the design system, into one folder of this one. Such a pull request needs no
test-first order, and it still names a claimed issue in its title. Its commit
may go without a key, because the App writes that commit before the issue
exists. A key the commit does name is judged like any other. Every other pull
request the App opens is judged in full.

A pull request by `dependabot[bot]` or `mitstack-ci[bot]` that places a release
is spared the commit order as well. To tell a placed release, the command takes
every path that changes between the merge base and the head, counting a rename
at both ends. It then looks for the deepest folder below the repository's root
that holds them all and whose root holds exactly one `*.lock` file listing
digests. Each line of that lock, other than a `#` comment, holds a sha256 in
hex, two spaces, and a path inside the folder. The command reads every file
under the folder from the head commit and hashes it itself, so nothing from the
pull request runs. It counts the pull request as a placed release only when the
lock lists every file but itself with its digest, names no file the folder
lacks and no path leading out of it, and every file in the folder is a plain
file, never an executable, a link or a submodule. When any of these fails, it
prints why and judges the pull request in full. When git
cannot read the folder at all, the run fails. A person's pull request is never
spared this way, since a person can rewrite a lock to match a hand edit.

The pipeline of the repository that receives a release files the issue for it,
so it first asks whether a pull request is such a release. With
`--placed-release` the command judges no order and no key. It exits 0 only for
a placed release by an App in `releaseApps`, and 1 for every other pull
request:

```sh
PR_AUTHOR="mitstack-platform[bot]" \
  go run ./cmd/pr-delivery --repo . --base origin/main --head HEAD --placed-release
```

Run it on a branch before you open its pull request, with the board address
and token from your environment. `origin/main` stands for the base the pull
request will target:

```sh
TRACKER_BASE_URL=https://plain.apps.mitstack.dev TRACKER_API_TOKEN=... \
PR_TITLE="MIT-123: fix the thing" \
  go run ./cmd/pr-delivery --repo . --base origin/main --head HEAD
```

A failing run prints one line per failure, such as
`pr-delivery: MIT-123 is Done on the board, and a pull request may name only an issue that is In Progress or Pull Request`,
and exits 1. A missing `--base` or `--head` exits 2.

## How board-delivery records a push

`board-delivery` reads the commits of one range and posts the delivering keys
they hold to the board once. The range runs from the local `board-synced` git
tag, the last commit whose keys reached the board, to the pushed commit. When
that tag is missing, the range starts at the push event's `before` sha, and
when neither is usable it is the pushed commit alone.

Only after the board accepts the write does the command move `board-synced` to
the pushed commit and push the tag to `origin`, so the next run starts where
this one ended. A push that delivers no key records nothing and succeeds. A
push with keys and no `TRACKER_BASE_URL` fails, because a delivery that
silently skipped the board would look the same as one that reached it. The
token in `TRACKER_API_TOKEN` is sent as a bearer token, and any board answer
the command prints has that token redacted.

The runbook `docs/kit-delivery-recorder-credential.md` in
mitstack-eu/mitstack-workspace, a repository private to mitstack, says where
those two values come from and how the token is rotated.

## How a repository's layer is named

Every mitstack repository belongs to one layer, and a board issue and its
pull request change files of one layer only. The five layers are `core`,
`kit`, `block`, `capability` and `internal`. The `layer` entry of
`docs/glossary.md` in mitstack-eu/mitstack-workspace defines each one, and
this page restates none of it. The `layer` package is the one place that says
which layer a repository takes, and `repo-layer` prints that answer for a
script, such as `scripts/change-layer.sh` in mitstack-eu/mitstack-workspace.
That script calls the command, and no job in this repository's CI runs it.

`layer.Of` in `layer/layer.go` answers once per repository, in this order:

1. A `mitstack-eu` repository named in the `repositories` table, a variable
   in `layer/layer.go`, takes the layer its row gives. The table holds
   mitstack's own core, kits and internal tooling.
2. A `mitstack-eu` repository whose name starts `scratch-`, and which no row
   names, takes `internal` from the table's scratch rule, held in
   `scratchPrefix`. mitstack names each scratch proof app it creates for
   itself, and that app's `-ci` and `-cd` repositories, this way, so none
   needs a row of its own and none leaves one behind once the app is deleted.
   When its manifest says `type: block` or `type: capability`, it takes that
   layer instead, because a builder tests a block from a scratch repository
   before it is published.
3. Any other repository takes `block` or `capability` from the first
   unindented `type:` line of its root `manifest.yaml`. An indented `type:`
   deeper in the file belongs to a nested field and does not count.
4. Every other repository is unplaced, and the answer names it and the
   reason.

For a repository a row names, the manifest is read only to catch a conflict.
One whose manifest says `type: block` or `type: capability` is unplaced,
because one repository cannot hold two layers.

The command prints one line, which starts with the layer and a colon:

```sh
go run ./cmd/repo-layer --repository mitstack-eu/block-kit
# kit: mitstack-eu/block-kit is listed as kit in plain-delivery's layer table

go run ./cmd/repo-layer --repository mitstack-eu/scratch-6396-health
# internal: mitstack-eu/scratch-6396-health has a name starting scratch-, which plain-delivery's layer table places as internal

go run ./cmd/repo-layer --repository mitstack-eu/hcloud-docker-host --manifest ../hcloud-docker-host/manifest.yaml
# capability: mitstack-eu/hcloud-docker-host's manifest.yaml says type: capability
```

An unplaced repository prints a line starting `unplaced:` and exits 1, and so
does a `--manifest` file the command cannot read. A missing `--repository`,
or one not written as `owner/name`, exits 2. The command opens no network
connection, so the caller passes the manifest it read, from a checkout or
from GitHub at a fixed commit.

## How a repository runs the commands

A repository pins a release tag of this module, so the commands it runs
change only when it edits that pin. board-automation and plain-block install
`board-delivery` in their `record delivery` job:

```sh
go install github.com/mitstack-eu/plain-delivery/cmd/board-delivery@v0.1.0
```

talos-cluster-kit runs `pr-keys` and `board-delivery` with `go run` at the
same pin:

```sh
go run github.com/mitstack-eu/plain-delivery/cmd/pr-keys@v0.1.0 --repo . --base "$BASE_SHA" --head "$HEAD_SHA"
go run github.com/mitstack-eu/plain-delivery/cmd/board-delivery@v0.1.0 --repo . --before "$BEFORE_SHA" --after "$GITHUB_SHA"
```

`pr-delivery` is built to run with `go run` at a release tag from block-kit's
own `ci.yml`, block-kit's reusable `publish-block.yml` for every block that
calls it, the platform pipeline and the workspace pipeline. Each passes
`TRACKER_BASE_URL` and `TRACKER_API_TOKEN` through the environment, as
`record delivery` does. `publish-block.yml` runs it only when the calling
repository's organisation or repository defines the `TRACKER_BASE_URL`
variable, so a builder's block in an organisation with no board runs the
checks it ran before.

This repository's own CI runs the commands from its checkout, as
`go run ./cmd/pr-keys` and `go run ./cmd/board-delivery`, so a change here is
gated and recorded by the code it changes.

The `go` job builds, vets, lints, tests and scans the module through
block-kit's Go template, `ci-go.yml`, named by the full commit of a block-kit
release with the tag beside it as a comment. The `security` job passes only
when every job of that template passed, and `main` requires it, so a known
vulnerable module or a committed key stops the pull request that brings it.

## How a release is cut

A release is a `vX.Y.Z` tag on a commit of `main`, cut by hand with
`git tag` and `git push origin <tag>`. A fix takes the next patch version. A
change that breaks how a repository calls a command takes the next minor
version while the module is below v1, as block-kit does. Each repository above
then moves its pin by editing its own `.github/workflows/ci.yml`.

## Testing

```sh
go vet ./... && go test ./...
```

The module's one dependency is block-kit's `safe` package, which redacts the
token from a board answer and keeps it on one line. `go.mod` pins block-kit to
one commit, so a bump is an edit there. `ci_test.go` reads
`.github/workflows/ci.yml` and fails when a job stops running these commands
the way the sections above describe.
