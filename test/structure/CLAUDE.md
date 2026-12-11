# test/structure/

Moved here verbatim from the root CLAUDE.md (#2957); it loads when a file in this directory is read.

## The Noop Loophole (AI Verification Requirements, item 5)

**The Noop Loophole**: A noop implementation satisfies compile checks, passes tests (returns nil), gets imported (not dead), and wires into the platform — yet does nothing. This is the most insidious form of vaporware because every automated gate reports green. `TestNoopOnlyInterfaces` closes this loophole by requiring that any interface with a noop also has a real implementation that performs actual work.
