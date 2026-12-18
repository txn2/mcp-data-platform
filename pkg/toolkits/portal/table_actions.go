package portal

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// TableRegistration is one registration as the tool reports it.
type TableRegistration struct {
	RegistrationID string   `json:"registration_id"`
	Connection     string   `json:"connection"`
	QueryTable     string   `json:"query_table"`
	Columns        []string `json:"columns,omitempty"`
	// ColumnTypes pairs each column with the type the table declares it as
	// (#1833): VARCHAR for every column of a CSV, the inferred type for a
	// JSON-lines file, and the footer's type for a Parquet one.
	ColumnTypes  []TableColumn `json:"column_types,omitempty"`
	SampleSQL    string        `json:"sample_sql,omitempty"`
	RegisteredBy string        `json:"registered_by,omitempty"`
	// Stale means the file has a newer revision or version than the one the
	// table points at, so the rows are the content that was current when it
	// was registered.
	Stale bool `json:"stale"`
	// Follow means the table is moved onto each new revision or version of
	// the file as it is written (#1536); without it the table is pinned to
	// the version it was registered over. FollowError is why the last follow
	// did not move it, empty while the table is where the file is.
	Follow      bool   `json:"follow"`
	FollowError string `json:"follow_error,omitempty"`
	// Repair means the table corrects its file: a new version carrying a
	// defect a reader cannot see past that the platform can correct is saved
	// corrected, as the file's next version, and the table is moved onto that
	// version (#1577). It is the choice made when the table was registered.
	Repair bool `json:"repair"`
	// Format is the reader the table is declared with: csv, whose values come
	// back as the CSV reader reads them, jsonl, whose values come back exactly
	// (#1820), or parquet (#1833).
	Format string `json:"format,omitempty"`
	// Repaired says what a correction of the file changed before it could be
	// registered, and is empty when none was needed (#1441). The file itself
	// changed, so the person who asked for the registration is told so.
	Repaired string `json:"repaired,omitempty"`
	// TableChanges is what a replacing registration found about the OTHER
	// tables on the connection after its DROP ran (#1546): one sentence per
	// table that no longer exists. Empty when every other table is still
	// there.
	//
	// It is a change report, not an inventory, and it is named apart from the
	// `tables` a reader queries for that reason (#1666).
	TableChanges []string `json:"table_changes,omitempty"`
	// Headerless: no header line; ColumnsGiven: the columns were named (#3146).
	Headerless   bool `json:"headerless,omitempty"`
	ColumnsGiven bool `json:"columns_given,omitempty"`
	// Converted: the table reads a Parquet copy of the file, of Rows rows
	// (#3147, #3173), for the reason ConvertedBecause gives.
	Converted        bool   `json:"converted,omitempty"`
	ConvertedBecause string `json:"converted_because,omitempty"`
	Rows             int64  `json:"rows,omitempty"`
	// Warnings is what a register noticed and did not refuse (#3146).
	Warnings []string `json:"warnings,omitempty"`
	// State is "converting", ReadBytes of TotalBytes read, or "failed" (#3147);
	// Conversion says the same, or why it failed, as a sentence.
	State      string `json:"state,omitempty"`
	ReadBytes  int64  `json:"read_bytes,omitempty"`
	TotalBytes int64  `json:"total_bytes,omitempty"`
	Conversion string `json:"conversion,omitempty"`
}

// TableColumn is one column a registered table declares, with its type.
type TableColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// StoredAs is the unsigned integer the file stores it as, when the table
	// reads a converted copy for that reason (#3173).
	StoredAs string `json:"stored_as,omitempty"`
}

