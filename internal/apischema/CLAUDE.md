# internal/apischema/

**`internal/apischema/`**: The JSON Schema of the api gateway's tool inputs (`api_discover`, `api_invoke_endpoint`, `api_export`), with the `paginate` and `select` fragments the last two share. Every schema is closed at the top level, so a misnamed argument is refused rather than dropped; `TestAPISchemas_ClosedAndInSyncWithInputStructs` in `pkg/toolkits/apigateway` holds each to the struct its handler decodes into.
