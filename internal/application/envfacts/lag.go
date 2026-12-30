package envfacts

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/application"
)

const lag = `
	WITH RECURSIVE back AS (
		SELECT number AS of, number, restored FROM application_releases WHERE application_id = $1 AND number IN ($5, $6)
		UNION ALL
		SELECT b.of, r.number, r.restored FROM back b
		  JOIN application_releases r ON r.application_id = $1 AND r.number = b.restored
		 WHERE b.restored > 0 AND b.restored < b.number)
	SELECT COALESCE((SELECT MIN(number) FROM back WHERE of = $5), 0),
	       COALESCE((SELECT MIN(number) FROM back WHERE of = $6), 0),
	       COALESCE((SELECT MAX(r.number) FROM application_releases r
	                  WHERE r.application_id = $1
	                    AND r.created_at <= (SELECT MAX(d.created_at) FROM site_deployments d WHERE d.site_id = $2 AND d.environment = $4)), 0),
	       ARRAY(SELECT m.version FROM applications a
	               JOIN application_environments e ON e.application_id = a.id AND e.name = $4
	               JOIN appdb_migrations m ON m.connection = a.connection AND m.schema_name = a.schema_name
	              WHERE a.id = $1 AND a.schema_name <> ''
	                AND EXISTS (SELECT 1 FROM application_environments f WHERE f.application_id = a.id AND f.name = $3)
	                AND m.version <= (SELECT r.migration_version FROM application_releases r WHERE r.application_id = $1 AND r.number = $5)
	                AND NOT (m.version <= a.schema_adopted_version AND COALESCE(NULLIF(e.schema_name, ''), a.schema_name) = a.schema_name)
	                AND 'applied' IS DISTINCT FROM (
	                    SELECT ev.event FROM appdb_migration_events ev
	                     WHERE ev.connection = a.connection AND ev.version = m.version
	                       AND ev.schema_name = COALESCE(NULLIF(e.schema_name, ''), a.schema_name)
	                       AND ev.event IN ('applied', 'reverted')
	                     ORDER BY ev.at DESC, ev.id DESC LIMIT 1)
	              ORDER BY m.version)`

// LagOf reads how far the application in p.To is behind the one in p.From.
func LagOf(ctx context.Context, db *sql.DB, p application.EnvPlaces) (application.EnvLag, error) {
	var out application.EnvLag
	var missing pq.Int64Array
	err := db.QueryRowContext(ctx, lag, p.ApplicationID, p.SiteID, p.From, p.To, p.FromRelease, p.ToRelease).
		Scan(&out.From, &out.To, &out.Then, &missing)
	if err != nil {
		return application.EnvLag{}, fmt.Errorf("reading what two environments of an application run: %w", err)
	}
	for _, v := range missing {
		out.Missing = append(out.Missing, int(v))
	}
	return out, nil
}
