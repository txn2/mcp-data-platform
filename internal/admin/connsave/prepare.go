// Package connsave decides whether a connection may be saved and what is stored
// for it, and tries settings before they are saved (#3470): both ask the same
// questions, so a try that works is a save that is accepted.
package connsave

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/callargs/argchange"
	"github.com/txn2/mcp-data-platform/internal/connkeys"
	"github.com/txn2/mcp-data-platform/internal/connredacted"
	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/connserved/connread"
	"github.com/txn2/mcp-data-platform/internal/conntrim"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/configenv"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/googlekey"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/connreconcile"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// kindAPI is the kind whose connections have a catalog.
const kindAPI = "api"

// Catalogs finds an API catalog.
type Catalogs interface {
	GetCatalog(ctx context.Context, id string) (*apicatalog.Catalog, error)
}

// Service holds what a save is judged by.
type Service struct {
	Stored connread.Reader
	// Catalogs is nil where no catalogs are kept; a connection's is then not
	// looked for.
	Catalogs      Catalogs
	Secrets       connsecretref.Scopes
	CallArguments *argchange.Log
	Toolkits      connreconcile.ToolkitSource
}

// RefusedError is why a connection cannot be saved, in words for the administrator.
type RefusedError struct {
	Status int
	Text   string
	// Fields are the secret settings to enter again, when that is all it takes.
	Fields []string
}

// Error implements error.
func (r *RefusedError) Error() string { return r.Text }

// EnterAgainCode names, in the type of an answer, the refusal that lists the
// secret settings to enter again.
const EnterAgainCode = "enter-secret-again"

// RefusalBody is the answer of a refused save or try.
type RefusalBody struct {
	httpjson.ProblemDetail
	// Fields are the secret settings to enter again, by their path.
	Fields []string `json:"fields,omitempty" example:"password"`
}

// Write answers w with the refusal.
func (r *RefusedError) Write(w http.ResponseWriter) {
	body := RefusalBody{ProblemDetail: httpjson.Problem(r.Status, r.Text), Fields: r.Fields}
	if len(r.Fields) > 0 {
		body.Type = httpjson.ProblemTypePrefix + EnterAgainCode
	}
	httpjson.WriteProblem(w, r.Status, body)
}

func refuse(status int, format string, a ...any) *RefusedError {
	return &RefusedError{Status: status, Text: fmt.Sprintf(format, a...)}
}

func invalid(err error) *RefusedError {
	return refuse(http.StatusBadRequest, "invalid connection config: %s", err)
}

// Prepared is a connection that may be saved.
type Prepared struct {
	Config map[string]any
	// Before is what an API connection was saved with, for telling whether the
	// save changed whether its call arguments are kept (#3183).
	Before map[string]any
	// WaitingFor names the stored secrets it sends that have no value yet.
	WaitingFor []string
	// Moved are the settings by which a saved connection sends to another
	// place than it did, or less protected (elsewhere).
	Moved []string
	// stored is the connection as it is saved, nil for a new one.
	stored *platform.ConnectionInstance
}

// Fresh reports whether nothing that can be read was saved under the name, so
// what is still kept under it, as a sign-in, is another connection's.
func (p Prepared) Fresh() bool { return p.stored == nil }

// NewPlaceFor are the stored secrets that this save sends to a place it was not
// sent to by this connection: each one the settings name when the address
// changed, and one they did not name before. Their own lists of connections say
// who may use them, so they are not asked for again; whoever saves is told, and
// it is kept in the audit log.
func (p Prepared) NewPlaceFor() []string {
	names := connsecretref.Names(p.Config)
	if len(p.Moved) > 0 || p.Fresh() {
		return names
	}
	return slices.DeleteFunc(names, p.namedBefore)
}

func (p Prepared) namedBefore(secret string) bool {
	return !p.Fresh() && slices.Contains(connsecretref.Names(p.stored.Config), secret)
}

// Told is what a save says of the stored secrets it sends to a new place.
func (p Prepared) Told() []string {
	out := []string{}
	for _, name := range p.NewPlaceFor() {
		if p.namedBefore(name) {
			out = append(out, fmt.Sprintf("The stored secret %s is now sent to a different address (changed: %s).", name, strings.Join(p.Moved, ", ")))
			continue
		}
		out = append(out, fmt.Sprintf("The stored secret %s is now sent to the address of this connection.", name))
	}
	return out
}

