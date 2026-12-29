package conformance_test

import "testing"

// The attempt may change. The protected request, migration intent and
// PostgreSQL effect must remain bound to the original release.
type releaseIdentity struct {
	request, candidate, principal, cluster, database, dataPVC, walPVC, revision string
}
type progress struct {
	releaseIdentity
	intent, version, completed, pending                               string
	active, approvedReplacement, exclusive, fenced                    bool
	workloadAccounted, databaseClosed, launchClosed, activationClosed bool
}
type ledger struct {
	database, schema, migration, originalIntent string
	committed                                   bool
}

func TestLostReplyFleetIQ(t *testing.T) {
	request := releaseIdentity{"request-a", "candidate-a", "principal-a", "cluster-a", "db-a", "data-a", "wal-a", "rev-a"}
	pending := progress{
		releaseIdentity: releaseIdentity{"request-a", "candidate-a", "principal-a", "cluster-a", "db-a", "data-a", "wal-a", "rev-a"},
		intent:          "intent-a", version: "rv-7", completed: "maintenance", pending: "migration", active: true, approvedReplacement: true, exclusive: true, fenced: true,
		workloadAccounted: true, databaseClosed: true, launchClosed: true, activationClosed: true,
	}
	reviewed := ledger{"db-a", "schema-2", "migration-a", "intent-a", true}
	committed := ledger{"db-a", "schema-2", "migration-a", "intent-a", true}
	for _, tc := range []struct {
		name   string
		change func(*progress, *ledger)
		want   string
	}{
		{"original", func(p *progress, l *ledger) {}, "propose migration completion for request-a at rv-7"},
		{"request", func(p *progress, l *ledger) { p.request = "request-b" }, "compare protected request"},
		{"candidate", func(p *progress, l *ledger) { p.candidate = "candidate-b" }, "compare protected request"},
		{"principal", func(p *progress, l *ledger) { p.principal = "principal-b" }, "compare protected request"},
		{"cluster", func(p *progress, l *ledger) { p.cluster = "cluster-b" }, "compare protected request"},
		{"database", func(p *progress, l *ledger) { p.database = "db-b" }, "compare protected request"},
		{"dataPVC", func(p *progress, l *ledger) { p.dataPVC = "data-b" }, "compare protected request"},
		{"walPVC", func(p *progress, l *ledger) { p.walPVC = "wal-b" }, "compare protected request"},
		{"revision", func(p *progress, l *ledger) { p.revision = "rev-b" }, "compare protected request"},
		{"completed", func(p *progress, l *ledger) { p.completed = "" }, "compare protected request"},
		{"pending", func(p *progress, l *ledger) { p.pending = "activation" }, "compare protected request"},
		{"terminal", func(p *progress, l *ledger) { p.active = false }, "compare protected request"},
		{"changed pending intent", func(p *progress, l *ledger) { p.intent = "intent-b" }, "compare protected request"},
		{"schema alone", func(p *progress, l *ledger) { l.originalIntent = "" }, "read transaction attribution"},
		{"other intent", func(p *progress, l *ledger) { l.originalIntent = "intent-b" }, "compare ledger"},
		{"different database", func(p *progress, l *ledger) { l.database = "db-b" }, "compare ledger"},
		{"commit unknown", func(p *progress, l *ledger) { l.committed = false }, "read transaction attribution"},
		{"missing version", func(p *progress, l *ledger) { p.version = "" }, "read protected progress"},
		{"approvedReplacement", func(p *progress, l *ledger) { p.approvedReplacement = false }, "verify takeover"},
		{"exclusive", func(p *progress, l *ledger) { p.exclusive = false }, "verify takeover"},
		{"fenced", func(p *progress, l *ledger) { p.fenced = false }, "verify takeover"},
		{"workloadAccounted", func(p *progress, l *ledger) { p.workloadAccounted = false }, "verify takeover"},
		{"databaseClosed", func(p *progress, l *ledger) { p.databaseClosed = false }, "verify takeover"},
		{"launchClosed", func(p *progress, l *ledger) { p.launchClosed = false }, "verify takeover"},
		{"activationClosed", func(p *progress, l *ledger) { p.activationClosed = false }, "verify takeover"},
		{"restored", func(p *progress, l *ledger) {}, "propose migration completion for request-a at rv-7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, l := pending, committed
			tc.change(&p, &l)
			if got := readMigration(request, reviewed, &p, &l); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	if got := readMigration(request, reviewed, nil, &committed); got != "read protected progress" {
		t.Fatal(got)
	}
	if got := readMigration(request, reviewed, &pending, nil); got != "repeat ledger read" {
		t.Fatal(got)
	}
}

func readMigration(want releaseIdentity, reviewed ledger, p *progress, l *ledger) string {
	if p == nil || p.version == "" {
		return "read protected progress"
	}
	if p.releaseIdentity != want || !p.active || p.completed != "maintenance" || p.pending != "migration" || p.intent != reviewed.originalIntent {
		return "compare protected request"
	}
	if l == nil {
		return "repeat ledger read"
	}
	if !l.committed || l.originalIntent == "" {
		return "read transaction attribution"
	}
	if *l != reviewed || l.database != want.database {
		return "compare ledger"
	}
	if !p.approvedReplacement || !p.exclusive || !p.fenced || !p.workloadAccounted || !p.databaseClosed || !p.launchClosed || !p.activationClosed {
		return "verify takeover"
	}
	return "propose migration completion for " + p.request + " at " + p.version
}
