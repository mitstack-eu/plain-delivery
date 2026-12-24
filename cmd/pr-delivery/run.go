// Command pr-delivery, part of mitstack's own tooling, fails a pull request whose code lands before its tests or whose board keys are not claimed issues.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/mitstack-eu/block-kit/safe"
)

// keylessApps are the logins of the GitHub Apps whose pull requests no board issue stands behind; GitHub gives a "[bot]" login only to an App, so no person can take one.
var keylessApps = []string{
	"dependabot[bot]",  // Dependabot's dependency bumps
	"mitstack-ci[bot]", // the workspace's platform pin bump
}

// releaseApps are the logins of the GitHub Apps whose placed releases go without the test-first order and still need a claimed key in the title.
var releaseApps = []string{"mitstack-platform[bot]"}

// Run judges the commits in merge-base(--base, --head)..--head and --title, or with --placed-release only whether they place a release that needs a key, writing every message to stdout and returning 2 on a bad flag, 1 on a failed check and 0 on a pass.
func Run(args []string, stdout io.Writer) int {
	fs := flag.NewFlagSet("pr-delivery", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	repo := fs.String("repo", ".", "the git repository to read commits from")
	base := fs.String("base", "", "the pull request's base sha")
	head := fs.String("head", "", "the pull request's head sha")
	title := fs.String("title", "", "the pull request's title (default: the PR_TITLE environment variable)")
	author := fs.String("author", "", "the pull request author's GitHub login (default: the PR_AUTHOR environment variable)")
	askPlaced := fs.Bool("placed-release", false, "judge nothing, and pass only a release placed by an App whose releases need a board key")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(stdout, err)
		return 2
	}
	for _, f := range [][2]string{{"--base", *base}, {"--head", *head}} {
		if f[1] == "" {
			fmt.Fprintf(stdout, "pr-delivery: %s is required\n", f[0])
			return 2
		}
	}
	*title = valueOrEnv(*title, "PR_TITLE")
	*author = valueOrEnv(*author, "PR_AUTHOR")

	commits, err := readCommits(*repo, *base, *head)
	if err != nil {
		fmt.Fprintf(stdout, "pr-delivery: reading the commits from %s to %s: %v\n", *base, *head, err)
		return 1
	}
	keyless := slices.Contains(keylessApps, *author)
	keyedRelease := false
	// Only an App's placement skips the commit order, since a person could rewrite a lock to match a hand edit.
	if keyless || slices.Contains(releaseApps, *author) {
		placed, err := findPlacement(*repo, *base, *head)
		if err != nil {
			fmt.Fprintf(stdout, "pr-delivery: reading the release lock at %s: %v\n", *head, err)
			return 1
		}
		if placed != nil && len(placed.Problems) == 0 {
			spared := "no test-first order"
			if keyless {
				spared += " and no board key"
			}
			fmt.Fprintf(stdout, "pr-delivery: every change lies in %s, and its release lock %s matches all %d of its files, so this placed release needs %s\n", placed.Folder, placed.Lock, placed.Files, spared)
			if keyless && !*askPlaced {
				return 0
			}
			keyedRelease = !keyless
		}
		if placed != nil {
			for _, p := range placed.Problems {
				fmt.Fprintf(stdout, "pr-delivery: %s is not a placed release: %s\n", placed.Folder, p)
			}
		}
	}
	if *askPlaced {
		if keyedRelease {
			return 0
		}
		fmt.Fprintln(stdout, "pr-delivery: this pull request places no release that needs a board key")
		return 1
	}

	var failures []string
	fix := "name a claimed issue in the title as \"MIT-###:\" or \"(refs MIT-###)\""
	if !keyedRelease {
		failures = judgeOrder(commits)
		fix = "commit the failing tests first and the code that passes them after, each alone, and name a claimed issue in the title and a commit as \"MIT-###:\" or \"(refs MIT-###)\""
	}
	token := os.Getenv("TRACKER_API_TOKEN")
	if keyless {
		fmt.Fprintf(stdout, "pr-delivery: %s is a GitHub App on the keyless list, so the board is not asked about its keys\n", *author)
	} else {
		failures = append(failures, judgeKeys(*title, commits, !keyedRelease, boardStatuses(os.Getenv("TRACKER_BASE_URL"), token))...)
	}
	for _, f := range failures {
		fmt.Fprintln(stdout, "pr-delivery: "+safe.LogSafe(f, token))
	}
	switch {
	case len(failures) > 0:
		fmt.Fprintln(stdout, "pr-delivery: "+fix)
		return 1
	case keyedRelease:
		fmt.Fprintln(stdout, "pr-delivery: every board key is claimed")
	case keyless:
		fmt.Fprintf(stdout, "pr-delivery: %d commit(s) judged: the tests came first, and the board was not asked about the keys of a GitHub App on the keyless list\n", len(commits))
	default:
		fmt.Fprintf(stdout, "pr-delivery: %d commit(s) judged: the tests came first and every key is claimed\n", len(commits))
	}
	return 0
}

func valueOrEnv(value, env string) string {
	if value != "" {
		return value
	}
	return os.Getenv(env)
}
