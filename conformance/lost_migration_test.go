package conformance_test

import (
	"strings"
	"testing"

	"github.com/stanimirivanov/deployment-primitives/internal/assessment"
	"github.com/stanimirivanov/deployment-primitives/recovery"
)

// The attempt may change. The protected request, migration intent and
// PostgreSQL effect must remain bound to the original release.
type releaseIdentity struct {
	request, candidate, principal, cluster, database, dataPVC, walPVC, revision string
}
type progress struct {
	replacement                               string
	workflows, jobs, pods, sessions, prepared bool
	releaseIdentity
	intent, version, completed, pending            string
	active, approvedReplacement, exclusive, fenced bool
	databaseClosed, launchClosed, activationClosed bool
}
type ledger struct {
	principal                                                                     string
	inventory, atomic                                                             bool
	database, schema, migration, originalIntent, request, attempt, checksum, send string
	committed                                                                     bool
}

func migrationControl() (releaseIdentity, progress, ledger, ledger) {
	request := releaseIdentity{"request-a", "candidate-a", "principal-a", "cluster-a", "db-a", "data-a", "wal-a", "rev-a"}
	pending := progress{
		releaseIdentity: releaseIdentity{"request-a", "candidate-a", "principal-a", "cluster-a", "db-a", "data-a", "wal-a", "rev-a"},
		intent:          "intent-a", version: "rv-7", completed: "maintenance", pending: "migration", active: true, approvedReplacement: true, exclusive: true, fenced: true,
		replacement: "attempt-b", workflows: true, jobs: true, pods: true, sessions: true, prepared: true, databaseClosed: true, launchClosed: true, activationClosed: true,
	}
	reviewed := ledger{"principal-a", true, true, "db-a", "schema-2", "migration-a", "intent-a", "request-a", "attempt-a", "checksum-a", "send-a", true}
	committed := ledger{"principal-a", true, true, "db-a", "schema-2", "migration-a", "intent-a", "request-a", "attempt-a", "checksum-a", "send-a", true}
	return request, pending, reviewed, committed
}

func TestLostReplyFleetIQ(t *testing.T) {
	request, pending, reviewed, committed := migrationControl()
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
		{"A08 progress database without version", func(p *progress, l *ledger) { p.database = "db-b"; p.version = "" }, "compare protected request"},
		{"A08 ledger database without attribution", func(p *progress, l *ledger) { l.database = "db-b"; l.originalIntent = "" }, "compare ledger"},
		{"commit unknown", func(p *progress, l *ledger) { l.committed = false }, "read transaction attribution"},
		{"A05 missing original attempt", func(p *progress, l *ledger) { l.attempt = "" }, "read transaction attribution"},
		{"missing version", func(p *progress, l *ledger) { p.version = "" }, "read protected progress"},
		{"A14 changed version", func(p *progress, l *ledger) { p.version = "rv-8" }, "read protected progress"},
		{"approvedReplacement", func(p *progress, l *ledger) { p.approvedReplacement = false }, "verify takeover"},
		{"exclusive", func(p *progress, l *ledger) { p.exclusive = false }, "verify takeover"},
		{"fenced", func(p *progress, l *ledger) { p.fenced = false }, "verify takeover"},
		{"workflows", func(p *progress, l *ledger) { p.workflows = false }, "verify takeover"},
		{"jobs", func(p *progress, l *ledger) { p.jobs = false }, "verify takeover"},
		{"pods", func(p *progress, l *ledger) { p.pods = false }, "verify takeover"},
		{"sessions", func(p *progress, l *ledger) { p.sessions = false }, "verify takeover"},
		{"prepared transactions", func(p *progress, l *ledger) { p.prepared = false }, "verify takeover"},
		{"replacement reuses attempt", func(p *progress, l *ledger) { p.replacement = "attempt-a" }, "verify takeover"},
		{"replacement absent", func(p *progress, l *ledger) { p.replacement = "" }, "verify takeover"},
		{"incomplete inventory", func(p *progress, l *ledger) { l.inventory = false }, "read transaction attribution"},
		{"nontransactional", func(p *progress, l *ledger) { l.atomic = false }, "read transaction attribution"},
		{"changed checksum", func(p *progress, l *ledger) { l.checksum = "checksum-b" }, "compare ledger"},
		{"changed causal request", func(p *progress, l *ledger) { l.request = "request-b" }, "compare ledger"},
		{"databaseClosed", func(p *progress, l *ledger) { p.databaseClosed = false }, "verify takeover"},
		{"launchClosed", func(p *progress, l *ledger) { p.launchClosed = false }, "verify takeover"},
		{"activationClosed", func(p *progress, l *ledger) { p.activationClosed = false }, "verify takeover"},
		{"restored", func(p *progress, l *ledger) {}, "propose migration completion for request-a at rv-7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, l := pending, committed
			tc.change(&p, &l)
			before := p
			got := checkReads(t, func(obs ...ledger) report {
				return readMigration(request, reviewed, history{}, pending.version, &p, obs...)
			}, l)
			if p != before || (got.next != tc.want && got.proposal != tc.want) {
				t.Fatalf("got %+v, want %q and unchanged progress", got, tc.want)
			}
		})
	}
}

