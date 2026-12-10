package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/mitstack-eu/plain-delivery/internal/gitcmd"
)

// lockEntry is one line of a release lock: a file's sha256 and its path inside the folder.
var lockEntry = regexp.MustCompile(`^([0-9a-f]{64}) {2}(.+)$`)

// The tree modes of a plain file, the only kind a release holds, and of a symbolic link.
const (
	plainMode = "100644"
	linkMode  = "120000"
)

var gitBytes = gitcmd.Bytes

// gitList runs a git command whose -z output names paths, keeping every byte, since a trimmed path could name another folder; pathspecs are read literally.
func gitList(repo string, args ...string) (string, error) {
	out, err := gitBytes(repo, append([]string{"--literal-pathspecs"}, args...)...)
	return string(out), err
}

// placement is a folder every change of a pull request lies under, whose root holds one release lock, and what keeps the folder from matching that lock at the head.
type placement struct {
	Folder, Lock string
	Files        int
	Problems     []string
}

// findPlacement returns the deepest folder holding every path merge-base(base, head)..head changes whose root holds exactly one *.lock file written as a list of digests, or nil when there is none; the folder is never the repository's root.
func findPlacement(repo, base, head string) (*placement, error) {
	mergeBase, err := gitOutput(repo, "merge-base", base, head)
	if err != nil {
		return nil, err
	}
	// The whole range's difference rather than each commit's, so a merge commit counts and a rename names the folder it leaves.
	diff, err := gitList(repo, "diff", "--no-renames", "--ignore-submodules=none", "--name-only", "-z", mergeBase, head)
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, p := range strings.Split(diff, "\x00") {
		if p != "" {
			changed = append(changed, p)
		}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	for dir := commonDir(changed); dir != "."; dir = path.Dir(dir) {
		lock, entries, err := lockAt(repo, head, dir)
		if err != nil {
			return nil, err
		}
		if lock != "" {
			return checkPlacement(repo, head, dir, lock, entries)
		}
	}
	return nil, nil
}

// commonDir is the deepest directory holding every path, or "." when they share none.
func commonDir(paths []string) string {
	dir := path.Dir(paths[0])
	for _, p := range paths[1:] {
		for dir != "." && !strings.HasPrefix(p, dir+"/") {
			dir = path.Dir(dir)
		}
	}
	return dir
}

// lockAt returns dir's one *.lock file at the head and its entries, or "" when dir holds none, several, or one that is not a list of digests.
func lockAt(repo, head, dir string) (lock string, entries [][2]string, err error) {
	listing, err := gitList(repo, "ls-tree", "-z", head, "--", dir+"/")
	if err != nil {
		return "", nil, err
	}
	var locks []treeEntry
	for _, e := range treeEntries(listing) {
		if strings.HasSuffix(e.path, ".lock") {
			locks = append(locks, e)
		}
	}
	if len(locks) != 1 || locks[0].mode != plainMode {
		return "", nil, nil
	}
	text, err := gitBytes(repo, "cat-file", "blob", locks[0].object)
	if err != nil {
		return "", nil, err
	}
	for _, line := range strings.Split(string(text), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := lockEntry.FindStringSubmatch(line)
		if m == nil {
			return "", nil, nil
		}
		entries = append(entries, [2]string{m[1], m[2]})
	}
	if len(entries) == 0 {
		return "", nil, nil
	}
	return locks[0].path, entries, nil
}

// checkPlacement compares every file under dir at the head with the lock's entries, as the release's own check does in the app.
func checkPlacement(repo, head, dir, lock string, entries [][2]string) (*placement, error) {
	listing, err := gitList(repo, "ls-tree", "-r", "-z", head, "--", dir+"/")
	if err != nil {
		return nil, err
	}
	p := &placement{Folder: dir, Lock: lock}
	blobs := map[string]string{}
	for _, e := range treeEntries(listing) {
		switch {
		case e.path == lock:
		case e.mode == linkMode || e.mode == gitlinkMode:
			p.Problems = append(p.Problems, e.path+" is a link or submodule, which no release holds")
		case e.mode != plainMode:
			p.Problems = append(p.Problems, fmt.Sprintf("%s has mode %s, and a release holds only plain files", e.path, e.mode))
			blobs[e.path] = e.object
		default:
			blobs[e.path] = e.object
		}
	}
	listed := map[string]bool{}
	for _, entry := range entries {
		digest, name := entry[0], entry[1]
		clean := path.Clean(name)
		if path.IsAbs(name) || clean == ".." || strings.HasPrefix(clean, "../") {
			p.Problems = append(p.Problems, fmt.Sprintf("%s in %s leads out of the folder", name, lock))
			continue
		}
		full := dir + "/" + clean
		listed[full] = true
		object, held := blobs[full]
		if !held {
			p.Problems = append(p.Problems, fmt.Sprintf("%s is in %s but not in the folder", full, lock))
			continue
		}
		content, err := gitBytes(repo, "cat-file", "blob", object)
		if err != nil {
			return nil, err
		}
		if sum := sha256.Sum256(content); hex.EncodeToString(sum[:]) != digest {
			p.Problems = append(p.Problems, fmt.Sprintf("%s differs from its digest in %s", full, lock))
		}
	}
	for file := range blobs {
		if !listed[file] {
			p.Problems = append(p.Problems, fmt.Sprintf("%s is not in %s", file, lock))
		}
	}
	slices.Sort(p.Problems)
	p.Files = len(blobs)
	return p, nil
}

type treeEntry struct{ mode, object, path string }

// treeEntries reads `git ls-tree -z`: "<mode> <type> <object>", a tab, then the path, each entry ending in a NUL.
func treeEntries(listing string) []treeEntry {
	var out []treeEntry
	for _, record := range strings.Split(listing, "\x00") {
		meta, p, ok := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			continue
		}
		out = append(out, treeEntry{mode: fields[0], object: fields[2], path: p})
	}
	return out
}
