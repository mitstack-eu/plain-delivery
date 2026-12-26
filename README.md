# plain-delivery

These commands tie a repository's pull requests to its board, the work tracker where every
piece of work is an issue with a key such as `MIT-123`. mitstack, a platform that builds and
runs apps, made them for its own repositories; after you sign in,
[its first tutorial](https://api.mitstack.dev/docs/tutorials/sign-up-and-get-started) shows
what it does. This page is for the owner of a repository that runs them.

Two commands judge a pull request, and a third records what a push to `main` delivered. The
picture was read from `cmd/` and `.github/workflows/ci.yml`.

```mermaid
flowchart TD
    author([Author of a change])
    repo("Your repository<br/>and its CI")
    keys{{pr-keys}}
    delivery{{pr-delivery}}
    record{{board-delivery}}
    board[Board]
    author -- "opens a pull request in" --> repo
    author -- "claims an issue on" --> board
    repo -- "runs on a<br/>pull request" --> keys
    repo -- "runs on a<br/>pull request" --> delivery
    repo <-- "runs it on a push to main,<br/>and it moves the tag<br/>board-synced there" --> record
    delivery -- "reads each issue's<br/>status from" --> board
    record -- "records the<br/>delivered keys on" --> board
```

## How a key counts

| Form | Where it stands | What it does |
|---|---|---|
| Delivering | At the start and closed by a colon, as in `MIT-123: fix it` or `MIT-123, MIT-124: fix both`, or on its own `Jira:` line in the commit's body | Moves the issue to Done once the change reaches `main` |
| Reference | At the end, as in `fix it (refs MIT-123)`, or on a `Jira-refs:` line in the body | Names the issue and leaves its status alone |

Use a reference when the issue also needs a release somewhere else. A key anywhere else is
plain text and counts as neither. Every key starts with `MIT-`, and the commands read no other
prefix.

## What a pull request meets

| Command | Refuses | What to do |
|---|---|---|
| `pr-keys` | A pull request without a key in at least one commit and in its title | Name the issue in both. A squash puts only the title on `main`, and a merge or a rebase only the commits |
| `pr-delivery` | Code committed before its tests, a commit that changes both, or code with no test at all | Commit the failing tests first and the code after, each alone |
| `pr-delivery` | A title without a key, or no commit with one | Name the issue in both |
| `pr-delivery` | A key that the board does not hold, or whose issue is not `In Progress` or `Pull Request` | Claim the issue first, or name one that is claimed |
| `pr-delivery` | A run without `TRACKER_BASE_URL`, or a board that does not answer | Set the variable, or run it again |

Every command exits 0 on a pass, 1 on a refusal and 2 on a missing or wrong flag.

### How the delivery check judges a pull request

`pr-delivery` reads the commits from the merge base to the head, oldest first and without
merge commits. It sorts each changed file as test, code or other, such as Markdown. A change
of other files alone needs no test. [Sorting files and placed releases](docs/delivery-check.md)
says which file is which, and which GitHub Apps are spared a rule.

Try it on your branch before you open the pull request:

```sh
TRACKER_BASE_URL=https://board.example.com TRACKER_API_TOKEN=... \
PR_TITLE="MIT-123: fix the thing" \
  go run github.com/mitstack-eu/plain-delivery/cmd/pr-delivery@<tag> \
  --repo . --base origin/main --head HEAD
```

## Use it in your CI

Pin [a release tag](https://github.com/mitstack-eu/plain-delivery/tags), so the commands
change only when you edit it. The title comes from `--title` or `PR_TITLE`, and the author
from `--author` or `PR_AUTHOR`:

```sh
go run github.com/mitstack-eu/plain-delivery/cmd/pr-keys@<tag> --repo . --base "$BASE_SHA" --head "$HEAD_SHA"
go run github.com/mitstack-eu/plain-delivery/cmd/pr-delivery@<tag> --repo . --base "$BASE_SHA" --head "$HEAD_SHA"
go run github.com/mitstack-eu/plain-delivery/cmd/board-delivery@<tag> --repo . --before "$BEFORE_SHA" --after "$GITHUB_SHA"
```

A job that judges a pull request checks out with `fetch-depth: 0`, since it reads the commits
between the two shas. Pass the title, the author's login and the shas through `env:`, because
a title is text that its author controls. `pr-delivery` also needs `TRACKER_BASE_URL` and
`TRACKER_API_TOKEN`. Then make the jobs required checks on `main`, or a refusal stops no merge.

A block that calls block-kit's `publish-block.yml` gets `pr-delivery` from it, once its
repository or organisation defines the variable `TRACKER_BASE_URL` and the call passes the
secret `TRACKER_API_TOKEN`.

## What the delivery record needs

`board-delivery` marks the last commit whose keys reached the board with the git tag
`board-synced`. It moves that tag only after the board has accepted the keys:

```mermaid
%%{init: {"themeVariables": {"fontSize": "14px"}}}%%
sequenceDiagram
    participant Record as board-delivery
    participant Repo as Your repository
    participant Board
    Record->>Repo: Reads the commits since board-synced
    Record->>Board: Posts their delivering keys, once
    alt The board refuses, or is silent for 30 seconds
        Board-->>Record: Error
        Note over Record: Fails, and the tag stays
    else The board accepts them
        Board-->>Record: Accepted
        Record->>Repo: Moves board-synced and pushes it
    end
```

Give its job these things, as `record delivery` in this repository's
[ci.yml](.github/workflows/ci.yml) does:

- Run it only on `main`, after your checks passed.
- Check out with `fetch-depth: 0`, since it reads the history and the tag.
- Grant `contents: write` and a credential for git, since it pushes the tag to `--remote`,
  which is `origin` by default.
- Use one concurrency group with `cancel-in-progress: false`, or two pushes race for the tag.
- Pass the variable `TRACKER_BASE_URL` and the secret `TRACKER_API_TOKEN`.

| What happens | Result |
|---|---|
| The tag is missing | It starts at `--before`, or records the pushed commit alone if that is unusable |
| The push delivers no key | It records nothing and passes |
| There are keys and no `TRACKER_BASE_URL` | It fails, so a skipped board never looks like a record |
| The board refused the keys, or the tag's push failed | It fails. The next run reads the same commits again, so nothing is lost |

## Which layer a repository belongs to

A layer is the part of mitstack that owns a repository's changes: `core`, `kit`, `block`,
`capability` or `internal`. `repo-layer` prints it with the reason, and opens no network
connection:

```sh
go run github.com/mitstack-eu/plain-delivery/cmd/repo-layer@<tag> --repository mitstack-eu/block-kit
go run github.com/mitstack-eu/plain-delivery/cmd/repo-layer@<tag> --repository you/your-block --manifest manifest.yaml
```

It takes the first answer that fits:

1. The row of a `mitstack-eu` repository in the table of `layer/layer.go`.
2. `internal` for a `mitstack-eu` repository whose name starts with `scratch-`, unless its
   manifest says `type: block` or `type: capability`.
3. The unindented `type:` of the manifest, when it is `block` or `capability`.

Otherwise it prints `unplaced:` with the reason and exits 1. It does the same when a manifest
says `block` or `capability` for a repository that has a row. A manifest it cannot read also
exits 1, and the message names the file.

## Change this repository

Run `go vet ./... && go test ./...` first. `ci_test.go` fails when a job of `ci.yml` no
longer runs the commands as this page describes. This repository's CI runs `pr-keys` and
`board-delivery` from its own checkout, and `main` requires the job `security`, which passes
only when the build, the tests and the scans did.

A release is a `vX.Y.Z` tag on a commit of `main`, made by hand with `git tag` and
`git push origin <tag>`. A fix takes the next patch version. Below v1, a change that breaks
how a command is called takes the next minor version. Each repository then moves its own pin.
