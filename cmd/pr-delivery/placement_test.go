package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A pull request that a listed App opens and that only places a release, every file matching the lock at the folder's root, needs no test-first order, and the platform App's needs a claimed key in its title.

const (
	kitFolder    = "vendor/kit"
	kitLock      = "vendor/kit/kit.lock"
	take         = "Take kit v0.1.0"
	ordinary     = "pr-delivery: the code this pull request changes has no test, since no commit changes a test file"
	notPlaced    = "pr-delivery: vendor/kit is not a placed release: "
	noneNeedsKey = "pr-delivery: this pull request places no release that needs a board key"
	unclaimed    = "pr-delivery: MIT-13 is Ready on the board, and a pull request may name only an issue that is In Progress or Pull Request"
)

// lockFor writes a release lock for files, keyed by their path inside the folder, the way a release job writes one.
func lockFor(files map[string]string) string {
	var lines []string
	for p, text := range files {
		sum := sha256.Sum256([]byte(text))
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+p)
	}
	slices.Sort(lines)
	return "# Written by the release job.\n" + strings.Join(lines, "\n") + "\n"
}

// placeStep is the commit that puts files and lock in the kit folder.
func placeStep(files map[string]string, lock string) step {
	s := step{paths: []string{kitLock}, content: map[string]string{kitLock: lock}, subject: take}
	for p, text := range files {
		s = s.plus(kitFolder+"/"+p, text)
	}
	return s
}

func (s step) plus(p, text string) step {
	s.paths = append(slices.Clone(s.paths), p)
	content := map[string]string{p: text}
	for k, v := range s.content {
		content[k] = v
	}
	s.content = content
	return s
}

func (s step) seeded() step { s.seed = true; return s }

// commitOn commits the index in dir, or the file at path first when text is set, and returns the new head.
func commitOn(t *testing.T, dir, path, text string) string {
	t.Helper()
	if text != "" {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, dir, "add", path)
	}
	runGit(t, dir, "commit", "-q", "-m", take)
	return runGit(t, dir, "rev-parse", "HEAD")
}

