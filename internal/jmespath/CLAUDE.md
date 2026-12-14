# internal/jmespath/

**`internal/jmespath/`**: The JMESPath evaluator behind the api gateway's `select` (#3014). An expression comes from any caller, so one is compiled under a length and nesting limit and run under a step and a memory limit, and a result is measured as it would be rendered, each value counted everywhere it appears. `go-jmespath` has no such limits: a 137-byte expression (`@|[@,@][]|[@,@][]...`) allocated gigabytes and a long run of `(` overflowed the stack, which ends the process. An error names the expression, a position or a type, never a value from the data.