// TableRegistrar makes a stored CSV readable as a query-engine table (#1327),
// whichever kind of stored file it is (#1428). The registrar seam satisfies
// it; the capability is declared here so the toolkit does not depend on the
// registrar, and does not learn what a managed resource is.
//
// Every method is keyed by the canonical reference a caller already holds --
// the string `search` emits and `fetch` dereferences -- rather than by the id
// of one kind of record. That is what lets one tool serve every kind: the kind
// travels inside the reference, so there is no per-kind argument and no second
// tool.
//
// The acting caller is not a parameter. Every method resolves identity from
// the context exactly as this toolkit does, so the tool cannot present an
// identity the rest of the platform would refuse, and the connection boundary
// a tool call meets is the one a registration meets.
type TableRegistrar interface {
	// Register makes the referenced file queryable, under the options the
	// caller chose for the registration.
	Register(ctx context.Context, reference, connection, tableName string, opts RegisterOptions) (*TableRegistration, error)
	Unregister(ctx context.Context, registrationID string) error
	Tables(ctx context.Context, reference string) ([]TableRegistration, error)
	// DropAssetTables removes every table registered over an asset. It is what
	// a delete calls: the asset is going, and a table over where its file used
	// to be would answer queries from a schema its owner can no longer see.
	// Best-effort by contract -- a delete must not fail because a scratch table
	// could not be dropped.
	DropAssetTables(ctx context.Context, assetID string)
	// DropResourceTables is DropAssetTables for a deleted managed resource
	// (#1665). The REST delete route already reaches this through the store's
	// own delete hook; a tool call does not cross that route, so the toolkit
	// calls it itself and both doors leave the same state behind.
	DropResourceTables(ctx context.Context, resourceID string)
	// FollowAssetTables and FollowResourceTables are what a write of a new
	// version calls (#1536): every following registration over the file is
	// moved onto the version written, and every registration over it is
	// reported -- followed, pinned and now behind, or not movable and why --
	// as the sentences the write's result carries. Best-effort by contract,
	// like the delete: the file changed, and that write succeeded whatever
	// happened to the tables over it.
	FollowAssetTables(ctx context.Context, assetID string, version int) []string
	FollowResourceTables(ctx context.Context, resourceID string, version int) []string
	// Check answers whether a table named tableName could be registered on
	// connection, writing nothing (#2213). An empty tableName checks the
	// connection alone.
	Check(ctx context.Context, connection, tableName string) (*TableTarget, error)
}

// TableTarget is where a registration would land, as check reports it.
type TableTarget struct {
	Connection string `json:"connection"`
	Catalog    string `json:"catalog"`
	Schema     string `json:"schema"`
	// QueryTable is the name the table would be queried by; empty when no
	// table_name was asked about.
	QueryTable string `json:"query_table,omitempty"`
}

// RegisterOptions are the choices a registration is made with.
type RegisterOptions struct {
	// Repair asks for a corrected version of the file to be saved and
	// registered when the file cannot be read as a table the way it is stored;
	// without it such a file is refused and the refusal says what is wrong
	// with it.
	Repair bool
	// Follow moves the table onto each new revision or version of the file
	// as it is written; off, the table is pinned to the version it was
	// registered over. It is the resolved choice: the tool defaults it to on
	// when the caller says nothing.
	Follow bool
	// Header false reads every line as a row; Columns names the columns, each
	// "name" or "name TYPE", a typed one converting the file (#3146).
	Header  *bool
	Columns []string
}

// followRequested resolves the tool's optional follow argument: on unless the
// caller said false.
func followRequested(follow *bool) bool {
	return follow == nil || *follow
}

// SetTableRegistrar binds the registrar behind manage_table. Called by the
// composition root once the Trino toolkit and the registration store exist;
// without it the tool reports that the deployment cannot register tables,
// which is what a deployment with no Trino scratch connection can do.
func (t *Toolkit) SetTableRegistrar(reg TableRegistrar) {
	t.tables = reg
}