func TestRun_ReleasePlacement(t *testing.T) {
	release := map[string]string{"package.json": "{\"version\":\"0.1.0\"}\n", "dist/index.js": "export const a = 1;\n", "dist/kit.css": ".a{}\n"}
	newer := map[string]string{"package.json": "{\"version\":\"0.2.0\"}\n", "dist/index.js": "export const a = 2;\n"}
	edited := map[string]string{"package.json": release["package.json"], "dist/index.js": "export const a = 1; // by hand\n", "dist/kit.css": release["dist/kit.css"]}
	short := map[string]string{"package.json": release["package.json"], "dist/index.js": release["dist/index.js"]}
	noIndex := map[string]string{"package.json": release["package.json"], "dist/kit.css": release["dist/kit.css"]}
	extra := map[string]string{"package.json": release["package.json"], "dist/index.js": release["dist/index.js"], "dist/kit.css": release["dist/kit.css"], "dist/extra.js": "x\n"}
	locked, zeros := placeStep(release, lockFor(release)), strings.Repeat("0", 64)
	passes := "pr-delivery: every change lies in vendor/kit, and its release lock vendor/kit/kit.lock matches all 3 of its files, so this placed release needs no test-first order and no board key"

	cases := []struct {
		name, author, title string
		ask                 bool
		steps               []step
		link                bool
		mode, merge         string
		wantCode            int
		want                string
	}{
		{name: "an App's first placement of a locked release passes and asks the board nothing", author: pinBumpApp, steps: []step{locked}, want: passes},
		{name: "an App's newer release that rewrites and deletes files in the folder passes", author: pinBumpApp,
			steps: []step{locked.seeded(), func() step {
				s := placeStep(newer, lockFor(newer))
				s.remove = []string{kitFolder + "/dist/kit.css"}
				return s
			}()},
			want: "pr-delivery: every change lies in vendor/kit, and its release lock vendor/kit/kit.lock matches all 2 of its files, so this placed release needs no test-first order and no board key"},
		{name: "a change below the folder's root is found by walking up to the lock", author: pinBumpApp,
			steps: []step{placeStep(short, lockFor(release)).seeded(), {paths: []string{kitFolder + "/dist/kit.css"}, content: map[string]string{kitFolder + "/dist/kit.css": release["dist/kit.css"]}, subject: take}}, want: passes},
		{name: "a person's placement is judged like any change, since a person can rewrite the lock", author: "octocat", steps: []step{locked}, wantCode: 1, want: ordinary},
		{name: "a file edited by hand after the lock was written is no placement", author: pinBumpApp, steps: []step{placeStep(edited, lockFor(release))},
			wantCode: 1, want: notPlaced + "vendor/kit/dist/index.js differs from its digest in vendor/kit/kit.lock"},
		{name: "a file the lock does not list is no placement", author: pinBumpApp, steps: []step{placeStep(extra, lockFor(release))},
			wantCode: 1, want: notPlaced + "vendor/kit/dist/extra.js is not in vendor/kit/kit.lock"},
		{name: "a file the lock lists but the folder lacks is no placement", author: pinBumpApp, steps: []step{placeStep(short, lockFor(release))},
			wantCode: 1, want: notPlaced + "vendor/kit/dist/kit.css is in vendor/kit/kit.lock but not in the folder"},
		{name: "a lock that lists itself is no placement", author: pinBumpApp, steps: []step{placeStep(release, lockFor(release)+zeros+"  kit.lock\n")},
			wantCode: 1, want: notPlaced + "vendor/kit/kit.lock is in vendor/kit/kit.lock but not in the folder"},
		{name: "a lock entry that leads out of the folder is no placement", author: pinBumpApp, steps: []step{placeStep(release, lockFor(release)+zeros+"  ../../go.mod\n")},
			wantCode: 1, want: notPlaced + "../../go.mod in vendor/kit/kit.lock leads out of the folder"},
		{name: "a link inside the folder is no placement", author: pinBumpApp, steps: []step{locked}, link: true,
			wantCode: 1, want: notPlaced + "vendor/kit/dist/link.js is a link or submodule, which no release holds"},
		{name: "a submodule inside the folder is no placement", author: pinBumpApp, steps: []step{locked, {paths: []string{kitFolder + "/dist/sub"}, gitlink: true, subject: take}},
			wantCode: 1, want: notPlaced + "vendor/kit/dist/sub is a link or submodule, which no release holds"},
		{name: "an executable file in the folder is no placement, since the lock vouches only for content", author: pinBumpApp, steps: []step{locked}, mode: kitFolder + "/dist/index.js",
			wantCode: 1, want: notPlaced + "vendor/kit/dist/index.js has mode 100755, and a release holds only plain files"},
		{name: "a change outside the folder makes the whole pull request an ordinary change", author: pinBumpApp, steps: []step{locked.plus("cmd/tool/main.go", "package main\n")}, wantCode: 1, want: ordinary},
		{name: "a path outside the folder that starts with a space is a change outside the folder", author: pinBumpApp,
			steps: []step{locked.seeded(), {paths: []string{" " + kitFolder + "/payload.js"}, content: map[string]string{" " + kitFolder + "/payload.js": "x\n"}, subject: take}}, wantCode: 1, want: ordinary},
		{name: "a file moved into the folder from outside it is a change outside the folder", author: pinBumpApp,
			steps: []step{placeStep(noIndex, lockFor(release)).plus("cmd/tool/index.js", release["dist/index.js"]).seeded(),
				{rename: [2]string{"cmd/tool/index.js", kitFolder + "/dist/index.js"}, paths: []string{kitLock}, content: map[string]string{kitLock: "# Rewritten.\n" + lockFor(release)}, subject: take}},
			wantCode: 1, want: ordinary},
		{name: "a merge commit that brings in a change outside the folder makes the pull request an ordinary change", author: pinBumpApp, steps: []step{locked}, merge: "cmd/tool/main.go", wantCode: 1, want: ordinary},
		{name: "a folder whose only lock is not a list of digests is no release", author: pinBumpApp,
			steps: []step{{paths: []string{kitFolder + "/yarn.lock", kitFolder + "/index.js"}, content: map[string]string{kitFolder + "/yarn.lock": "left-pad@1.0.0:\n  version \"1.0.0\"\n"}, subject: take}}, wantCode: 1, want: ordinary},
		{name: "a folder holding two locks is no release", author: pinBumpApp, steps: []step{locked.plus(kitFolder+"/other.lock", lockFor(release))}, wantCode: 1, want: ordinary},
		{name: "the platform App's placement whose title alone names a claimed issue passes", author: platformApp, title: "MIT-12: " + take, steps: []step{locked}, want: "pr-delivery: every board key is claimed"},
		{name: "the platform App's placement whose title names no key fails", author: platformApp, steps: []step{locked}, wantCode: 1, want: "pr-delivery: the title names no board key"},
		{name: "the platform App's placement whose title names an unclaimed issue fails", author: platformApp, title: "MIT-13: " + take, steps: []step{locked}, wantCode: 1, want: unclaimed},
		{name: "the platform App's placement whose commit names an unclaimed issue fails", author: platformApp, title: "MIT-12: " + take,
			steps: []step{func() step { s := locked; s.subject = "MIT-13: " + take; return s }()}, wantCode: 1, want: unclaimed},
		{name: "asked for a placed release only, the platform App's placement passes before its title names a key", author: platformApp, ask: true, steps: []step{locked},
			want: strings.TrimSuffix(passes, " and no board key")},
		{name: "asked for a placed release only, the platform App's edited placement fails", author: platformApp, ask: true, steps: []step{placeStep(edited, lockFor(release))}, wantCode: 1, want: noneNeedsKey},
		{name: "asked for a placed release only, the placement of an App that needs no key fails", author: pinBumpApp, ask: true, steps: []step{locked}, wantCode: 1, want: noneNeedsKey},
		{name: "the platform App's placement that does not match its lock is judged in full", author: platformApp, steps: []step{placeStep(edited, lockFor(release))},
			wantCode: 1, want: notPlaced + "vendor/kit/dist/index.js differs from its digest in vendor/kit/kit.lock"},
		{name: "the platform App's placement that also edits a file outside the folder is judged in full", author: platformApp, steps: []step{locked.plus("cmd/tool/main.go", "package main\n")}, wantCode: 1, want: ordinary},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, base, shas := newRange(t, tc.steps)
			head := shas[len(shas)-1]
			switch {
			case tc.link:
				file := filepath.Join(t.TempDir(), "target")
				if err := os.WriteFile(file, []byte("index.js"), 0o644); err != nil {
					t.Fatal(err)
				}
				blob := runGit(t, dir, "hash-object", "-w", file)
				runGit(t, dir, "update-index", "--add", "--cacheinfo", "120000,"+blob+","+kitFolder+"/dist/link.js")
				head = commitOn(t, dir, "", "")
			case tc.mode != "":
				runGit(t, dir, "update-index", "--chmod=+x", tc.mode)
				head = commitOn(t, dir, "", "")
			case tc.merge != "":
				branch := runGit(t, dir, "rev-parse", "--abbrev-ref", "HEAD")
				runGit(t, dir, "switch", "-q", "-c", "side", base)
				commitOn(t, dir, tc.merge, "package main\n")
				runGit(t, dir, "switch", "-q", branch)
				runGit(t, dir, "merge", "-q", "--no-ff", "-m", take, "side")
				head = runGit(t, dir, "rev-parse", "HEAD")
			}
			url, asked := fakeBoard(t, map[string]string{"MIT-12": "In Progress", "MIT-13": "Ready"})
			t.Setenv("TRACKER_BASE_URL", url)
			t.Setenv("TRACKER_API_TOKEN", boardToken)
			t.Setenv("PR_AUTHOR", tc.author)
			t.Setenv("PR_TITLE", take)
			args := []string{"--repo", dir, "--base", base, "--head", head, "--title", tc.title}
			if tc.ask {
				args = append(args, "--placed-release")
			}
			var buf bytes.Buffer

			code := Run(args, &buf)

			out := buf.String()
			if !slices.Contains(strings.Split(strings.TrimSpace(out), "\n"), tc.want) {
				t.Errorf("output lacks the line %q\noutput:\n%s", tc.want, out)
			}
			if code != tc.wantCode {
				t.Errorf("Run = %d; want %d\noutput:\n%s", code, tc.wantCode, out)
			}
			noRelease := tc.want == ordinary || strings.HasPrefix(tc.want, notPlaced)
			if noRelease != strings.Contains(out, ordinary) {
				t.Errorf("only a pull request that places no release is held to the test-first order\noutput:\n%s", out)
			}
			if (tc.author == pinBumpApp || tc.ask) && *asked != 0 {
				t.Errorf("a run that needs no key asked the board %d time(s); want none", *asked)
			}
			if noKey := "pr-delivery: the title names no board key\n"; tc.author == platformApp && noRelease && !strings.Contains(out, noKey) {
				t.Errorf("output lacks %q, so a pull request that places no release went without a key\noutput:\n%s", noKey, out)
			}
		})
	}
}