// Normalize is config in the form it is stored in: without what a read adds, a
// Google key file as its text (#2061), one vocabulary for OAuth (#1682) and no
// pasted whitespace (#2467).
func Normalize(config map[string]any) (map[string]any, error) {
	if config == nil {
		config = map[string]any{}
	}
	connredacted.DropDerived(config)
	config, err := googlekey.Normalize(config)
	if err != nil {
		return nil, invalid(err)
	}
	if config, err = connoauth.Canonicalize(conntrim.Values(config)); err != nil {
		return nil, invalid(err)
	}
	connsecretref.DropCarriedSessionSecret(config, connredacted.Placeholder)
	return config, nil
}

// Prepare fills in the secrets that were kept and judges the whole. config is
// normalized. The error is a *RefusedError.
func (s Service) Prepare(ctx context.Context, kind, name string, config map[string]any) (Prepared, error) {
	out := Prepared{Config: config}
	var err, unread error
	// One whose secrets do not open is replaced by a save.
	if out.stored, unread = s.stored(ctx, kind, name); errors.Is(unread, platform.ErrConnectionNotFound) {
		unread = nil
	}
	if out.Config, out.Moved, err = filled(kind, config, out.stored); err != nil {
		return out, err
	}
	if err := fileStore(kind, out.Config); err != nil {
		return out, err
	}
	if out.Before, err = s.before(ctx, kind, name, out.stored, unread); err != nil {
		return out, refuse(http.StatusInternalServerError, "failed to read the stored connection instance")
	}
	callargs.Carry(out.Before, out.Config)
	if err := s.judge(ctx, kind, name, out); err != nil {
		return out, err
	}
	if err := withinLimits(kind, out.Config, out.stored); err != nil {
		return out, err
	}
	if out.WaitingFor, err = s.SecretReferences(ctx, kind, name, out.Config); err != nil {
		return out, invalid(err)
	}
	// One its client refuses to open is refused here, not stored and then
	// dropped at every start (#2014).
	if err := connreconcile.New(s.Toolkits).Validate(kind, name, out.Config); err != nil {
		return out, refuseWith(http.StatusBadRequest, ConfigRefusal(kind, out.Config, err))
	}
	return out, nil
}

// judge refuses a catalog there is not, settings the kind does not take, a name
// the other kind of database has, a placeholder, and another connection's
// password at another address.
func (s Service) judge(ctx context.Context, kind, name string, p Prepared) error {
	config := p.Config
	if err := s.Catalog(ctx, kind, config); err != nil {
		return err
	}
	if err := registry.ValidateConnectionConfig(kind, config); err != nil {
		return refuseWith(http.StatusBadRequest, ConfigRefusal(kind, config, err))
	}
	if msg := postgreskit.NameClash(kind, name, func(other string) bool {
		held, err := s.stored(ctx, other, name)
		return err == nil && held.Kind == other
	}); msg != "" {
		return refuseWith(http.StatusConflict, msg)
	}
	// After the secrets are filled in, so a placeholder is judged on the value
	// it stands for.
	if err := configenv.CheckNoPlaceholders(config); err != nil {
		return invalid(err)
	}
	if err := s.ownPassword(kind, name, p); err != nil {
		return err
	}
	return s.lendsNoFurther(ctx, kind, name, p)
}

// filled is config with the secrets that were not entered again taken from the
// stored connection, and the settings by which it sends to another place than that one does.
// Then none is taken: a kept secret only goes where it was saved for. The
// refusal names the settings to enter, for a save and a try alike.
func filled(kind string, config map[string]any, stored *platform.ConnectionInstance) (out map[string]any, moved []string, err error) {
	var saved map[string]any
	if stored != nil {
		saved = canonical(stored.Config)
		moved = elsewhere(kind, config, saved)
	}
	kept := held(config)
	if len(kept) == 0 {
		return config, moved, nil
	}
	if len(moved) > 0 {
		return config, moved, enterAgain(kept, "The address or the encryption was changed. Enter these values again: %s. "+
			"Saved secrets are only sent to the address they were saved for.")
	}
	config = connredacted.Fill(config, saved)
	if kept = held(config); len(kept) > 0 {
		return config, moved, enterAgain(kept, "No value is saved for %s. Enter a value.")
	}
	return config, moved, nil
}

// lender is a toolkit whose connections without a password take that of its
// default one.
type lender interface {
	LentPassword(name string, config map[string]any) string
	WouldLend(name string, config map[string]any, moved bool, stored func() map[string]map[string]any) ([]string, error)
}

