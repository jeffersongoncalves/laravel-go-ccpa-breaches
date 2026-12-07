// Package ccpabreaches is California data breach notices (Cal. Civ. Code §1798.82) for Laravel
// for Go: register a breach of the security of the system, assess whether residents must be told,
// notify them "in the most expedient time possible" by a target you set (California fixes no
// number of days), hold the notice while law enforcement asks (§1798.82(c)), send the Attorney
// General a sample above 500 residents (§1798.82(f)), build the notice in the statutory format
// (§1798.82(d)(1)) and list what's overdue (ccpa:breaches-overdue).
package ccpabreaches

import (
	"context"
	"fmt"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

// Breach is a breach of the security of the system (§1798.82(g)).
type Breach struct {
	ID           int64
	Title        string
	WhatHappened *string
	OccurredAt   *time.Time
	DiscoveredAt time.Time
	// DueAt is your own target; nil when the target is off.
	DueAt *time.Time
	// DataCategories is what information was involved (§1798.82(h)).
	DataCategories *db.JSON[[]string]
	// AffectedResidents are California residents.
	AffectedResidents *int64
	Encrypted         bool
	// NotificationRequired is nil while not assessed.
	NotificationRequired      *bool
	Assessment                *string
	WhatWeAreDoing            *string
	WhatYouCanDo              *string
	LawEnforcementDelay       *string
	ResidentsNotifiedAt       *time.Time
	SubstituteNotice          bool
	AttorneyGeneralNotifiedAt *time.Time
	AttorneyGeneralReference  *string
	ClosedAt                  *time.Time
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

func (Breach) TableName() string { return "ccpa_breaches" }

// OwesResidentNotice reports an open breach not assessed yet, or assessed as requiring a notice,
// with the residents not told.
func (b Breach) OwesResidentNotice() bool {
	return b.ClosedAt == nil && (b.NotificationRequired == nil || *b.NotificationRequired) && b.ResidentsNotifiedAt == nil
}

// IsOverdue reports a resident notice past your target, not delayed by law enforcement
// (§1798.82(c)).
func (b Breach) IsOverdue() bool {
	return b.OwesResidentNotice() && b.LawEnforcementDelay == nil && b.DueAt != nil && b.DueAt.Before(time.Now())
}

// Categories are the categories involved.
func (b Breach) Categories() []string {
	if b.DataCategories == nil {
		return nil
	}
	return b.DataCategories.V
}

// Details are the optional details of a new breach.
type Details struct {
	WhatHappened      string
	OccurredAt        *time.Time
	DataCategories    []string
	AffectedResidents *int64
	Encrypted         bool
	WhatWeAreDoing    string
	WhatYouCanDo      string
}

// Config is from CCPA_BREACHES_*.
type Config struct {
	// TargetDays: CCPA_BREACHES_TARGET_DAYS, default 30; 0 turns the target and the overdue
	// alerts off.
	TargetDays int
	// AttorneyGeneralThreshold: CCPA_BREACHES_ATTORNEY_GENERAL_THRESHOLD, default 500
	// (§1798.82(f)): more residents than this owe the Attorney General a sample.
	AttorneyGeneralThreshold int64
}

// DefaultConfig is a 30-day target and the 500 residents of §1798.82(f).
func DefaultConfig() Config { return Config{TargetDays: 30, AttorneyGeneralThreshold: 500} }

// Package registers the ccpa_breaches migration and ccpa:breaches-overdue.
type Package struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. configure runs after the env vars.
func New(configure ...func(cfg *Config)) *Package {
	p := &Package{configure: configure, config: DefaultConfig()}
	for _, c := range configure {
		c(&p.config)
	}
	return p
}

// Register reads CCPA_BREACHES_*, adds the migration, the command and the service.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := DefaultConfig()
	cfg.TargetDays = env.Int("CCPA_BREACHES_TARGET_DAYS", cfg.TargetDays)
	cfg.AttorneyGeneralThreshold = int64(env.Int("CCPA_BREACHES_ATTORNEY_GENERAL_THRESHOLD", int(cfg.AttorneyGeneralThreshold)))
	for _, c := range p.configure {
		c(&cfg)
	}
	p.config = cfg
	app.Services(p)
	app.Migrations(Migrations...)
	app.Commands(OverdueCommand{})
	return nil
}

// From resolves the registered service.
func From(ctx context.Context) *Package { return laravel.ServicesOf[*Package](ctx) }

// OwesAttorneyGeneralNotice reports a breach requiring notice with more than
// AttorneyGeneralThreshold residents and no sample submitted to the Attorney General
// (§1798.82(f)).
func (p *Package) OwesAttorneyGeneralNotice(b Breach) bool {
	return b.ClosedAt == nil && b.NotificationRequired != nil && *b.NotificationRequired &&
		b.AffectedResidents != nil && *b.AffectedResidents > p.config.AttorneyGeneralThreshold &&
		b.AttorneyGeneralNotifiedAt == nil
}

// Times are stored in UTC, so the queries compare like with like.
func at(ctx context.Context, t *time.Time) time.Time {
	if t == nil {
		return date.Now(ctx).UTC()
	}
	return t.UTC()
}

// Open registers a breach; discoveredAt nil = now. The target date counts from it.
func (p *Package) Open(ctx context.Context, title string, discoveredAt *time.Time, details Details) (Breach, error) {
	discovered := at(ctx, discoveredAt)
	b := Breach{Title: title, WhatHappened: opt(details.WhatHappened), DiscoveredAt: discovered,
		AffectedResidents: details.AffectedResidents, Encrypted: details.Encrypted,
		WhatWeAreDoing: opt(details.WhatWeAreDoing), WhatYouCanDo: opt(details.WhatYouCanDo)}
	if p.config.TargetDays > 0 {
		due := discovered.AddDate(0, 0, p.config.TargetDays)
		b.DueAt = &due
	}
	if details.OccurredAt != nil {
		occurred := details.OccurredAt.UTC()
		b.OccurredAt = &occurred
	}
	if details.DataCategories != nil {
		categories := db.NewJSON(details.DataCategories)
		b.DataCategories = &categories
	}
	err := model.Create(ctx, &b)
	return b, err
}

// Assess records whether residents must be told: unencrypted personal information as defined in
// §1798.82(h), or encrypted data with its key, was (reasonably believed to be) acquired by an
// unauthorized person. The reasoning goes in assessment (kept when empty).
func (p *Package) Assess(ctx context.Context, b *Breach, notificationRequired bool, assessment string) error {
	kept := b.Assessment
	if assessment != "" {
		kept = &assessment
	}
	return model.Update(ctx, b, db.Values{"notification_required": notificationRequired, "assessment": kept})
}

// DelayForLawEnforcement records that law enforcement determined notifying would impede a
// criminal investigation (§1798.82(c)): no overdue alert until residents are told.
func (p *Package) DelayForLawEnforcement(ctx context.Context, b *Breach, reason string) error {
	return model.Update(ctx, b, db.Values{"law_enforcement_delay": reason})
}

// NotifyResidents records that residents were told (at nil = now); substitute for a substitute
// notice (email, website, statewide media) where §1798.82(j) allows it.
func (p *Package) NotifyResidents(ctx context.Context, b *Breach, at_ *time.Time, substitute bool) error {
	return model.Update(ctx, b, db.Values{"residents_notified_at": at(ctx, at_), "substitute_notice": substitute})
}

// NotifyAttorneyGeneral records that a sample copy of the notice was submitted to the Attorney
// General (§1798.82(f)); at nil = now.
func (p *Package) NotifyAttorneyGeneral(ctx context.Context, b *Breach, reference string, at_ *time.Time) error {
	return model.Update(ctx, b, db.Values{"attorney_general_notified_at": at(ctx, at_), "attorney_general_reference": opt(reference)})
}

// Close closes the breach; it must be assessed and owe no notice.
func (p *Package) Close(ctx context.Context, b *Breach) error {
	if b.NotificationRequired == nil {
		return fmt.Errorf("ccpabreaches: assess breach [%d] before closing it", b.ID)
	}
	if b.OwesResidentNotice() || p.OwesAttorneyGeneralNotice(*b) {
		return fmt.Errorf("ccpabreaches: breach [%d] still owes a notice", b.ID)
	}
	return model.Update(ctx, b, db.Values{"closed_at": at(ctx, nil)})
}

// Section is a heading of the notice and its text.
type Section struct{ Heading, Text string }

// Notice is the notice in the format of §1798.82(d)(1): the title "Notice of Data Breach", then
// these headings in this order, each with its text.
func Notice(b Breach, contact string) []Section {
	return []Section{
		{"title", "Notice of Data Breach"},
		{"What Happened?", deref(b.WhatHappened)},
		{"What Information Was Involved?", strings.Join(b.Categories(), ", ")},
		{"What We Are Doing.", deref(b.WhatWeAreDoing)},
		{"What You Can Do.", deref(b.WhatYouCanDo)},
		{"For More Information.", contact},
	}
}

func mayOweResidents(q *model.Builder[Breach]) *model.Builder[Breach] {
	return q.WhereNull("notification_required").OrWhere("notification_required", "=", true)
}

// Pending returns the open breaches still owing the residents' or the Attorney General's notice.
func (p *Package) Pending(ctx context.Context) ([]Breach, error) {
	return model.Query[Breach]().WhereNull("closed_at").
		WhereGroup(func(q *model.Builder[Breach]) *model.Builder[Breach] {
			return q.WhereGroup(func(q *model.Builder[Breach]) *model.Builder[Breach] {
				return q.WhereNull("residents_notified_at").WhereGroup(mayOweResidents)
			}).OrWhereGroup(func(q *model.Builder[Breach]) *model.Builder[Breach] {
				return q.Where("notification_required", "=", true).
					Where("affected_residents", ">", p.config.AttorneyGeneralThreshold).
					WhereNull("attorney_general_notified_at")
			})
		}).OrderBy("id").Get(ctx)
}

// Overdue returns the breaches whose residents weren't told by your target, without a law
// enforcement delay.
func Overdue(ctx context.Context) ([]Breach, error) {
	return model.Query[Breach]().WhereNull("closed_at").WhereNull("residents_notified_at").
		WhereNull("law_enforcement_delay").WhereGroup(mayOweResidents).
		WhereNotNull("due_at").Where("due_at", "<", at(ctx, nil)).OrderBy("id").Get(ctx)
}

// OverdueCommand is ccpa:breaches-overdue.
type OverdueCommand struct{}

func (OverdueCommand) Name() string { return "ccpa:breaches-overdue" }
func (OverdueCommand) Description() string {
	return "List breaches whose residents were not notified by your target date"
}
func (OverdueCommand) Run(ctx context.Context, out *console.Console) error {
	breaches, err := Overdue(ctx)
	if err != nil {
		return err
	}
	if len(breaches) == 0 {
		out.Line("No overdue breaches.")
		return nil
	}
	for _, b := range breaches {
		out.Linef("#%d %s", b.ID, b.Title)
	}
	out.Linef("%d breach(es) past your notification target.", len(breaches))
	return nil
}

// Migrations creates ccpa_breaches; Register adds it.
var Migrations = []db.Migration{{Name: "2026_12_07_200000_create_ccpa_breaches_table", Run: func(ctx context.Context) error {
	return schema.Create(ctx, "ccpa_breaches", func(t *schema.Blueprint) {
		t.ID()
		t.String("title")
		t.Text("what_happened").Nullable()
		t.Timestamp("occurred_at").Nullable()
		t.Timestamp("discovered_at")
		t.Timestamp("due_at").Nullable().Index()
		t.JSON("data_categories").Nullable()
		t.BigInteger("affected_residents").Nullable()
		t.Boolean("encrypted").Default(false)
		t.Boolean("notification_required").Nullable()
		t.Text("assessment").Nullable()
		t.Text("what_we_are_doing").Nullable()
		t.Text("what_you_can_do").Nullable()
		t.Text("law_enforcement_delay").Nullable()
		t.Timestamp("residents_notified_at").Nullable()
		t.Boolean("substitute_notice").Default(false)
		t.Timestamp("attorney_general_notified_at").Nullable()
		t.String("attorney_general_reference").Nullable()
		t.Timestamp("closed_at").Nullable()
		t.Timestamps()
	})
}}}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
