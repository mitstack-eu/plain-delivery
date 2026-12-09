package plaindelivery

import (
	"os"
	"strings"
	"testing"
)

// ciJobs returns each job of ci.yml as its uncommented lines, trimmed and joined, keyed by the job's id.
func ciJobs(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(".github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	jobs, id, inJobs := map[string]string{}, "", false
	for _, line := range strings.Split(string(raw), "\n") {
		text := strings.TrimPrefix(strings.TrimSpace(line), "- ")
		switch {
		case line == "jobs:":
			inJobs = true
		case !inJobs || text == "" || strings.HasPrefix(text, "#"):
		case strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   "):
			id = strings.TrimSuffix(text, ":")
		default:
			jobs[id] += "\n" + text
		}
	}
	return jobs
}

// goTemplateCall is block-kit's Go template at release v0.91.3, named by the commit that tag names.
const goTemplateCall = "uses: mitstack-eu/block-kit/.github/workflows/ci-go.yml@4b2094f6247953c2433867ef605872a2813fd2d8 # v0.91.3"

// callsReusableWorkflow reports whether a job runs another workflow, which sets its own runners.
func callsReusableWorkflow(job string) bool {
	return strings.Contains(job, "\nuses: mitstack-eu/block-kit/.github/workflows/")
}

func TestCI_BuildsTestsAndScansThroughBlockKitsGoTemplateNamedByItsReleaseCommit(t *testing.T) {
	jobs := ciJobs(t)

	template := jobs["go"] + "\n"

	for _, line := range []string{
		goTemplateCall,
		"images: '[]'",
		"contents: read",
		"packages: write",
		"id-token: write",
	} {
		if !strings.Contains(template, "\n"+line+"\n") {
			t.Errorf("the go job has no line %q, so the template is not called at its release commit with the permissions each of its jobs asks for", line)
		}
	}
	for id, job := range jobs {
		if id != "go" && (strings.Contains(job, "run: go vet") || strings.Contains(job, "run: go test")) {
			t.Errorf("the %s job runs go vet or go test itself, a second copy of what the Go template runs", id)
		}
	}
}

func TestCI_SecurityJobFailsUnlessTheGoTemplateSucceeded(t *testing.T) {
	jobs := ciJobs(t)

	security := jobs["security"] + "\n"

	for _, line := range []string{
		"name: security",
		"needs: [go]",
		"if: always()",
		"permissions: {}",
		"RESULT: ${{ needs.go.result }}",
		`run: test "$RESULT" = success`,
	} {
		if !strings.Contains(security, "\n"+line+"\n") {
			t.Errorf("the security job has no line %q, so the required check does not stand for the template's verdict", line)
		}
	}
	if strings.Contains(security, "continue-on-error") {
		t.Error("the security job sets continue-on-error, so a failed template leaves the required check green")
	}
}

func TestCI_EveryCheckoutKeepsNoCredentialInTheClone(t *testing.T) {
	for id, job := range ciJobs(t) {
		checkouts := strings.Count(job, "\nuses: actions/checkout@")
		dropped := strings.Count(job+"\n", "\npersist-credentials: false\n")

		if checkouts != dropped {
			t.Errorf("the %s job checks out %d times and sets persist-credentials: false %d times; want one per checkout", id, checkouts, dropped)
		}
	}
}

func TestCI_GatesPullRequestsAndRecordsDeliveriesWithThisRepositorysOwnCommands(t *testing.T) {
	jobs := ciJobs(t)
	for _, tc := range []struct{ job, line string }{
		{"pr-key-gate", "if: github.event_name == 'pull_request'"},
		{"pr-key-gate", "fetch-depth: 0"},
		{"pr-key-gate", "PR_TITLE: ${{ github.event.pull_request.title }}"},
		{"pr-key-gate", `run: go run ./cmd/pr-keys --repo . --base "$BASE_SHA" --head "$HEAD_SHA"`},
		{"record-delivery", "if: (github.event_name == 'push' || github.event_name == 'workflow_dispatch') && github.ref == 'refs/heads/main'"},
		{"record-delivery", "needs: security"},
		{"record-delivery", "fetch-depth: 0"},
		{"record-delivery", "run: gh auth setup-git --hostname github.com"},
		{"record-delivery", "GH_TOKEN: ${{ github.token }}"},
		{"record-delivery", "contents: write"},
		{"record-delivery", "group: record-delivery"},
		{"record-delivery", "cancel-in-progress: false"},
		{"record-delivery", "TRACKER_BASE_URL: ${{ vars.TRACKER_BASE_URL }}"},
		{"record-delivery", "TRACKER_API_TOKEN: ${{ secrets.TRACKER_API_TOKEN }}"},
		{"record-delivery", `run: go run ./cmd/board-delivery --repo . --before "$BEFORE_SHA" --after "$GITHUB_SHA"`},
	} {
		if !strings.Contains(jobs[tc.job]+"\n", "\n"+tc.line+"\n") {
			t.Errorf("the %s job has no line %q", tc.job, tc.line)
		}
	}
	if n := strings.Count(jobs["record-delivery"], "\nGH_TOKEN: ${{ github.token }}"); n != 2 {
		t.Errorf("the record-delivery job hands GH_TOKEN to %d steps, want 2: the credential helper's setup and the anchor tag's push", n)
	}
	for _, tc := range []struct{ job, banned string }{
		{"pr-key-gate", "secrets."},
		{"pr-key-gate", "continue-on-error"},
		{"record-delivery", "continue-on-error"},
	} {
		if strings.Contains(jobs[tc.job], tc.banned) {
			t.Errorf("the %s job names %q", tc.job, tc.banned)
		}
	}
}

func TestCI_EveryJobRunsOnGitHubsHostedUbuntuRunner(t *testing.T) {
	jobs := ciJobs(t)

	if len(jobs) == 0 {
		t.Fatal("ci.yml holds no job, so no runner was checked")
	}
	for id, job := range jobs {
		if callsReusableWorkflow(job) {
			continue
		}
		if !strings.Contains(job+"\n", "\nruns-on: ubuntu-latest\n") {
			t.Errorf("the %s job runs on no ubuntu-latest, the hosted runner GitHub gives a public repository for free", id)
		}
	}
}