func progressDifferences(want releaseIdentity, intent string, p progress) differences {
	var d differences
	d.compare("request", want.request, p.request)
	d.compare("candidate", want.candidate, p.candidate)
	d.compare("principal", want.principal, p.principal)
	d.compare("cluster", want.cluster, p.cluster)
	d.compare("progress.database", want.database, p.database)
	d.compare("dataPVC", want.dataPVC, p.dataPVC)
	d.compare("walPVC", want.walPVC, p.walPVC)
	d.compare("revision", want.revision, p.revision)
	d.compare("intent", intent, p.intent)
	return d
}

func (d *differences) ledgerDifferences(want ledger, l ledger) {
	d.compare("ledger.database", want.database, l.database)
	d.compare("schema", want.schema, l.schema)
	d.compare("ledger.principal", want.principal, l.principal)
	d.compare("migration", want.migration, l.migration)
	d.compare("transaction.request", want.request, l.request)
	d.compare("attempt", want.attempt, l.attempt)
	d.compare("checksum", want.checksum, l.checksum)
	d.compare("send", want.send, l.send)
	d.compare("attribution", want.originalIntent, l.originalIntent)
	if !l.inventory {
		d.gaps = append(d.gaps, "missing.inventory")
	}
	if !l.atomic {
		d.gaps = append(d.gaps, "missing.atomic")
	}
	if !l.committed {
		d.gaps = append(d.gaps, "missing.commit")
	}
}

func (l ledger) binding() recovery.Binding {
	return recovery.Binding{RequestDigest: l.request, Target: l.database, Writer: l.principal, UID: l.migration, Attempt: l.attempt}
}

func (d *differences) checkTakeover(p progress, original string) {
	d.require(strings.TrimSpace(p.replacement) != "" && p.replacement != original, "replacement")
	d.require(p.approvedReplacement, "stale.approval")
	d.require(p.exclusive, "ownership")
	d.require(p.fenced, "fence")
	d.require(p.workflows, "workflows")
	d.require(p.jobs, "jobs")
	d.require(p.pods, "pods")
	d.require(p.sessions, "sessions")
	d.require(p.prepared, "prepared")
	d.require(p.databaseClosed, "database.open")
	d.require(p.launchClosed, "launch.open")
	d.require(p.activationClosed, "activation.open")
}

