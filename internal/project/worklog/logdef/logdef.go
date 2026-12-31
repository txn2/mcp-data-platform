// Package logdef is the logbooks administrators define (#3712): what people record
// on projects, epics and work items, with the fields each entry has. A logbook is a
// group of attributes the store keeps apart from the others, so a field is
// checked, renamed, retired and merged by the rules of an attribute.
package logdef

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
)

// Who records for somebody else.
const (
	Leads   = "leads"
	Members = "members"
)

// On is what an entry can be recorded on, in the order it is offered.
var On = []string{attribute.KindProject, attribute.KindEpic, attribute.KindWorkItem}

// Summed are the types of field that add up. The rest are counted.
var Summed = []string{attribute.TypeDuration, attribute.TypeMoney, attribute.TypeNumber, attribute.TypeWhole}

// ErrNotFound is a logbook that does not exist, or that its reader sees nowhere.
var ErrNotFound = errors.New("no such logbook")

// RefusedError is a request the rules refuse, with the reason a person reads.
type RefusedError struct {
	Msg string
	// Conflict is a refusal of what the logbook is now, not of what was sent.
	Conflict bool
}

func (e *RefusedError) Error() string { return e.Msg }

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Log is one logbook with its fields.
type Log struct {
	ID          string `json:"-"`
	Key         string `json:"key" example:"time"`
	Label       string `json:"label" example:"Time"`
	Description string `json:"description" example:"Hours worked, by person and day"`
	// On is what an entry is recorded on: project, epic, work_item.
	On           []string `json:"on"`
	EveryProject bool     `json:"every_project"`
	// Others is who records for somebody else: leads or members.
	Others string                `json:"others" example:"leads"`
	Fields []attribute.Attribute `json:"fields"`
	// Budget is the field that is compared with an attribute, null for none.
	Budget   *Budget `json:"budget"`
	Position int     `json:"position"`
	// Entries is how many entries the logbook has, for administrators only.
	Entries *int `json:"entries,omitempty"`
	// Projects is, for a logbook that is not on every project, the ones the reader
	// opens where it is on.
	Projects []string `json:"projects,omitzero"`
}

// Budget connects a field of a logbook with an attribute of what is recorded on.
type Budget struct {
	Field string `json:"field" example:"hours"`
	// Attribute is the attribute as group.key.
	Attribute string `json:"attribute" example:"planning.estimate"`
	Label     string `json:"label" example:"Estimate"`
	// Tell is the percentages at which the project's Leads and whoever the item
	// is of are told (#3738), lowest first: none of them for nobody. A save that
	// leaves it out keeps what there is, 80 and 100 at first.
	Tell []int `json:"tell" example:"80,100"`
	// Group and Of are the attribute's definition, without its options.
	Group *attribute.Group     `json:"-"`
	Of    *attribute.Attribute `json:"-"`
}

// goalWords are what an administrator calls something to get to, not something
// to stay within. A logbook has no setting for it: the attribute's name says it.
var goalWords = regexp.MustCompile(`(?i)\b(goal|target)s?\b`)

// Goal reports whether the attribute is a goal, which is reached, and not a
// budget, which is used up.
func (b *Budget) Goal() bool { return goalWords.MatchString(b.Label) }

// Field is the field with a key, nil for none.
func (l *Log) Field(key string) *attribute.Attribute {
	return find(l.Fields, func(a *attribute.Attribute) bool { return a.Key == key })
}

// FieldByID is the field with an id, nil for none.
func (l *Log) FieldByID(id string) *attribute.Attribute {
	return find(l.Fields, func(a *attribute.Attribute) bool { return a.ID == id })
}

func find(fields []attribute.Attribute, is func(*attribute.Attribute) bool) *attribute.Attribute {
	for i := range fields {
		if is(&fields[i]) {
			return &fields[i]
		}
	}
	return nil
}

