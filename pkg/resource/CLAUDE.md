# pkg/resource/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/resource/`**: Managed resources: human-uploaded reference files

**Naming one file (#3191, #3196)**: `Claims.Find` is the one lookup of a file a caller names by id or address, on `CanAccessResource` with their folder grants and shares (`WithFolderGrants`, `WithShares`). `resources/read`, `fetch` and `manage_resource` all ask it, and a script's `platform.read_resource` and `platform.scan` read through them, so no surface serves a file another refuses. `CanReadResource` (library membership) is for listings and search, which hand out files nobody named.

**A file for a discussion (#3595)**: an upload that names `discussion` asks `Deps.Discussion` where it goes and who may add it there, in place of the library's write rule; everything else is the one upload path. `Claims.CanChange` lets whoever uploaded a file under a project's `discussions/` edit and delete it while they read the library, and never move or share it.

**Limits in force (#3572)**: the upload limit and the extract limits (except `max_ratio`) are read when used through `internal/platform/resourcelimits`: a value saved in Admin > Settings > Resources (`platform_settings` section `resources`), else the configuration file's, else the default. Nothing holds the number from startup: pass the function, not its value.

## Configuration: Managed Resources
```yaml
resources:
  managed:
    enabled: true             # auto-enabled when database is available; set false to disable
    uri_scheme: "mcp"         # URI prefix for resource URIs (default: "mcp")
    s3_connection: "primary"  # name of S3 toolkit instance for blob storage
    s3_bucket: "resources"    # S3 bucket for uploaded files
    extract:                  # manage_resource extract limits (#1879); independent of max_upload_bytes
      max_member_bytes: 2147483648  # default 2 GiB
      max_total_bytes: 4294967296   # default 4 GiB
      max_members: 100000
      max_ratio: 500
```

## Core interface: Resource Store
```go
type Store interface {
    Insert(ctx context.Context, r Resource) error
    Get(ctx context.Context, id string) (*Resource, error)
    GetByURI(ctx context.Context, uri string) (*Resource, error)
    List(ctx context.Context, filter Filter) ([]Resource, int, error)
    Update(ctx context.Context, id string, u Update) error
    Delete(ctx context.Context, id string) error
}
```