// The version belongs to the reviewed progress snapshot. A new read
// cannot silently transfer a proposal to a different version.
func readMigration(want releaseIdentity, reviewed ledger, h history, version string, p *progress, rows ...ledger) report {
	// Check original intent even if neither progress nor ledger is readable.
	d := progressDifferences(want, reviewed.originalIntent, progress{releaseIdentity: want, intent: reviewed.originalIntent})
	d.compare("transaction.request", want.request, reviewed.request)
	d.compare("ledger.database", want.database, reviewed.database)
	d.compare("ledger.principal", want.principal, reviewed.principal)
	d.ledgerDifferences(reviewed, reviewed)
	if h.ack != nil {
		// The reviewed transaction and the protected release are separate
		// witnesses. A missing release ID cannot erase a contradictory reply.
		d.witness("ack", reviewed.request, h.ack.RequestDigest)
		if strings.TrimSpace(reviewed.database) == "" {
			d.witness("ledger.database", h.ack.Target)
		}
		if strings.TrimSpace(reviewed.principal) == "" {
			d.witness("ledger.principal", h.ack.Writer)
		}
		if strings.TrimSpace(reviewed.request) == "" {
			d.witness("transaction.request", h.ack.RequestDigest)
		}
	}
	var observations []assessment.Observation
	for _, l := range rows {
		before := d.identityFailures()
		d.ledgerDifferences(reviewed, l)
		observations = append(observations, assessment.Observation{Binding: l.binding(), Verified: d.identityFailures() == before})
	}
	var pd differences
	if p == nil {
		pd.gaps = append(pd.gaps, "missing.progress")
	} else {
		pd = progressDifferences(want, reviewed.originalIntent, *p)
		// Where the original reference is missing, progress and transaction
		// evidence can still disagree. A known progress mismatch already
		// has its own diagnostic and takes priority for the next read.
		if strings.TrimSpace(want.database) == "" {
			d.witness("ledger.database", p.database)
		}
		if strings.TrimSpace(want.principal) == "" {
			d.witness("ledger.principal", p.principal)
		}
		if strings.TrimSpace(want.request) == "" {
			d.witness("transaction.request", p.request)
		}
		if strings.TrimSpace(reviewed.originalIntent) == "" {
			d.witness("attribution", p.intent)
		}
		pd.require(p.active, "terminal")
		pd.require(p.completed == "maintenance", "phase.prefix")
		pd.require(p.pending == "migration", "phase.pending")
		pd.checkTakeover(*p, reviewed.attempt)
	}
	d.conflicts = append(d.conflicts, pd.conflicts...)
	original := reviewed.binding()
	// Keep the protected release request even when the ledger contradicts it.
	original.RequestDigest = want.request
	in := d.input(original, h, observations)
	in.Mode = assessment.Completion
	in.ReviewedVersion = version
	in.Current = p != nil && len(pd.holds) == 0
	if p != nil {
		in.Progress = &assessment.Progress{RequestDigest: p.request, Version: p.version, Incomplete: len(pd.gaps) > 0,
			Pending: p.completed == "maintenance" && p.pending == "migration", Terminal: !p.active}
	}
	d.holds = append(d.holds, pd.gaps...)
	d.holds = append(d.holds, pd.holds...)
	return migrationReport(assessment.Assess(in), d, pd, h)
}

func migrationReport(a assessment.Result, d, pd differences, h history) report {
	r := d.transcript(a, h, "FMigration-v1", "job,transaction,migration,progress,phase,ref,activate,publish")
	switch a.Next.Scope {
	case "intent":
		r.next = "compare protected request"
	case "identity":
		r.next = "compare ledger"
		if len(pd.conflicts) > 0 {
			r.next = "compare protected request"
		}
	case "attribution":
		r.next = "read transaction attribution"
	case "observation":
		r.next = "repeat ledger read"
	case "dispatch":
		r.next = "review original release"
	case "history":
		r.next = "read commit history"
	case "authority":
		r.next = "verify takeover"
	case "progress":
		switch a.Recommendation {
		case "recover-evidence":
			r.next = "read protected progress"
		case "hold":
			r.next = "compare protected request"
		case "propose-completion":
			r.authority = "current"
			r.next = "recheck active request, phase, ledger and fence"
			r.proposal = "propose migration completion for " + a.Original.RequestDigest + " at " + a.Version
		}
	}
	return r
}

