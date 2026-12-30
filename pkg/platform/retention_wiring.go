package platform

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/platform/resourceaudit"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash"
	"github.com/txn2/mcp-data-platform/internal/platform/retention"
)

// wireRetention runs the #1904 sweeps with the platform's lifecycle.
func wireRetention(p *Platform) {
	cfg := retention.Config{
		DB: p.db, Bucket: p.config.Portal.S3Bucket, Portal: !isExplicitlyDisabled(p.config.Portal.Enabled), Every: p.config.Retention.Every,
		DeletedDays:  retention.Days(p.config.Portal.DeletedRetentionDays, retention.DefaultDeletedRetentionDays),
		ArchivedDays: retention.Days(p.config.Memory.ArchivedRetentionDays, retention.DefaultArchivedRetentionDays),
		ProducerDays: retention.Days(p.config.Portal.OrphanedProducerRetentionDays, retention.DefaultProducerRetentionDays),
		Cleaned:      resourceaudit.New(p.audit.Logger(), nil).RecordCleanup,
	}
	if client := p.PortalS3Client(); client != nil {
		cfg.Objects = client
	}
	if loop := retention.Assemble(cfg); loop != nil {
		p.retention = loop
		p.lifecycle.OnStart(func(context.Context) error { loop.Start(); return nil })
		p.lifecycle.OnStop(func(context.Context) error { return loop.Close() })
	}
}

// keepDeletedFiles is the Trash of the file library, and removes the files whose
// days in it are up with the retention sweeps (#3349); nil without a database.
func (p *Platform) keepDeletedFiles() *resourcetrash.Store {
	files := resourcetrash.New(p.db, p.ResourceS3Client(), p.config.Resources.Managed.S3Bucket)
	if p.retention == nil || files == nil {
		return files
	}
	p.retention.Add(retention.FilesDeleted(files, retention.Days(p.config.Portal.DeletedRetentionDays, retention.DefaultDeletedRetentionDays), resourceaudit.New(p.audit.Logger(), nil).RecordCleanup)...)
	return files
}

// AddSweeps runs sweeps with the retention sweeps, each under its own advisory
// lock: the ones the HTTP layer assembles, since they need the portal's
// authorization core or the resource library (#2752, #3595). Nothing without a
// database or with the portal off.
func (p *Platform) AddSweeps(sweeps ...retention.Sweep) {
	if p.retention == nil || isExplicitlyDisabled(p.config.Portal.Enabled) {
		return
	}
	p.retention.Add(sweeps...)
}