// ownPassword refuses a connection without a password that would send the
// default connection's to another address than that one's. One that is saved
// and does so already can be saved again where it is.
func (s Service) ownPassword(kind, name string, p Prepared) error {
	if s.Toolkits == nil {
		return nil
	}
	for _, tk := range s.Toolkits.All() {
		l, ok := tk.(lender)
		if !ok || tk.Kind() != kind {
			continue
		}
		from := l.LentPassword(name, p.Config)
		if from == "" || (p.stored != nil && len(p.Moved) == 0 && l.LentPassword(name, p.stored.Config) != "") {
			continue
		}
		no := refuse(http.StatusBadRequest, "The connection has no password, and the password of the connection %s is only sent to its own address. "+
			"Enter a password, or set standalone to true to save the connection without a password.", from)
		no.Fields = []string{"password"}
		return no
	}
	return nil
}

// lendsNoFurther refuses to change the default connection while others without a
// password would send its new one to another address than its own. They are
// named: one was given its address when the default connection had the same.
func (s Service) lendsNoFurther(ctx context.Context, kind, name string, p Prepared) error {
	if s.Toolkits == nil {
		return nil
	}
	for _, tk := range s.Toolkits.All() {
		l, ok := tk.(lender)
		if !ok || tk.Kind() != kind {
			continue
		}
		others, err := l.WouldLend(name, p.Config, len(p.Moved) > 0 || p.Fresh(), func() map[string]map[string]any { return s.configs(ctx, kind) })
		if err != nil {
			return refuseWith(http.StatusBadRequest, ConfigRefusal(kind, p.Config, err))
		}
		if len(others) > 0 {
			return refuse(http.StatusConflict, "These connections have no password and would send the password of this connection to a different address: %s. "+
				"Enter a password for each of them or set standalone to true, then save this connection again.", strings.Join(others, ", "))
		}
	}
	return nil
}

// configs are the stored connections of the kind, by name. When one of them
// does not open, none is known here and the served ones decide: one that does
// not open has a password of its own, and is not served.
func (s Service) configs(ctx context.Context, kind string) map[string]map[string]any {
	out := map[string]map[string]any{}
	if s.Stored == nil {
		return out
	}
	all, err := s.Stored.List(ctx)
	if err != nil {
		slog.WarnContext(ctx, "connections: the stored connections could not be read", logKeyError, logsan.SanitizeForLog(err.Error()))
		return out
	}
	for _, inst := range all {
		if inst.Kind == kind {
			out[inst.Name] = inst.Config
		}
	}
	return out
}

func enterAgain(fields []string, format string) *RefusedError {
	no := refuse(http.StatusBadRequest, format, strings.Join(fields, ", "))
	no.Fields = fields
	return no
}

// fileStore refuses an S3 connection nothing can be asked of: one with neither
// an address nor a region, and one with half of its keys (#3473).
func fileStore(kind string, config map[string]any) error {
	has := func(key string) bool { v, _ := config[key].(string); return v != "" }
	switch {
	case kind != "s3":
		return nil
	case !has("endpoint") && !has("region") && !has("profile"):
		return refuse(http.StatusBadRequest, "Enter a region for Amazon S3, or the address of another storage service.")
	case has("access_key_id") != has("secret_access_key"):
		return refuse(http.StatusBadRequest, "Enter both the access key and the secret key, or leave both empty.")
	}
	return nil
}

// canonical is a stored configuration under today's names: a row that still
// holds oauth2_client_secret has no oauth_client_secret for a kept secret to be
// found under.
func canonical(config map[string]any) map[string]any {
	if out, err := connoauth.Canonicalize(config); err == nil {
		return out
	}
	return config
}

// stored is the saved connection, or platform.ErrConnectionNotFound.
func (s Service) stored(ctx context.Context, kind, name string) (*platform.ConnectionInstance, error) {
	if s.Stored == nil {
		return nil, platform.ErrConnectionNotFound
	}
	inst, err := s.Stored.Get(ctx, kind, name)
	if err != nil {
		return nil, fmt.Errorf("reading the stored connection: %w", err)
	}
	if inst == nil {
		return nil, platform.ErrConnectionNotFound
	}
	return inst, nil
}

// before is the configuration an API connection was saved with, empty for
// another kind and for a new one. One whose secrets no longer open answers with
// keep_call_arguments alone; one whose setting cannot be read stops the save.
func (s Service) before(ctx context.Context, kind, name string, stored *platform.ConnectionInstance, unread error) (map[string]any, error) {
	switch {
	case kind != kindAPI:
	case unread != nil:
		slog.WarnContext(ctx, "connections: the stored connection does not open; a save replaces it",
			"name", logsan.SanitizeForLog(name), logKeyError, logsan.SanitizeForLog(unread.Error()))
		setting, err := s.CallArguments.Stored(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("reading the stored connection: %w", err)
		}
		return setting, nil
	case stored != nil:
		return stored.Config, nil
	}
	return map[string]any{}, nil
}