func TestLostReplyMigrationEvidence(t *testing.T) {
	want, pending, reviewed, original := migrationControl()
	changed, partial := original, original
	changed.attempt, partial.attempt = "attempt-b", ""
	checks := historyChecks[ledger]{
		read: func(h history, rows ...ledger) report {
			return readMigration(want, reviewed, h, "rv-7", &pending, rows...)
		},
		original: original, changed: changed, partial: partial,
		ack: recovery.Binding{RequestDigest: "request-a", Target: "db-a", Writer: "principal-a", UID: "migration-a", Attempt: "attempt-a"},
		success: report{request: "request-a", attempt: "attempt-a", effect: "migration-a", state: recovery.Matching, authority: "current",
			next: "recheck active request, phase, ledger and fence", recommendation: "propose-completion",
			proposal: "propose migration completion for request-a at rv-7", references: "FMigration-v1",
			prohibited: "job,transaction,migration,progress,phase,ref,activate,publish"},
		repeat: "repeat ledger read", absence: "read commit history", attribution: "read transaction attribution", conflict: "compare ledger",
	}
	checks.run(t)
	t.Run("A08 partial ledger is not proof", func(t *testing.T) {
		schema := ledger{schema: "schema-2"}
		const gaps = "missing.atomic,missing.attempt,missing.attribution,missing.checksum,missing.commit,missing.inventory,missing.ledger.database,missing.ledger.principal,missing.migration,missing.send,missing.transaction.request"
		for _, tc := range []struct {
			h       history
			reasons string
		}{
			{history{negative: true}, "absent," + gaps},
			{history{interrupted: true}, "interrupted," + gaps},
			{history{negative: true, interrupted: true}, "absent,interrupted," + gaps},
			{history{unsent: true, writersExcluded: true}, gaps},
		} {
			checkDecision(t, checks.read(tc.h, schema), recovery.Inconclusive, "recover-evidence", "read transaction attribution", tc.reasons)
		}
		partial := original
		partial.atomic = false
		h := history{negative: true}
		checkDecision(t, checks.read(h, partial), recovery.Inconclusive, "recover-evidence", "read transaction attribution", "absent,missing.atomic")
		for _, rows := range [][]ledger{{original, partial}, {partial, original, partial}} {
			checkDecision(t, checks.read(h, rows...), recovery.Conflicting, "reconcile-conflict", "compare ledger", "absent,changed.existence,missing.atomic")
		}
		h.previouslyVerified = true
		checkDecision(t, checks.read(h, partial), recovery.Conflicting, "reconcile-conflict", "compare ledger", "absent,changed.existence,missing.atomic")
		if got := checks.read(history{}, original); got != checks.success {
			t.Fatal(got)
		}
	})
	t.Run("A06 unsent migration", func(t *testing.T) {
		// The reviewed migration ID is known before dispatch.
		h := history{negative: true, unsent: true}
		checkDecision(t, checks.read(h), recovery.Missing, "recover-evidence", "read commit history", "absent")
		h.writersExcluded = true
		checkDecision(t, checks.read(h), recovery.Missing, "review-before-execution", "review original release", "absent")
	})
	read := func(p *progress, l ledger) report { return readMigration(want, reviewed, history{}, "rv-7", p, l) }
	t.Run("A05 incomplete release binding", func(t *testing.T) {
		w := want
		w.cluster = ""
		checkDecision(t, readMigration(w, reviewed, history{negative: true}, "rv-7", nil), recovery.Inconclusive, "recover-evidence", "read transaction attribution", "absent,missing.cluster,missing.progress")
	})
	t.Run("A03 schema alone", func(t *testing.T) {
		l := original
		l.originalIntent = ""
		checkDecision(t, read(&pending, l), recovery.Inconclusive, "recover-evidence", "read transaction attribution", "missing.attribution")
	})
	t.Run("A04 changed volume", func(t *testing.T) {
		p := pending
		p.walPVC = "wal-b"
		checkDecision(t, read(&p, original), recovery.Conflicting, "reconcile-conflict", "compare protected request", "changed.walPVC")
	})
	t.Run("A08 database conflict and gaps", func(t *testing.T) {
		p, l := pending, original
		p.database, p.version = "db-b", ""
		l.database, l.originalIntent = "db-b", ""
		checkDecision(t, read(&p, original), recovery.Conflicting, "reconcile-conflict", "compare protected request", "changed.progress.database,missing.version")
		checkDecision(t, read(&pending, l), recovery.Conflicting, "reconcile-conflict", "compare ledger", "changed.ledger.database,missing.attribution")
		checkDecision(t, read(nil, l), recovery.Conflicting, "reconcile-conflict", "compare ledger", "changed.ledger.database,missing.attribution,missing.progress")
		checkDecision(t, read(&p, l), recovery.Conflicting, "reconcile-conflict", "compare protected request", "changed.ledger.database,changed.progress.database,missing.attribution,missing.version")
	})
	t.Run("A08 disagreeing commits without retained attempt", func(t *testing.T) {
		w := reviewed
		w.attempt = ""
		for _, batch := range [][]ledger{{original, changed}, {changed, original, changed}} {
			checkDecision(t, readMigration(want, w, history{}, "rv-7", &pending, batch...), recovery.Conflicting, "reconcile-conflict", "compare ledger", "changed.attempt,missing.attempt")
		}
		for _, batch := range [][]ledger{{original}, {original, original}} {
			checkDecision(t, readMigration(want, w, history{}, "rv-7", &pending, batch...), recovery.Inconclusive, "recover-evidence", "read transaction attribution", "missing.attempt")
		}
		if got := read(&pending, original); got != checks.success {
			t.Fatal(got)
		}
	})
	t.Run("A08 contradictory request and ledger without reviewed database", func(t *testing.T) {
		w, l := reviewed, original
		w.database, l.database = "", "db-b"
		checkDecision(t, readMigration(want, w, history{}, "rv-7", &pending, l), recovery.Conflicting, "reconcile-conflict", "compare ledger", "changed.ledger.database,missing.ledger.database")
		checkDecision(t, readMigration(want, w, history{}, "rv-7", &pending, original), recovery.Inconclusive, "recover-evidence", "read transaction attribution", "missing.ledger.database")
	})
	t.Run("A08 inconsistent protected and committed intent without retained intent", func(t *testing.T) {
		w, l := reviewed, original
		w.originalIntent, l.originalIntent = "", "intent-b"
		checkDecision(t, readMigration(want, w, history{}, "rv-7", &pending, l), recovery.Conflicting, "reconcile-conflict", "compare ledger", "changed.attribution,missing.attribution,missing.intent")
	})
	t.Run("A08 reply contradicts release without reviewed database", func(t *testing.T) {
		w, ack := reviewed, checks.ack
		w.database, ack.Target = "", "db-b"
		checkDecision(t, readMigration(want, w, history{ack: &ack}, "rv-7", &pending), recovery.Conflicting, "reconcile-conflict", "compare ledger", "ack-only,changed.ledger.database,interrupted,missing.ledger.database")
	})
	t.Run("A08 reply contradicts reviewed request without release request", func(t *testing.T) {
		request, ack := want, original.binding()
		request.request = ""
		ack.RequestDigest = "request-b"
		for _, p := range []*progress{nil, &pending} {
			got := readMigration(request, reviewed, history{ack: &ack}, "rv-7", p)
			reasons := "ack-only,changed.ack,interrupted,missing.request,missing.transaction.request"
			if p == nil {
				reasons = "ack-only,changed.ack,interrupted,missing.progress,missing.request,missing.transaction.request"
			}
			checkDecision(t, got, recovery.Conflicting, "reconcile-conflict", "compare ledger", reasons)
			if got.request != "" {
				t.Fatal("inferred missing protected request")
			}
		}
		ack.RequestDigest = "request-a"
		checkDecision(t, readMigration(request, reviewed, history{ack: &ack}, "rv-7", &pending), recovery.Inconclusive, "recover-evidence", "read transaction attribution", "ack-only,interrupted,missing.request,missing.transaction.request")
		different := reviewed
		different.request = "request-b"
		checkDecision(t, readMigration(want, different, history{ack: &ack}, "rv-7", &pending), recovery.Conflicting, "reconcile-conflict", "compare ledger", "ack-only,changed.ack,changed.transaction.request,interrupted")
		if got := readMigration(want, reviewed, history{ack: &ack}, "rv-7", &pending, original); got != checks.success {
			t.Fatal(got)
		}
	})
	t.Run("A11 expired approval", func(t *testing.T) {
		p := pending
		p.approvedReplacement = false
		checkDecision(t, read(&p, original), recovery.Matching, "reestablish-authority", "verify takeover", "stale.approval")
	})
	t.Run("A12 replacement preserves original", func(t *testing.T) {
		p := pending
		p.replacement = "attempt-c"
		if got := read(&p, original); got != checks.success {
			t.Fatal(got)
		}
		checkDecision(t, read(&p, changed), recovery.Conflicting, "reconcile-conflict", "compare ledger", "changed.attempt")
	})
	t.Run("A13 takeover incomplete", func(t *testing.T) {
		p := pending
		p.prepared, p.launchClosed = false, false
		checkDecision(t, read(&p, original), recovery.Matching, "reestablish-authority", "verify takeover", "launch.open,prepared")
	})
	other, incomplete, terminal := pending, pending, pending
	other.pending, incomplete.completed, terminal.active = "activation", "", false
	for _, tc := range []struct {
		name             string
		snapshot         progress
		version, reasons string
		reread           bool
	}{
		{"pending current", pending, "rv-7", "", false},
		{"pending drift", pending, "rv-8", "stale.version", true},
		{"pending unversioned", pending, "", "missing.version", true},
		{"other current", other, "rv-7", "phase.pending", false},
		{"other drift", other, "rv-8", "phase.pending,stale.version", true},
		{"other unversioned", other, "", "missing.version,phase.pending", true},
		{"prefix current", incomplete, "rv-7", "phase.prefix", false},
		{"prefix drift", incomplete, "rv-8", "phase.prefix,stale.version", true},
		{"prefix unversioned", incomplete, "", "missing.version,phase.prefix", true},
		{"terminal current", terminal, "rv-7", "terminal", false},
		{"terminal drift", terminal, "rv-8", "stale.version,terminal", false},
		{"terminal unversioned", terminal, "", "missing.version,terminal", false},
	} {
		t.Run("A14 "+tc.name, func(t *testing.T) {
			p := tc.snapshot
			p.version = tc.version
			before := p
			got := read(&p, original)
			if p != before || got.attempt != "attempt-a" || got.effect != "migration-a" {
				t.Fatalf("changed progress or attribution: %+v", got)
			}
			switch {
			case tc.reread:
				checkDecision(t, got, recovery.Matching, "recover-evidence", "read protected progress", tc.reasons)
			case tc.reasons != "":
				checkDecision(t, got, recovery.Matching, "hold", "compare protected request", tc.reasons)
			case got != checks.success:
				t.Fatal(got)
			}
			if restored := read(&pending, original); restored != checks.success {
				t.Fatal(restored)
			}
		})
	}
	t.Run("A14 conflict before stale phase", func(t *testing.T) {
		p := other
		p.database, p.version = "db-b", "rv-8"
		checkDecision(t, read(&p, original), recovery.Conflicting, "reconcile-conflict", "compare protected request", "changed.progress.database,phase.pending,stale.version")
	})
	t.Run("A14 progress invalidation", func(t *testing.T) {
		p := pending
		p.version = "rv-8"
		checkDecision(t, read(&p, original), recovery.Matching, "recover-evidence", "read protected progress", "stale.version")
		checkDecision(t, read(nil, original), recovery.Matching, "recover-evidence", "read protected progress", "missing.progress")
		p = pending
		p.active = false
		checkDecision(t, read(&p, original), recovery.Matching, "hold", "compare protected request", "terminal")
		checkDecision(t, readMigration(want, reviewed, history{negative: true, unsent: true, writersExcluded: true}, "rv-7", &p), recovery.Missing, "hold", "compare protected request", "absent,terminal")
		p = pending
		p.request = "request-b"
		checkDecision(t, read(&p, original), recovery.Conflicting, "reconcile-conflict", "compare protected request", "changed.request")
	})
}