// Adds reports whether what entries hold for a field is added up.
func Adds(a *attribute.Attribute) bool { return !a.Retired && slices.Contains(Summed, a.Type) }

// ForLeads reports whether only a project's Leads read an attribute.
func ForLeads(a *attribute.Attribute) bool { return a.Visibility == attribute.Managers }

// Compares is the budget of an item of kind, nil when the logbook has none or the
// attribute is no longer in use.
func (l *Log) Compares(kind string) (*Budget, *attribute.Attribute) {
	b := l.Budget
	if b == nil || b.Of.Retired || !slices.Contains(b.Group.Kinds, kind) {
		return nil, nil
	}
	f := l.Field(b.Field)
	if f == nil || !Adds(f) || !sameMeasure(f.Type, b.Of.Type) {
		return nil, nil
	}
	return b, f
}

// Service reads and changes the logbooks.
type Service struct {
	DB *sql.DB
	// Record keeps a change in the audit log, by names alone; nil keeps none.
	Record func(ctx context.Context, who attribute.Who, action string, detail map[string]any)
}

// settingsSQL is what each logbook has beside its fields, with the attribute it is
// compared with.
const settingsSQL = `
	SELECT l.group_id, l.on_kinds, l.every_project, l.others, l.tell, COALESCE(f.key, ''),
	       COALESCE(a.id, ''), COALESCE(a.key, ''), COALESCE(a.label, ''), COALESCE(a.type, ''), COALESCE(a.unit, ''), COALESCE(a.visibility, ''), COALESCE(a.retired, FALSE),
	       COALESCE(g.id, ''), COALESCE(g.key, ''), COALESCE(g.label, ''), COALESCE(g.kinds, '{}'), COALESCE(g.every_project, FALSE), COALESCE(g.every_epic, FALSE), COALESCE(g.every_work_item, FALSE)
	  FROM project_logs l
	  LEFT JOIN attributes f ON f.id = l.budget_field
	  LEFT JOIN attributes a ON a.id = l.budget_attribute
	  LEFT JOIN attribute_groups g ON g.id = a.group_id`

// querier is a database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

