package main

import "fmt"

// Synthetic, internally consistent Workspace used by every frame. Nothing
// here is read from a real data root. README.md lists the timeline that
// orders the snapshots below.

const (
	wsName   = "Northwind Labs"
	wsID     = "5b0e2c91-7d43-4f6a-9a1e-3c8d27f04b6e"
	dataRoot = "/home/dev/.local/share/ctxferry"
	homeDir  = "/home/dev"

	deviceName  = "legion-pc"
	deviceID    = "6600cd26-41b7-4e0a-9c3d-58f2a1e7b904"
	deviceOSArc = "linux/amd64"
	macName     = "studio-mac"
	macID       = "8e2f6b13-4c90-47d5-b1a8-02f7c3e95d61"
	macOSArc    = "darwin/arm64"

	remoteURL   = "git@github.com:northwind/ctxferry-workspace.git"
	syncBranch  = "ctxferry-v1"
	confirmed   = "8c41d2e"
	confirmedAt = "14:03"

	// Projects.
	atlasAPI    = "atlas-api"
	atlasAPIID  = "9f3a7c21-6b48-4e0d-b5a2-1c7e84d39f60"
	atlasWeb    = "atlas-web"
	atlasWebID  = "d51c0a8e-2f37-4b92-a6d4-7e18c95b3a02"
	billing     = "billing-worker"
	billingID   = "3b8e5d02-9c71-4a46-8f3b-d24e1a60c7f9"
	atlasRemote = "git@github.com:northwind/atlas-api.git"
	webRemote   = "git@github.com:northwind/atlas-web.git"

	// Checkouts of atlas-api on legion-pc. The second is a worktree of the
	// same clone, so both share one repository scope.
	chkMain      = "~/code/atlas-api"
	chkMainAbs   = "/home/dev/code/atlas-api"
	chkMainID    = "0e7b4d92-5a13-4c68-b9f1-3d82a6c05e47"
	chkMainBr    = "staging/preview"
	chkTrunk     = "~/code/atlas-api-main"
	chkTrunkID   = "6a2c8f15-d94e-4b07-8e36-1f5b0c9a7d28"
	chkTrunkBr   = "main"
	repoScope    = "git-common-dir:/home/dev/code/atlas-api/.git"
	stagingPat   = "staging/*"
	prodPat      = "release/*"
	trustEnabled = "2 Dec 16:20"

	// Resources and bindings.
	resPG       = "postgres-primary"
	resPGID     = "a07d3e5b-6f12-4c89-9b40-e25c18f7d6a3"
	resPGURI    = "postgresql://atlas@db.staging.northwind.internal:5432/atlas"
	resPGLocal  = "postgresql://atlas@127.0.0.1:15432/atlas"
	resRep      = "reporting"
	resRepID    = "c2b9e4f1-07d3-4a58-96ec-1f3a8d5b2e70"
	resCache    = "redis-cache"
	resCacheID  = "3e1f8b62-d4a7-4c09-b5e3-7a20c916f84d"
	resCacheURI = "redis://cache.staging.northwind.internal:6379/0"
	bindPW      = "password"
	bindPWID    = "51d0e8a3-9b26-4f17-8c4e-2a7d6b90f3c1"
	bindStripe  = "stripe-test"
	bindStrID   = "e7a4c1d9-3f58-4b20-a6e1-90d2c8b7f465"
	provInf     = "northwind-infisical"
	provBW      = "team-bw"

	// Rules.
	ruleDotnet = "dotnet test"
	ruleNpm    = "npm test"
	shimDir    = "/home/dev/.local/share/ctxferry/shims"

	// Runs and artifacts.
	runBench     = "latency-bench"
	runBenchID   = "3c7e9a10-58b4-4d2f-a1e6-7b09c3f2d815"
	runBenchRev  = "4e1b9c7"
	runMigID     = "b14f0a6e-2c97-4d83-9e51-07a6c3d8f2b4"
	artReview    = "architecture-review"
	artReviewID  = "7d2a5e90-1c4b-4f86-b3d7-e82f06a91c45"
	artReviewPrv = "1f84c3b2-6e07-4a9d-8c15-d0b7e2a36f98"
	artChecklist = "release-checklist"
	artCheckID   = "92e6b1c4-0a7d-4f35-b8e2-6c1d9a04f7e3"
	artResults   = "latency-bench-results"
	artResultsID = "4a9d2f71-e3c0-4b68-95a1-d7f08c2e6b13"
	artOutput    = "latency-bench-output"
	artOutputID  = "e05b7c38-9f12-4d6a-a2c7-1b84e9d3f560"
	artSession   = "agent-session-1208"
	artSessionID = "6c3f9e21-b8d0-4a75-9e46-f21a07c5d8b3"
	artThreat    = "threat-model"
	artThreatID  = "0b8e4d6a-27c1-4f93-b5d8-3e9a1c70f2d6"
	artDataset   = "bench-dataset"
	artDatasetID = "a1f04c87-6d2e-4b19-83f5-c7e0b92d4a61"
	artBaseline  = "perf-baseline"
	// Record revisions are UUIDs (sync_round.go); frames show the prefix.
	revRunbookBase   = "91f3c7a2-5d08-4e6b-a3c1-7b2e9f04d816"
	revRunbookLocal  = "e3a91c05-7b62-4f1d-9c84-20d5a6b3f1e7"
	revRunbookRemote = "6b0d4f28-c3e9-4a75-8b16-d92f07a5c341"
	revRulesBefore   = "3f09c2d1-8a4e-4b7c-95d3-e6017b2a4c58"
	revRulesAfter    = "8b41e6a7-02d9-4c35-b7f8-1a6c93e0d24f"
	revRulesCurl     = "2c7d9e14-6f30-4a8b-91e5-b40d7c28f3a6"
	revLocalNotes    = "7f2a0c93-1b5e-4d86-a2f7-c39e08d4b615"
	artBaseID        = "f3d27a90-4e61-4c08-b9a5-82c1e6f0d7b4"
	artPlan          = "migration-plan"
	artPlanID        = "58c1e0b7-a94d-4f2e-86b3-d0f7a2c95e18"
	siteURL          = "https://reports.northwind.dev/"

	// Store.
	r2Account  = "3f9c0a7e1b2d4c5e6f708192a3b4c5d6"
	blobBucket = "northwind-ctx-blobs"
	siteBucket = "northwind-ctx-site"
	ageRecip   = "age1qz7m3x0kd5v9fr2l8c6hj4we3n0tp7ys5ga9ud2xk8mf6qe4rlwsz9c3vn"

	// Sync.
	conflictRec = "c7e14a92-3b05-4f68-a1d9-6e0b8f2c4d73"
	// Conflict IDs are UUIDs (sync_conflicts.go: uuid.NewString).
	conflictTok = "a51f7e08-3c92-4b6d-9e14-d82c60f3b759"
	// Secret sources: <provider-type>://<provider-name>/... (internal/app
	// parseSecretSource). Bitwarden takes an exact item UUID.
	srcR2Key    = "bitwarden://" + provBW + "/5d0e7a14-9c3b-4f62-8a1d-2b7e6c9f0a35"
	srcR2Secret = "bitwarden://" + provBW + "/c81f2b07-6e4d-4a93-b5c2-0f9d3e7a1b68"
	srcAgeID    = "bitwarden://" + provBW + "/7a2e9c41-3b8f-4d05-9e16-a4c0d8f2b753"
	srcStripe   = "bitwarden://" + provBW + "/3e9b5c20-71d4-4f8a-b6e2-d05a9c17f348"
	srcPGPass   = "infisical://" + provInf + "/#PG_PASSWORD"
	prunePrev   = "7c1e93a458d24b0fa6e391d40c27f85b" // PruneArtifacts: 32 hex digits
)

