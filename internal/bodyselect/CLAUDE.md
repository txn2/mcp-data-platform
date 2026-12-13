# internal/bodyselect/

**`internal/bodyselect/`**: The `select` of `api_invoke_endpoint` and `api_export` (#3014): a JMESPath expression (`internal/jmespath`) applied to a parsed response body, or to each page of a walk. `New` compiles it before anything is sent, and refuses it on a call a transform covers: a transform masks fields by where they are in the whole body, and a selection can move or rename them first. Every error starts with `select: `, which the REST route answers with 400, and none holds a value from the response.