// manageTableInput defines the input for manage_table.
type manageTableInput struct {
	Action string `json:"action"`
	// Reference names the stored file, in the same vocabulary every other tool
	// uses: mcp:resource:<id> for uploaded reference material, mcp:asset:<id>
	// for a saved asset.
	Reference string `json:"reference,omitempty"`
	// Connection names the Trino connection whose scratch schema holds the
	// table; TableName is optional and defaults to a slug of the filename.
	Connection string `json:"connection,omitempty"`
	TableName  string `json:"table_name,omitempty"`
	// RegistrationID selects the registration unregister drops.
	RegistrationID string `json:"registration_id,omitempty"`
	// Repair asks for a corrected version of the file to be saved and
	// registered when the file cannot be read as a table the way it is stored
	// (#1441).
	Repair bool `json:"repair,omitempty"`
	// Follow, when false, pins the table to the version of the file it is
	// registered over (#1536). Omitted or true, the table is moved onto each
	// new revision or version of the file as it is written, which is what a
	// caller replacing a file expects of the table over it.
	Follow *bool `json:"follow,omitempty"`
	// Header and Columns are how a CSV is read (#3146).
	Header  *bool    `json:"header,omitempty"`
	Columns []string `json:"columns,omitempty"`
}

// tableRegistrationOutput is the result of the register action.
type tableRegistrationOutput struct {
	Reference string `json:"reference"`
	TableRegistration
	Message string `json:"message"`
}

// tableListOutput is the result of the list action.
//
// The rows are `table_registrations` rather than `tables` because this is the
// maintenance view: every row carries the registration_id unregister takes and
// the follow state a caller repairs (#1666). A caller that only wants to write
// a query reads the `tables` a fetched document carries instead, which is the
// same registrations projected for the FROM clause.
type tableListOutput struct {
	Reference          string              `json:"reference"`
	TableRegistrations []TableRegistration `json:"table_registrations"`
	Total              int                 `json:"total"`
}

// handleManageTable dispatches a manage_table call.
func (t *Toolkit) handleManageTable(
	ctx context.Context, _ *mcp.CallToolRequest, input manageTableInput,
) (*mcp.CallToolResult, any, error) {
	if t.tables == nil {
		return toolkit.ErrorResult(tableRegistrationUnavailable), nil, nil
	}
	if resolveOwnerID(ctx) == anonymousUserName {
		return toolkit.ErrorResult(tableIdentityRequired), nil, nil
	}
	switch input.Action {
	case tableActionRegister:
		return t.handleRegisterTable(ctx, input)
	case tableActionUnregister:
		return t.handleUnregisterTable(ctx, input)
	case tableActionList:
		return t.handleListTables(ctx, input)
	case tableActionCheck:
		return t.handleCheckTable(ctx, input)
	default:
		return toolkit.ErrorResult(fmt.Sprintf(
			"invalid action %q: must be one of: register, list, unregister, check", input.Action)), nil, nil
	}
}

// CheckTableTarget answers whether the caller in ctx could register a table
// on connection, as manage_table check does (#2213): nil when it could, the
// refusal register would give when not. It is what a script's validate asks
// of each connection an export's register= names.
func (t *Toolkit) CheckTableTarget(ctx context.Context, connection string) error {
	if t.tables == nil {
		return errTableRegistrationUnavailable
	}
	_, err := t.tables.Check(ctx, connection, "")
	return err //nolint:wrapcheck // the registrar's refusal, as written
}

// tableCheckOutput is the result of the check action.
type tableCheckOutput struct {
	TableTarget
	Message string `json:"message"`
}

// handleCheckTable answers whether a registration on a connection would be
// accepted, writing nothing (#2213): the connection is granted, holds tables,
// accepts writes, and table_name, when given, is valid and not somebody
// else's. A refusal is the one register would give, naming the connections
// the caller can register on. A script's export asks it before writing the
// file it was told to register.
func (t *Toolkit) handleCheckTable(
	ctx context.Context, input manageTableInput,
) (*mcp.CallToolResult, any, error) {
	if strings.TrimSpace(input.Connection) == "" {
		return toolkit.ErrorResult(
			"connection is required for check: name the Trino connection whose scratch schema the table would go in. " +
				"Call list_connections to see the connections you can reach."), nil, nil
	}
	target, err := t.tables.Check(ctx, input.Connection, input.TableName)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	message := "A table can be registered on connection " + target.Connection + ", in " + target.Catalog + "." + target.Schema + "."
	if target.QueryTable != "" {
		message = "A table can be registered as " + target.QueryTable + " on connection " + target.Connection + "."
	}
	return toolkit.JSONResultTyped(tableCheckOutput{TableTarget: *target, Message: message})
}