func settings(ctx context.Context, db querier) (map[string]*Log, error) {
	rows, err := db.QueryContext(ctx, settingsSQL)
	if err != nil {
		return nil, fmt.Errorf("read the logbooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*Log{}
	for rows.Next() {
		var l Log
		var field string
		var tell pq.Int64Array
		var a attribute.Attribute
		var g attribute.Group
		if err := rows.Scan(&l.ID, pq.Array(&l.On), &l.EveryProject, &l.Others, &tell, &field,
			&a.ID, &a.Key, &a.Label, &a.Type, &a.Unit, &a.Visibility, &a.Retired,
			&g.ID, &g.Key, &g.Label, pq.Array(&g.Kinds), &g.EveryProject, &g.EveryEpic, &g.EveryWorkItem); err != nil {
			return nil, fmt.Errorf("read the logbooks: %w", err)
		}
		if field != "" && a.ID != "" {
			l.Budget = &Budget{Field: field, Attribute: g.Key + "." + a.Key, Label: a.Label, Group: &g, Of: &a, Tell: make([]int, 0, len(tell))}
			for _, p := range tell {
				l.Budget.Tell = append(l.Budget.Tell, int(p))
			}
		}
		out[l.ID] = &l
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the logbooks: %w", err)
	}
	return out, nil
}

// All is every logbook with its fields, retired ones included, in order. A
// deployment without logbooks answers after one short statement.
func (s *Service) All(ctx context.Context) ([]Log, error) {
	return read(ctx, s.DB, attrstore.Logs(s.DB).Groups)
}

func read(ctx context.Context, db querier, groups func(context.Context) ([]attribute.Group, error)) ([]Log, error) {
	set, err := settings(ctx, db)
	if err != nil || len(set) == 0 {
		return []Log{}, err
	}
	list, err := groups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Log, 0, len(list))
	for _, g := range list {
		l := set[g.ID]
		if l == nil {
			continue
		}
		l.Key, l.Label, l.Description, l.Fields, l.Position = g.Key, g.Label, g.Description, g.Attributes, g.Position
		out = append(out, *l)
	}
	return out, nil
}

// Where is which of the projects each logbook is on in, by the logbook's id.
func (s *Service) Where(ctx context.Context, logs []Log, projects []string) (map[string]map[string]bool, error) {
	chosen := map[string][]string{}
	if slices.ContainsFunc(logs, func(l Log) bool { return !l.EveryProject }) {
		var err error
		if chosen, err = attrstore.Logs(s.DB).LogsOn(ctx, projects); err != nil {
			return nil, err
		}
	}
	out := make(map[string]map[string]bool, len(logs))
	for _, l := range logs {
		in := chosen[l.ID]
		if l.EveryProject {
			in = projects
		}
		out[l.ID] = make(map[string]bool, len(in))
		for _, p := range in {
			out[l.ID][p] = true
		}
	}
	return out, nil
}

// Connectable is an attribute a field of a logbook can be compared with.
type Connectable struct {
	Attribute string `json:"attribute" example:"planning.estimate"`
	Label     string `json:"label" example:"Estimate"`
	// Group is the name of its group: two groups can have an attribute of the
	// same name.
	Group string `json:"group" example:"Planning"`
	Type  string `json:"type" example:"duration"`
}

// Settings is the logbooks as an administrator defines them, each with how many
// entries it has, and the attributes a logbook can be compared with.
func (s *Service) Settings(ctx context.Context, who attribute.Who) ([]Log, []Connectable, error) {
	if !who.Admin {
		return nil, nil, errAdmin
	}
	logs, err := s.All(ctx)
	if err != nil {
		return nil, nil, err
	}
	if len(logs) > 0 {
		if err := s.count(ctx, logs); err != nil {
			return nil, nil, err
		}
	}
	groups, err := attrstore.New(s.DB).Groups(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := []Connectable{}
	for i := range groups {
		for j := range groups[i].Attributes {
			if a := &groups[i].Attributes[j]; connectable(&groups[i], a) {
				out = append(out, Connectable{Attribute: groups[i].Key + "." + a.Key, Label: a.Label, Group: groups[i].Label, Type: a.Type})
			}
		}
	}
	return logs, out, nil
}

// connectable reports whether a logbook can be compared with an attribute: one of a
// project, an epic or a work item that adds up.
func connectable(g *attribute.Group, a *attribute.Attribute) bool {
	return !g.Builtin && Adds(a) && slices.ContainsFunc(g.Kinds, func(k string) bool { return slices.Contains(On, k) })
}

// count fills in how many entries each logbook, field and option has.
func (s *Service) count(ctx context.Context, logs []Log) error {
	n, err := attrstore.Logs(s.DB).Counts(ctx)
	if err != nil {
		return err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT log_id, COUNT(*) FROM project_log_entries GROUP BY log_id`)
	if err != nil {
		return fmt.Errorf("count the entries of logbooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	entries := map[string]int{}
	for rows.Next() {
		var id string
		var held int
		if err := rows.Scan(&id, &held); err != nil {
			return fmt.Errorf("count the entries of logbooks: %w", err)
		}
		entries[id] = held
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("count the entries of logbooks: %w", err)
	}
	for i := range logs {
		held := entries[logs[i].ID]
		logs[i].Entries = &held
		uses(logs[i].Fields, n)
	}
	return nil
}

func uses(fields []attribute.Attribute, n attribute.Counts) {
	for i := range fields {
		held := n.Attributes[fields[i].ID]
		fields[i].Uses = &held
		for j := range fields[i].Options {
			of := n.Options[fields[i].Options[j].ID]
			fields[i].Options[j].Uses = &of
		}
	}
}
