package ccpabreaches_test

import (
	"context"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	"github.com/jeffersongoncalves/laravel-go-ccpa-breaches"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func at(value string) time.Time { return must(time.Parse(time.RFC3339, value)) }

func newApp(t *testing.T, env map[string]string) (*laraveltest.Client, context.Context, *ccpabreaches.Package) {
	env["DATABASE_URL"] = "sqlite::memory:"
	client := laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{ccpabreaches.New()},
	}, laraveltest.Env(env), laraveltest.RefreshDatabase)
	ctx := client.Context()
	return client, ctx, ccpabreaches.From(ctx)
}

func TestTargetLawEnforcementDelayAndAttorneyGeneralSample(t *testing.T) {
	client, ctx, breaches := newApp(t, map[string]string{})
	residents := int64(800)
	discovered := at("2026-01-05T10:00:00Z")
	breach := must(breaches.Open(ctx, "Stolen laptop", &discovered, ccpabreaches.Details{
		WhatHappened:      "A laptop was stolen.",
		DataCategories:    []string{"name", "Social Security number"},
		AffectedResidents: &residents,
		WhatWeAreDoing:    "Remote wipe.",
		WhatYouCanDo:      "Freeze your credit.",
	}))
	if breach.DueAt == nil || !breach.DueAt.Equal(at("2026-02-04T10:00:00Z")) {
		t.Fatalf("due = %v, want 30 days", breach.DueAt)
	}
	if !breach.IsOverdue() || len(must(ccpabreaches.Overdue(ctx))) != 1 {
		t.Fatal("overdue")
	}
	client.Command("ccpa:breaches-overdue").AssertSuccessful().
		AssertOutputContains("1 breach(es) past your notification target.")
	if breaches.Close(ctx, &breach) == nil {
		t.Error("not assessed")
	}

	ok(t, breaches.DelayForLawEnforcement(ctx, &breach, "Police investigation"))
	if len(must(ccpabreaches.Overdue(ctx))) != 0 {
		t.Error("delayed by law enforcement")
	}

	ok(t, breaches.Assess(ctx, &breach, true, "Unencrypted SSNs"))
	ok(t, breaches.NotifyResidents(ctx, &breach, nil, false))
	if !breaches.OwesAttorneyGeneralNotice(breach) || len(must(breaches.Pending(ctx))) != 1 {
		t.Error("more than 500 owes the AG sample")
	}
	if breaches.Close(ctx, &breach) == nil {
		t.Error("owes the AG sample")
	}
	ok(t, breaches.NotifyAttorneyGeneral(ctx, &breach, "AG-1", nil))
	if len(must(breaches.Pending(ctx))) != 0 {
		t.Error("nothing pending")
	}
	ok(t, breaches.Close(ctx, &breach))

	notice := ccpabreaches.Notice(breach, "privacy@example.com")
	if notice[0].Text != "Notice of Data Breach" || notice[2].Heading != "What Information Was Involved?" ||
		notice[2].Text != "name, Social Security number" || notice[5].Text != "privacy@example.com" {
		t.Errorf("notice = %v", notice)
	}

	minor := must(breaches.Open(ctx, "Encrypted backup lost", nil, ccpabreaches.Details{}))
	if len(must(breaches.Pending(ctx))) != 1 {
		t.Error("not assessed yet")
	}
	ok(t, breaches.Assess(ctx, &minor, false, "Encrypted, key safe"))
	if minor.OwesResidentNotice() || len(must(breaches.Pending(ctx))) != 0 {
		t.Error("no notice required")
	}
	ok(t, breaches.Close(ctx, &minor))
}

func TestZeroTargetTurnsTheAlertsOff(t *testing.T) {
	client, ctx, breaches := newApp(t, map[string]string{"CCPA_BREACHES_TARGET_DAYS": "0"})
	discovered := at("2026-01-05T10:00:00Z")
	breach := must(breaches.Open(ctx, "Lost drive", &discovered, ccpabreaches.Details{}))
	if breach.DueAt != nil || breach.IsOverdue() {
		t.Errorf("due = %v", breach.DueAt)
	}
	client.Command("ccpa:breaches-overdue").AssertSuccessful().AssertOutputContains("No overdue breaches.")
}
