# pkg/toolkit/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

**`pkg/toolkit/`**: Shared types for toolkit implementations

## Core interface: Toolkit Interface
```go
type Toolkit interface {
    Kind() string
    Name() string
    RegisterTools(server *mcp.Server)
    Tools() []string
    SetSemanticProvider(provider semantic.Provider)
    SetQueryProvider(provider query.Provider)
    Close() error
}
```