// Catalog refuses an API connection that names a catalog there is not, which
// would register with no operations and confuse the model.
func (s Service) Catalog(ctx context.Context, kind string, config map[string]any) error {
	id, _ := config["catalog_id"].(string)
	if kind != kindAPI || s.Catalogs == nil || id == "" {
		return nil
	}
	_, err := s.Catalogs.GetCatalog(ctx, id)
	if errors.Is(err, apicatalog.ErrNotFound) {
		return refuse(http.StatusBadRequest, "catalog_id references a catalog that does not exist: %s", id)
	}
	if err != nil {
		slog.WarnContext(ctx, "connections: a catalog could not be read",
			"catalog_id", logsan.SanitizeForLog(id), logKeyError, logsan.SanitizeForLog(err.Error()))
		return refuse(http.StatusBadRequest, "failed to validate catalog_id")
	}
	return nil
}

// ErrReadWaits is what an administrator reads when it cannot be told which
// connections wait for a secret.
var ErrReadWaits = errors.New("failed to read which stored secrets have no value yet")

// SecretReferences refuses a configuration that names a stored secret where it
// would not be filled or may not be used (#2066). One that waits for its value
// is accepted, and is among the names returned (#3199).
func (s Service) SecretReferences(ctx context.Context, kind, name string, config map[string]any) ([]string, error) {
	if err := connsecretref.Check(ctx, s.Secrets, kind, name, config); err != nil {
		return nil, err
	}
	waits, err := s.Waits(ctx)
	if err != nil {
		return nil, ErrReadWaits
	}
	return waits.For(config), nil
}

// Waits reads the secrets that have no value yet. A failure is logged here and
// answered with ErrReadWaits, never as a connection that waits for nothing.
func (s Service) Waits(ctx context.Context) (connsecretref.Waits, error) {
	waits, err := connsecretref.ReadWaits(ctx, s.Secrets)
	if err != nil {
		slog.WarnContext(ctx, "connections: secrets with no value yet", logKeyError, logsan.SanitizeForLog(err.Error()))
		return waits, fmt.Errorf("connections: %w", err)
	}
	return waits, nil
}

// noCatalog is what a save of an API connection without a catalog answers with
// (#2271): it works by method and path, and nothing about its operations can be
// found.
const noCatalog = "No catalog is linked: api_discover returns no operations for this connection and " +
	"search finds none of them. Create a catalog from the vendor's OpenAPI spec (POST /api/v1/admin/api-catalogs, " +
	"or Admin > API catalogs) and set config.catalog_id, or link an existing one. A connection used only by method " +
	"and path can stay as it is."

// Warnings are what a save answers with besides the connection, without
// refusing it.
func Warnings(kind string, config map[string]any) []string {
	var warnings []string
	for _, key := range connkeys.Unknown(kind, config) {
		meant := ""
		if near := connkeys.Nearest(kind, key); near != "" {
			meant = fmt.Sprintf(" Did you mean %q?", near)
		}
		warnings = append(warnings, fmt.Sprintf("%q is not a key the %s kind reads: it is stored and ignored.%s %s",
			key, kind, meant, schemaHint(kind)))
	}
	if id, _ := config["catalog_id"].(string); kind == kindAPI && strings.TrimSpace(id) == "" {
		warnings = append(warnings, noCatalog)
	}
	return warnings
}

// schemaHint names the route that lists a kind's config keys (#3248).
func schemaHint(kind string) string {
	return "GET /api/v1/admin/connection-kinds/" + kind + " lists every key this kind's config takes."
}

// ConfigRefusal is a refused config's answer: what the kind's checks said, with
// every string value sent in the config taken out but a word the kind's schema
// lists for its key, so a secret sent under the wrong key is never repeated
// (#3248), and the route that lists the keys.
func ConfigRefusal(kind string, config map[string]any, err error) string {
	return "invalid connection config: " + without(err.Error(), connkeys.SentValues(kind, config)) + ". " + schemaHint(kind)
}

// without is text with every one of values taken out, the longest first, so
// one inside a longer one cannot leave the longer one's ends behind.
func without(text string, values []string) string {
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) })
	for _, v := range values {
		if v == "" {
			continue
		}
		text = strings.ReplaceAll(text, v, "[value]")
		text = strings.ReplaceAll(text, strings.Trim(strconv.Quote(v), `"`), "[value]")
	}
	return text
}