// snap is the evidence one frame was read with. The sidebar, the top bar
// and the page derive their read time, confirmed commit and attention
// counts from the same snap, so they cannot disagree.
type snap struct {
	day       string // "Today", "Mon 30 Nov", …
	read      string // local read time in the top bar
	service   string // "running", "stopped"
	confirmed string
	confAt    string
	gate      bool // shell-level readiness gate
	stale     bool

	// Attention counts per destination: badges count open items.
	projects, artifacts, device, sync int
}

func (s snap) readLabel() string {
	if s.day == "Today" || s.day == "" {
		return "Read " + s.read
	}
	return "Read " + s.day + " " + s.read
}

func (s snap) total() int { return s.projects + s.artifacts + s.device + s.sync }

// Snapshots, in time order. Today is Tue 8 Dec 2026.
var (
	// Mon 5 Oct: legion-pc upgraded; the catalog is still schema 17.
	snapGate = snap{day: "Mon 5 Oct", read: "09:41:07", gate: true}
	// Mon 5 Oct, after migration: store not configured yet.
	snapNoStore = snap{day: "Mon 5 Oct", read: "10:14:32", service: "running", confirmed: "5d07b3a", confAt: "5 Oct", artifacts: 1}
	// Mon 5 Oct, after artifact store set and Check now.
	snapStoreSet = snap{day: "Mon 5 Oct", read: "10:41:18", service: "running", confirmed: "5d07b3a", confAt: "5 Oct", artifacts: 1}
	// Tue 6 Oct, before the first recorded run of atlas-api.
	snapEmpty = snap{day: "Tue 6 Oct", read: "09:30:44", service: "running", confirmed: "71b0e9c", confAt: "6 Oct"}
	// Today 14:01: reviewing the rule.
	snapRule = snap{read: "14:01:12", service: "running", confirmed: "e2a90f4", confAt: "13:41", artifacts: 2, device: 1, sync: 1}
	// Today 14:02: the rule was written.
	snapRuleSaved = snap{read: "14:02:31", service: "running", confirmed: "e2a90f4", confAt: "13:41", projects: 1, artifacts: 2, device: 1, sync: 1}
	// Today 14:05: Home with a mixed Attention list, and every page read then.
	snapNow = snap{read: "14:05:10", service: "running", confirmed: confirmed, confAt: confirmedAt, projects: 1, artifacts: 2, device: 1, sync: 1}
	// Today 14:26: one local report uploaded.
	snapUploaded = snap{read: "14:26:09", service: "running", confirmed: confirmed, confAt: confirmedAt, projects: 1, artifacts: 1, device: 1, sync: 1}
	// Today 14:28: prune preview.
	snapPreview = snap{read: "14:28:40", service: "running", confirmed: confirmed, confAt: confirmedAt, projects: 1, artifacts: 1, device: 1, sync: 1}
	// Today 14:31: prune done.
	// Today 14:06: one version deleted while the store was unreachable.
	snapDeleted = snap{read: "14:06:22", service: "running", confirmed: confirmed, confAt: confirmedAt, projects: 1, artifacts: 2, device: 1, sync: 1}
	snapPruned  = snap{read: "14:31:52", service: "running", confirmed: confirmed, confAt: confirmedAt, projects: 1, artifacts: 1, device: 1, sync: 1}
	// Today 14:44: trust enabled, shims enabled, desktop relaunched.
	snapShims = snap{read: "14:44:20", service: "running", confirmed: "0a6f3d1", confAt: "14:40", artifacts: 1, device: 1, sync: 1}
	// Today 16:12: studio-mac added the rule curl; trust needs review again.
	snapCurl = snap{read: "16:12:40", service: "running", confirmed: "3b95c07", confAt: "16:10", projects: 1, device: 1}
	// Today 17:36: everything cleared.
	snapClear = snap{read: "17:36:02", service: "running", confirmed: "f81d2a6", confAt: "17:30"}
)

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
