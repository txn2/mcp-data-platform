//go:build integration

package acceptance

import (
	"strings"
	"testing"
)

// Acceptance for #3142: the security_definer_public_execute warning asks only
// for the revoke from PUBLIC, a form the review saves as written; a
// migration with a SECURITY DEFINER function and that revoke saves with no
// finding; after a release a script in the environment calls the function
// as the environment's run role and gets its result; and EXECUTE on the
// function is held by that environment's run role only, never by PUBLIC and
// never by another environment's role.
//
// Wire forms: manage_schema takes command, connection, schema, name, up and
// down as strings and version as a number; manage_application takes command,
// application and environment as strings; an endpoint request is a GET.
// No parameter this change touches admits a second form.

const definer3142 = "CREATE FUNCTION close_order(id bigint) RETURNS bigint LANGUAGE sql SECURITY DEFINER SET search_path FROM CURRENT AS $$SELECT id * 10$$"

// definerFinding3142 is the safe form of the definer warning an add reported,
// "" when it reported none.
func definerFinding3142(out map[string]any) string {
	findings, _ := out["findings"].([]any)
	for _, raw := range findings {
		if f, ok := raw.(map[string]any); ok && f["rule"] == "security_definer_public_execute" {
			safe, _ := f["safe_form"].(string)
			return safe
		}
	}
	return ""
}

func funcPrivilege3142(t *testing.T, role, schema string) string {
	t.Helper()
	return strings.TrimSpace(targetPSQL(t, "SELECT has_function_privilege('"+role+"', '"+schema+".close_order(bigint)', 'EXECUTE')"))
}

func runRoleOf3142(t *testing.T, schema string) string {
	t.Helper()
	role := platformQuery2532(t, "SELECT role_name FROM application_run_roles WHERE schema_name = '"+schema+"'")
	if role == "" {
		t.Fatalf("schema %s has no run role", schema)
	}
	return role
}

func TestIssue3142_ADefinerFunctionWithTheRevokeIsCalledByItsEnvironmentOnly(t *testing.T) {
	s := newSchemaApp2709(t)
	s.admin.application(map[string]any{"command": "add_environment", "application": s.name, "environment": "dev"})

	// Criterion 3: the warning names a safe form that saves as given.
	warned := s.admin.call("manage_schema", map[string]any{
		"command": "add", "connection": conn2539, "schema": s.schema, "version": 2, "name": "close order", "up": definer3142, "down": "DROP FUNCTION close_order(bigint)",
	})
	safe := definerFinding3142(warned)
	statement, _, ok := strings.Cut(safe, " in the same migration")
	if !ok || strings.Contains(safe, "GRANT") || statement != "REVOKE EXECUTE ON FUNCTION close_order FROM PUBLIC" {
		t.Fatalf("the definer warning's safe form is %q; want the revoke alone, no grant", safe)
	}

	// Criterion 1: with the revoke the migration saves with no finding.
	saved := s.admin.call("manage_schema", map[string]any{
		"command": "add", "connection": conn2539, "schema": s.schema, "version": 2, "name": "close order",
		"up": definer3142 + ";\n" + statement, "down": "DROP FUNCTION close_order(bigint)",
	})
	if findings, _ := saved["findings"].([]any); len(findings) != 0 || saved["status"] != "pending" {
		t.Fatalf("the migration with the revoke answered %v", saved)
	}

	// Criterion 2: after a release, a script in dev calls it as dev's run role.
	ep := s.endpoint(t, "close", "SELECT close_order(7) AS closed")
	s.admin.application(map[string]any{"command": "release", "application": s.name, "note": "close_order"})
	if body := s.call(t, "dev", ep); !strings.Contains(body, `"closed":70`) {
		t.Errorf("dev's script calling close_order answered %s; want its result 70", body)
	}

	// The nevers: PUBLIC never executes it, and no environment's role
	// executes another's copy.
	s.admin.application(map[string]any{"command": "promote", "application": s.name, "environment": "dev"})
	devRole, prodRole := runRoleOf3142(t, s.schema+"_dev"), runRoleOf3142(t, s.schema)
	if body := s.call(t, "prod", ep); !strings.Contains(body, `"closed":70`) {
		t.Errorf("prod's script calling close_order answered %s; want its result 70", body)
	}
	for _, c := range []struct{ role, schema, want string }{
		{devRole, s.schema + "_dev", "t"},
		{prodRole, s.schema, "t"},
		{"public", s.schema + "_dev", "f"},
		{"public", s.schema, "f"},
		{prodRole, s.schema + "_dev", "f"},
		{devRole, s.schema, "f"},
	} {
		if got := funcPrivilege3142(t, c.role, c.schema); got != c.want {
			t.Errorf("EXECUTE on %s.close_order for %s is %s; want %s", c.schema, c.role, got, c.want)
		}
	}
}