// handleRegisterTable makes the referenced file's stored CSV queryable.
//
// Nothing is copied: the table points at the directory the file already sits
// in, so a new revision or version means re-registering rather than
// re-loading. Registration is the authority to change the file, not the
// authority to read it: it puts the contents in a schema everyone granted the
// connection can read.
func (t *Toolkit) handleRegisterTable(
	ctx context.Context, input manageTableInput,
) (*mcp.CallToolResult, any, error) {
	if denial := requireReference(input.Reference, tableActionRegister); denial != nil {
		return denial, nil, nil
	}
	if strings.TrimSpace(input.Connection) == "" {
		return toolkit.ErrorResult(
			"connection is required for register: name the Trino connection whose scratch schema the table goes in. " +
				"Call list_connections to see the connections you can reach."), nil, nil
	}

	reg, err := t.tables.Register(ctx, input.Reference, input.Connection, input.TableName,
		RegisterOptions{
			Repair: input.Repair, Follow: followRequested(input.Follow),
			Header: input.Header, Columns: input.Columns,
		})
	if err != nil {
		return toolkit.ErrorResult(registerRefusal(err)), nil, nil
	}

	message := convertingMessage(*reg)
	if reg.State == "" {
		message = "Registered as " + reg.QueryTable + " on connection " + reg.Connection + ". " +
			typesNote(reg.Format) + " " + followNote(reg.Follow) + convertedNote(*reg)
	}
	// A registration that corrected the file says so first: the file changed,
	// and that is the more consequential half of what just happened.
	if reg.Repaired != "" {
		message = reg.Repaired + " " + message
	}
	if len(reg.TableChanges) > 0 {
		message += " " + strings.Join(reg.TableChanges, " ")
	}
	if len(reg.Warnings) > 0 {
		message += " " + strings.Join(reg.Warnings, " ")
	}
	return toolkit.JSONResultTyped(tableRegistrationOutput{
		Reference:         input.Reference,
		TableRegistration: *reg,
		Message:           message,
	})
}

// convertingMessage answers a register whose conversion runs on (#3147).
func convertingMessage(reg TableRegistration) string {
	why := ""
	if reg.ConvertedBecause != "" {
		why = " " + reg.ConvertedBecause
	}
	return reg.QueryTable + " on connection " + reg.Connection + " is being made. " + reg.Conversion + why +
		" Call manage_table action=list on this reference to see how far it is."
}

// convertedNote is what a register over a converted file adds (#3147, #3173).
func convertedNote(reg TableRegistration) string {
	if !reg.Converted {
		return ""
	}
	return " The table reads a converted Parquet copy of the file. " + reg.ConvertedBecause
}

// registerGap is what every register refusal ends with (#3140): the way to
// say the platform could not make the table, never a lower-level route
// around it.
const registerGap = " If manage_table register cannot make the table you need, report the gap with manage_feedback action=report."

// registerRefusal is a register refusal as the caller reads it.
func registerRefusal(err error) string {
	return strings.TrimRight(err.Error(), " ") + registerGap
}

// handleUnregisterTable drops a registered table.
//
// The file is untouched: dropping an external table removes the catalog entry
// and nothing else.
func (t *Toolkit) handleUnregisterTable(
	ctx context.Context, input manageTableInput,
) (*mcp.CallToolResult, any, error) {
	if strings.TrimSpace(input.RegistrationID) == "" {
		return toolkit.ErrorResult(
			"registration_id is required for unregister: call manage_table action=list to see them."), nil, nil
	}

	if err := t.tables.Unregister(ctx, input.RegistrationID); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	return toolkit.JSONResultTyped(map[string]any{
		fieldMessage: "The table was dropped. The file itself is unchanged.",
	})
}

