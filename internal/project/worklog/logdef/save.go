package logdef

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
)

const (
	maxName        = 80
	maxDescription = 500
	maxFields      = 40
	maxTold        = 100
)

// errAdmin refuses a change of a logbook by anyone but an administrator.
var errAdmin = fmt.Errorf("logbooks are defined by administrators: %w", attribute.ErrNotAllowed)

// Input is a logbook as it is saved, with its fields in order.
type Input struct {
	Label        string   `json:"label" example:"Time"`
	Description  string   `json:"description"`
	On           []string `json:"on"`
	EveryProject bool     `json:"every_project"`
	Others       string   `json:"others" example:"leads"`
	Fields       []Field  `json:"fields"`
	Budget       *Budget  `json:"budget"`
}

// Field is a field as it is saved. One without a key is new.
type Field struct {
	attribute.Attribute
	// Merge is the options that become others as the field is saved.
	Merge []attribute.Merging `json:"merge,omitempty"`
}

// Save adds a logbook, or changes the one key names. accepted says the
// administrator has seen the names that look like ones in use.
//
// The logbook, its fields and their options are one change: either all of it is
// saved or none. A field left out is deleted when no entry holds it, and
// retired otherwise.
func (s *Service) Save(ctx context.Context, who attribute.Who, key string, in Input, accepted bool) (*Log, error) {
	if !who.Admin {
		return nil, errAdmin
	}
	if err := normalize(&in); err != nil {
		return nil, err
	}
	var out *Log
	err := s.within(ctx, func(tx *sql.Tx) error {
		// Two administrators saving at once follow each other, so the second
		// reads the names the first one took.
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('project_logs', 0))`); err != nil {
			return fmt.Errorf("hold the logbooks: %w", err)
		}
		store := attrstore.Logs(s.DB).In(tx)
		c := &saving{tx: tx, who: who, in: in, store: store, groups: &attribute.Service{Repo: store, Logs: true}, plain: attrstore.New(s.DB).In(tx)}
		if err := c.run(ctx, key); err != nil {
			return err
		}
		if len(c.alike) > 0 && !accepted {
			return &attribute.AlikeError{Names: c.alike}
		}
		var err error
		out, err = c.saved(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.record(ctx, who, "save_log", detail(out))
	return out, nil
}

// detail is a logbook as the audit log keeps it: names and settings, never a value.
func detail(l *Log) map[string]any {
	fields := make([]string, 0, len(l.Fields))
	for _, f := range l.Fields {
		fields = append(fields, f.Key)
	}
	out := map[string]any{"log": l.Key, "label": l.Label, "on": l.On, "every_project": l.EveryProject, "others": l.Others, "fields": fields}
	if l.Budget != nil {
		out["budget"], out["tell"] = l.Budget.Attribute, l.Budget.Tell
	}
	return out
}

func (s *Service) record(ctx context.Context, who attribute.Who, action string, detail map[string]any) {
	if s.Record != nil {
		s.Record(ctx, who, action, detail)
	}
}

func (s *Service) within(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // committed below
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// normalize checks what is sent before anything is written, in the words of a
// logbook: the checks after it are an attribute's.
func normalize(in *Input) error {
	in.Label, in.Description = strings.TrimSpace(in.Label), strings.TrimSpace(in.Description)
	if err := named("a logbook's name", in.Label); err != nil {
		return err
	}
	if len([]rune(in.Description)) > maxDescription {
		return refused("a logbook's description is at most %d characters", maxDescription)
	}
	in.On = slices.DeleteFunc(slices.Clone(On), func(k string) bool { return !slices.Contains(in.On, k) })
	if len(in.On) == 0 {
		return refused("choose what entries are recorded on: projects, epics or work items")
	}
	if in.Others == "" {
		in.Others = Leads
	}
	if in.Others != Leads && in.Others != Members {
		return refused("who records for others is leads or members")
	}
	if err := told(in.Budget); err != nil {
		return err
	}
	return fields(in)
}

// told puts the percentages a budget is told at in order, each once.
func told(b *Budget) error {
	if b == nil || b.Tell == nil {
		return nil
	}
	tell := slices.Clone(b.Tell)
	slices.Sort(tell)
	if len(tell) > 0 && (tell[0] < 1 || tell[len(tell)-1] > maxTold) {
		return refused("people are told of a budget at percentages from 1 to %d", maxTold)
	}
	b.Tell = slices.Compact(tell)
	return nil
}

func fields(in *Input) error {
	used := map[string]bool{}
	inUse := 0
	in.Fields = slices.Clone(in.Fields)
	for i := range in.Fields {
		f := &in.Fields[i]
		f.Options = slices.Clone(f.Options)
		f.Label, f.ShowInLists = strings.TrimSpace(f.Label), false
		if err := named("a field's name", f.Label); err != nil {
			return err
		}
		if !slices.Contains(attribute.Types, f.Type) {
			return refused("%s: a field's type is one of %s", f.Label, strings.Join(attribute.Types, ", "))
		}
		if f.Multiple {
			return refused("%s: a field of a logbook holds one value", f.Label)
		}
		if f.Retired {
			continue
		}
		inUse++
		if used[strings.ToLower(f.Label)] {
			return refused("two fields are called %s", f.Label)
		}
		used[strings.ToLower(f.Label)] = true
	}
	if inUse == 0 {
		return refused("a logbook needs at least one field")
	}
	if inUse > maxFields {
		return refused("a logbook has at most %d fields", maxFields)
	}
	return nil
}

func named(what, label string) error {
	if n := len([]rune(label)); n == 0 || n > maxName {
		return refused("%s is 1 to %d characters", what, maxName)
	}
	if !strings.ContainsFunc(label, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return refused("%s has a letter or a digit in it", what)
	}
	return nil
}

// saving is one logbook being saved in tx.
type saving struct {
	tx     *sql.Tx
	who    attribute.Who
	in     Input
	store  *attrstore.Store
	groups *attribute.Service
	// plain is the store of the attributes a logbook can be compared with.
	plain *attrstore.Store
	alike []attribute.Alike
	// was is the logbook before the change, without an id for a new one, and now
	// the same after its own fields were written.
	was, now attribute.Group
}

func (c *saving) run(ctx context.Context, key string) error {
	if err := c.head(ctx, key); err != nil {
		return err
	}
	// The version a page began from was compared with the logbook above; what
	// follows is part of the same change.
	ctx = basedon.Without(ctx)
	for i := range c.in.Fields {
		if err := c.field(ctx, &c.in.Fields[i]); err != nil {
			return err
		}
	}
	if err := c.leftOut(ctx); err != nil {
		return err
	}
	if err := c.order(ctx); err != nil {
		return err
	}
	return c.settings(ctx)
}

// head writes the logbook's own name and description. A logbook that is there is held
// first, so no entry is written to it until the change is made.
func (c *saving) head(ctx context.Context, key string) error {
	if key != "" {
		g, err := groupNamed(ctx, c.store, key)
		if err != nil {
			return err
		}
		if err := attrstore.HoldLog(ctx, c.tx, g.ID); err != nil {
			return err
		}
		c.was = *g
	}
	g := attribute.Group{Key: key, Label: c.in.Label, Description: c.in.Description, Visibility: attribute.Readers, Kinds: []string{attribute.KindLogEntry}}
	saved, err := c.groups.SaveGroup(ctx, c.who, g, false)
	if c.sawAlike(err, "") {
		saved, err = c.groups.SaveGroup(ctx, c.who, g, true)
	}
	if err != nil {
		return err
	}
	c.now = *saved
	return nil
}

func groupNamed(ctx context.Context, store *attrstore.Store, key string) (*attribute.Group, error) {
	groups, err := store.Groups(ctx)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(groups, func(g attribute.Group) bool { return g.Key == key })
	if at < 0 {
		return nil, ErrNotFound
	}
	return &groups[at], nil
}

// sawAlike keeps the names an error says are alike, to be asked about once for
// the whole logbook, and reports whether it was one. A field is alike only another
// of its own logbook, in: two logbooks with a field called Hours are nothing to ask
// about.
func (c *saving) sawAlike(err error, in string) bool {
	var alike *attribute.AlikeError
	if !errors.As(err, &alike) {
		return false
	}
	for _, n := range alike.Names {
		if in == "" || n.Group == in {
			c.alike = append(c.alike, n)
		}
	}
	return true
}

// field saves one field, and gives a new one its key.
func (c *saving) field(ctx context.Context, f *Field) error {
	if f.Key != "" {
		at := slices.IndexFunc(c.was.Attributes, func(a attribute.Attribute) bool { return a.Key == f.Key })
		if at < 0 {
			return refused("%s has no field by the name %s", c.now.Label, f.Label)
		}
		if len(f.Merge) == 0 && unchanged(&c.was.Attributes[at], &f.Attribute) {
			return nil
		}
	}
	saved, err := c.groups.SaveAttribute(ctx, c.who, c.now.Key, f.Attribute, f.Merge)
	if c.sawAlike(err, c.now.Label) {
		saved, err = c.groups.SaveConfirmed(ctx, c.who, c.now.Key, f.Attribute, f.Merge)
	}
	if err != nil {
		return err
	}
	f.Key = saved.Key
	return nil
}

// unchanged reports whether a field is sent as it is.
func unchanged(now, sent *attribute.Attribute) bool {
	return now.Label == sent.Label && now.Help == sent.Help && now.Type == sent.Type && now.Visibility == sent.Visibility &&
		now.Required == sent.Required && now.Unit == sent.Unit && now.Currency == sent.Currency && now.Retired == sent.Retired &&
		slices.EqualFunc(now.Options, sent.Options, sameOption)
}

func sameOption(a, b attribute.Option) bool {
	return a.Key == b.Key && a.Label == b.Label && a.Retired == b.Retired && slices.Equal(a.Aliases, b.Aliases)
}

// leftOut deletes each field the save leaves out that no entry holds, and
// retires the others: what was recorded stays with the entries.
func (c *saving) leftOut(ctx context.Context) error {
	for i := range c.was.Attributes {
		a := c.was.Attributes[i]
		if slices.ContainsFunc(c.in.Fields, func(f Field) bool { return f.Key == a.Key }) {
			continue
		}
		gone, err := attrstore.DropField(ctx, c.tx, c.was.ID, a.ID, c.who.Email)
		if err != nil {
			return err
		}
		if gone || a.Retired {
			continue
		}
		a.Retired = true
		if _, err := c.groups.SaveConfirmed(ctx, c.who, c.now.Key, a, nil); err != nil {
			return err
		}
	}
	return nil
}

func (c *saving) order(ctx context.Context) error {
	keys := make([]string, 0, len(c.in.Fields))
	for _, f := range c.in.Fields {
		keys = append(keys, f.Key)
	}
	was := make([]string, 0, len(c.was.Attributes))
	for _, a := range c.was.Attributes {
		was = append(was, a.Key)
	}
	if slices.Equal(keys, was) {
		return nil
	}
	return c.groups.OrderAttributes(ctx, c.who, c.now.Key, keys)
}

// settings writes what a logbook has beside its fields.
func (c *saving) settings(ctx context.Context) error {
	fields, err := c.group(ctx)
	if err != nil {
		return err
	}
	field, of, err := c.budget(ctx, fields)
	if err != nil {
		return err
	}
	var changed pq.StringArray
	var tell any
	if b := c.in.Budget; b != nil && b.Tell != nil {
		tell = pq.Array(b.Tell)
	}
	err = c.tx.QueryRowContext(ctx, saveSQL, c.now.ID, pq.Array(c.in.On), c.in.EveryProject, c.in.Others, field, of, tell).Scan(&changed)
	if err != nil {
		return fmt.Errorf("save the logbook: %w", err)
	}
	if len(changed) == 0 || c.was.ID == "" {
		return nil
	}
	return attrstore.ChangedLog(ctx, c.tx, c.now.ID, c.who.Email, changed)
}

// saveSQL writes the settings of a logbook and answers the names of the ones that
// changed.
const saveSQL = `
	WITH prior AS (SELECT * FROM project_logs WHERE group_id = $1), written AS (
	    INSERT INTO project_logs (group_id, on_kinds, every_project, others, budget_field, budget_attribute, tell)
	    VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), COALESCE($7::integer[], (SELECT tell FROM prior), '{80,100}'))
	    ON CONFLICT (group_id) DO UPDATE SET on_kinds = EXCLUDED.on_kinds, every_project = EXCLUDED.every_project, others = EXCLUDED.others,
	           budget_field = EXCLUDED.budget_field, budget_attribute = EXCLUDED.budget_attribute, tell = EXCLUDED.tell
	    RETURNING *)
	SELECT array_remove(ARRAY[
	    CASE WHEN p.on_kinds IS DISTINCT FROM w.on_kinds THEN 'on' END,
	    CASE WHEN p.every_project IS DISTINCT FROM w.every_project THEN 'every_project' END,
	    CASE WHEN p.others IS DISTINCT FROM w.others THEN 'others' END,
	    CASE WHEN (p.budget_field, p.budget_attribute) IS DISTINCT FROM (w.budget_field, w.budget_attribute) THEN 'budget' END,
	    CASE WHEN p.tell IS DISTINCT FROM w.tell THEN 'tell' END], NULL)
	  FROM written w LEFT JOIN prior p ON TRUE`

// group is the logbook with its fields as they stand in the transaction.
func (c *saving) group(ctx context.Context) (*attribute.Group, error) {
	return groupNamed(ctx, c.store, c.now.Key)
}

// budget is the ids of the field and the attribute that are compared, "" for
// none.
func (c *saving) budget(ctx context.Context, g *attribute.Group) (field, of string, err error) {
	b := c.in.Budget
	if b == nil || (b.Field == "" && b.Attribute == "") {
		return "", "", nil
	}
	f, err := budgetField(g, b.Field)
	if err != nil {
		return "", "", err
	}
	groups, err := c.plain.Groups(ctx)
	if err != nil {
		return "", "", err
	}
	a := budgetAttribute(groups, b.Attribute)
	if a == nil {
		return "", "", refused("the budget is an attribute of a project, an epic or a work item that is a number, an amount of money or a length of time")
	}
	if !sameMeasure(f.Type, a.Type) {
		return "", "", refused("%s and %s are of different types, so they are not compared", f.Label, a.Label)
	}
	return f.ID, a.ID, nil
}

// budgetAttribute is the attribute named group.attribute, nil where there is
// none that a logbook can be compared with.
func budgetAttribute(groups []attribute.Group, named string) *attribute.Attribute {
	group, key, _ := strings.Cut(named, ".")
	at := slices.IndexFunc(groups, func(g attribute.Group) bool { return g.Key == group })
	if at < 0 {
		return nil
	}
	a := find(groups[at].Attributes, func(a *attribute.Attribute) bool { return a.Key == key })
	if a == nil || !connectable(&groups[at], a) {
		return nil
	}
	return a
}

// budgetField is the field that is compared: by its key, or by its name when it
// was made in the same save and the page had no key for it.
func budgetField(g *attribute.Group, named string) (*attribute.Attribute, error) {
	f := find(g.Attributes, func(a *attribute.Attribute) bool { return a.Key == named })
	if f == nil {
		f = find(g.Attributes, func(a *attribute.Attribute) bool {
			return !a.Retired && strings.EqualFold(a.Label, strings.TrimSpace(named))
		})
	}
	if f == nil || !Adds(f) {
		return nil, refused("the field compared with a budget is one that adds up: a number, an amount of money or a length of time")
	}
	return f, nil
}

func sameMeasure(field, of string) bool {
	number := []string{attribute.TypeNumber, attribute.TypeWhole}
	return field == of || (slices.Contains(number, field) && slices.Contains(number, of))
}

func (c *saving) saved(ctx context.Context) (*Log, error) {
	logs, err := read(ctx, c.tx, c.store.Groups)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(logs, func(l Log) bool { return l.ID == c.now.ID })
	if at < 0 {
		return nil, ErrNotFound
	}
	return &logs[at], nil
}

// Delete deletes a logbook without entries.
func (s *Service) Delete(ctx context.Context, who attribute.Who, key string) error {
	if !who.Admin {
		return errAdmin
	}
	var g *attribute.Group
	err := s.within(ctx, func(tx *sql.Tx) error {
		store := attrstore.Logs(s.DB).In(tx)
		var err error
		if g, err = groupNamed(ctx, store, key); err != nil {
			return err
		}
		if err := attrstore.HoldLog(ctx, tx, g.ID); err != nil {
			return err
		}
		var held int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM project_log_entries WHERE log_id = $1`, g.ID).Scan(&held); err != nil {
			return fmt.Errorf("count the entries of the logbook: %w", err)
		}
		if held > 0 {
			return &RefusedError{Conflict: true, Msg: g.Label + " has " + Entries(held) + ". A logbook is deleted once it has none."}
		}
		return (&attribute.Service{Repo: store, Logs: true}).DeleteGroup(ctx, who, key)
	})
	if err != nil {
		return err
	}
	s.record(ctx, who, "delete_log", map[string]any{"log": g.Key, "label": g.Label})
	return nil
}

// Entries is a number of entries in words.
func Entries(n int) string {
	if n == 1 {
		return "1 entry"
	}
	return fmt.Sprintf("%d entries", n)
}

// Turn turns a logbook on or off for a project and the ones below it that do not
// say otherwise. Whether by may is the caller's to check.
func (s *Service) Turn(ctx context.Context, by, project string, l *Log, on bool) error {
	if l.EveryProject {
		return refused("%s is on every project", l.Label)
	}
	action := projectevent.LogOff
	if on {
		action = projectevent.LogOn
	}
	to := attribute.Switch{Project: project, GroupID: l.ID, Kind: attribute.KindLogEntry, On: on}
	return attrstore.Logs(s.DB).Turn(ctx, to, by, func(ctx context.Context, tx *sql.Tx) error {
		return projectevent.Write(ctx, tx, projectevent.Event{
			Project: project, Actor: by, Action: action, SubjectKind: projectevent.SubjectGroup, SubjectID: l.ID,
		})
	})
}