// handleListTables reports the tables registered over a stored file.
func (t *Toolkit) handleListTables(
	ctx context.Context, input manageTableInput,
) (*mcp.CallToolResult, any, error) {
	if denial := requireReference(input.Reference, tableActionList); denial != nil {
		return denial, nil, nil
	}

	regs, err := t.tables.Tables(ctx, input.Reference)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if regs == nil {
		regs = []TableRegistration{}
	}
	return toolkit.JSONResultTyped(tableListOutput{
		Reference:          input.Reference,
		TableRegistrations: regs,
		Total:              len(regs),
	})
}

// requireReference refuses an action that names no file, pointing at where a
// reference comes from rather than restating the schema.
func requireReference(reference, action string) *mcp.CallToolResult {
	if strings.TrimSpace(reference) != "" {
		return nil
	}
	return toolkit.ErrorResult(
		"reference is required for " + action + ": pass the mcp:resource: or mcp:asset: reference from a " +
			"search hit, verbatim.")
}

// typesNote says what the columns were declared as, by the format that decided
// it (#1833). A CSV's columns are all VARCHAR because Hive CSV admits nothing
// else; the other formats carry their types.
func typesNote(format string) string {
	switch format {
	case "jsonl":
		return "Each column is typed from its values (column_types), so it joins and aggregates without a CAST."
	case "parquet":
		return "Each column has the type the file declares (column_types), so it joins and aggregates without a CAST."
	}
	return "Every column of a CSV is VARCHAR, so a join to a typed column needs a CAST."
}

// followNote says what the next write of the file will do to the table, so
// the caller who registered it learns the rule from the registration rather
// than from the write that applies it.
func followNote(follow bool) string {
	if follow {
		return "The table follows the file: each revision or version written moves it onto the new contents. " +
			"Register with follow=false for a table pinned to this version."
	}
	return "The table is pinned to this version of the file: a later revision or version leaves it behind and " +
		"says so. Register again with follow=true for a table that keeps up with the file."
}

// dropTablesFor removes the tables registered over an asset being deleted.
// A deployment with no registrar has nothing to drop.
func (t *Toolkit) dropTablesFor(ctx context.Context, assetID string) {
	if t.tables == nil {
		return
	}
	t.tables.DropAssetTables(ctx, assetID)
}

// FollowAssetTables reports what a new version of an asset did to the tables
// registered over it. A deployment with no registrar has none.
//
// It is exported for the composition root, which hands it to the script
// runner: a script's platform.export writes a version through its own store
// rather than through this toolkit, and reaches the registrar through the
// toolkit because the registrar is bound here after the runner is built.
func (t *Toolkit) FollowAssetTables(ctx context.Context, assetID string, version int) []string {
	if t.tables == nil {
		return nil
	}
	return t.tables.FollowAssetTables(ctx, assetID, version)
}

// FollowResourceTables is FollowAssetTables for a replaced managed resource. It
// is exported for the same reason: a write path assembled before the registrar
// exists reaches it through the toolkit the registrar is bound onto. An export
// landing in a managed resource is such a path (#1663).
func (t *Toolkit) FollowResourceTables(ctx context.Context, resourceID string, version int) []string {
	if t.tables == nil {
		return nil
	}
	return t.tables.FollowResourceTables(ctx, resourceID, version)
}

// tableRegistrationUnavailable is what manage_table says on a deployment with
// nothing to register onto. It names the missing piece rather than reporting a
// generic failure, because the reader can do something about it.
const tableRegistrationUnavailable = "This deployment cannot register tables: it needs a Trino connection with a " +
	"scratch catalog and schema configured. Ask an administrator to configure one."

// errTableRegistrationUnavailable is tableRegistrationUnavailable as the
// error validate reports.
var errTableRegistrationUnavailable = errors.New("this deployment cannot register tables: it needs a Trino " +
	"connection with a scratch catalog and schema configured; ask an administrator to configure one")

// tableIdentityRequired is what an unauthenticated call is told. A
// registration records who made it and decides replacement on that, so there
// is nobody to register under.
const tableIdentityRequired = "Registering a table needs a signed-in identity. This session has none, so there is " +
	"no owner to record the registration under."
