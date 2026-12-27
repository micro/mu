# Mu as a personal computer

**Design proposal · December 2026** | [Whitepaper](/whitepaper.pdf) · [Current architecture](ARCHITECTURE.md) · [MUCP](MUCP.md)

Mu is the runtime. Micro is the assistant. A person can ask Micro for a list of projects, refine it, keep an interactive copy on Home and schedule a weekly digest. The thing they keep is a program and a view. They should be able to run it after changing the model or leaving the original host.

This document proposes the interfaces and a first implementation. Only the MUCP HTTPS binding and the existing product components described below are implemented. The example language, command interface and CLI commands are proposals.

## Three independently implementable contracts

| Contract | Question | Responsibility |
| --- | --- | --- |
| MuCI · Micro Command Interface | How does someone interact with the computer? | Accept text or program input, identify a run, deliver typed results and bind follow-up actions. |
| MuCL · Micro Computer Language | What computation should run? | Parse, validate and evaluate a program over named services. |
| MUCP · Micro Communication Protocol | How does a call reach another process? | Address an operation, carry typed data, correlate replies and report failures. |

The web console is a MuCI client. A terminal can implement the same contract with fewer presentation features. A messaging client can return a short list and a link. MCP remains a way to expose tools to a model. The meaning of each operation belongs to the service contract.

## One interaction

1. MuCI records “Show me the ten most popular Go projects created in the last seven days” in an account-owned thread. Micro can ask whether popularity means total stars or stars gained.
2. After the user chooses total stars, Micro proposes the source below using the operations visible to this caller. Direct program input starts at step 3.
3. MuCL parses the whole source, resolves contracts and validates fields, effects and limits. No service runs if the final line is invalid.
4. The runtime checks permissions at dispatch. A local binding uses the existing service gateway. A remote binding uses a supported MUCP operation. Either can refuse the request.
5. MuCI associates the returned rows with their source, observation time, coverage and program revision. The web client renders a list. Selecting “Compare” can create a temporary Micro app from a table, a selection control and a chart.
6. Refresh runs the same revision. “Exclude forks” proposes a new revision. Pinning preserves a reference to the chosen revision. Scheduling delivery adds a separate trigger, destination and grant.

```text
code search
where language is Go
where ageDays below 7
sort by stars descending
take 10
show as list
```

This example assumes a versioned repository snapshot with stable identifiers. A provider that exposes only one arbitrary page cannot promise a global top ten. Display partial coverage or reject the plan. Never silently substitute a ranking over the first page.

## Package ownership

Keep the repository root aligned with native product destinations. Home composes views, Inbox owns correspondence, Studio edits projects and Work presents durable execution. Adding a protocol, parser or network binding creates no navigation entry.

The module name `mu` already identifies the system. Use ordinary words for the jobs inside it. Match the Go package declaration to the last directory in its import path. Reserve MuCI, MuCL and MUCP for the public specifications. An implementation in another language can use its own naming conventions.

| Proposed import path | Go declaration | Responsibility |
| --- | --- | --- |
| `mu/internal/command` | `package command` | MuCI. Coordinate input modes, run events, approvals and result actions. Reuse thread and result identities. Keep HTML and device presentation in clients. |
| `mu/internal/language` | `package language` | MuCL. Own syntax, validation, execution and built-ins. Depend on a narrow resolver and caller supplied by the host. No model, web, storage or domain service imports. |
| `mu/internal/protocol` | `package protocol` | MUCP. Own message framing, discovery, correlation and binding rules. Keep product handlers outside the protocol. |

The existing HTTPS/JSON implementation is in `internal/mucp`. Rename it in place to `internal/protocol` in a separate implementation change. Update imports, tests and architecture rules together. Do not introduce a second protocol implementation. Preserve `mucp/1`, headers, public endpoints and `proto/mucp/v1`. Run the [MUCP conformance checks](MUCP-CONFORMANCE.md) before and after the move.

Use `protocol` because it defines what an exchange means. A future `network` package would own shared connection or transport mechanics if several bindings needed them. The initial layout needs neither that package nor a generic `core` parent.

| Existing package | Integration |
| --- | --- |
| `internal/server` · `package server` | Existing. Wire the interpreter, assistant, session store and service bindings. Keep policy in the current authorisation and service layers. |
| `internal/service`, `internal/tool` | Existing. Reuse service declarations, dispatch and tool exposure. Do not create another registry. |
| `internal/thread`, `internal/result`, `internal/app` | Existing. Reuse durable messages, typed embeds and the web renderer. |
| `internal/cli`, `agent`, `work`, `service/apps` | Existing. Supply terminal access, planning, durable work and app storage respectively. |

The current service package includes `MatchCommandsFor`, a matcher for up to four independent read clauses. It is not a pipeline interpreter. Keep phrase matching separate from explicit source. A parse failure must never fall through to model execution. A failed model plan must never fall through to a shell.

## Implementation sketch

The names below illustrate the ownership of Go interfaces. They are not a public SDK. Define each interface in the package that consumes it.

```go
// internal/language (package language)
type Host interface {
    Resolve(ctx context.Context, service, operation string) (Contract, error)
    Invoke(ctx context.Context, call Call) (Value, error)
}

type Interpreter struct { Host Host }

// internal/command (package command)
type Planner interface {
    Compile(ctx context.Context, request Request) (Source, error)
}

type Runner interface {
    Start(ctx context.Context, input Input) (RunID, error)
    Watch(ctx context.Context, id RunID, after uint64) (<-chan Event, error)
    Cancel(ctx context.Context, id RunID) error
}
```

A resolved contract includes the version, input and output types, effects, scope and retry semantics. A call carries validated arguments and a resolved operation. Identity comes from authenticated context. The local adapter can use `service.ResolveEndpoint` and `service.CallDynamic` after enforcing the same access, tool and charging rules as other callers. A public name alone cannot expose a private endpoint.

Keep session ID, program revision, run ID and MUCP exchange ID distinct. A run can involve many exchanges. Reconnection resumes a run from the last observed event sequence. Reauthorise each watch, approval and cancellation. Cancellation stops pending work and reports any uncertain external effects. A disconnected client does not imply cancellation.

## Language and interaction rules

- A newline passes the preceding value into the next step. `where`, `sort` and `take` run locally when coverage permits. `show as` requests a view with a text fallback.
- `each` applies a block to items with bounded concurrency. Preserve input order and report indexed failures. `reduce` consumes a sequence. Regroup only when the reducer promises associativity.
- `gather` collects independent reads in source order. In the initial design, blocks close with `end`. A failed branch is never an empty successful result.
- An ordinary refresh needs no model. Explicit inference operations can still use a model and consume credits. Check the run budget before dispatch.
- A Micro app contains a program revision, presentation description and permitted actions. A generated view may use registered components. Untrusted text cannot add executable HTML, grant permissions or select arbitrary callbacks. Keep the existing sandbox for custom applications.
- Events and schedules are triggers for saved programs. Use existing work infrastructure. A grant can expire independently of the program. A revoked location grant must prevent the next location read.

## First implementation and acceptance tests

1. **Read-only interpreter.** Add a fake provider and deterministic fixtures. Start with a call, filter, stable sort, limit and list rendering. Fail on ambiguous operations, malformed fields, writes and excessive limits before any call. Prove a test service can be added without altering the grammar.
2. **Console.** Connect an explicitly allowlisted service through the normal gateway. Exercise the same source through proposed `mu eval`, `mu console` and `mu run file.mu` commands. Check CLI name conflicts before registration. No model credentials should be needed.
3. **Assistant.** Compile a natural-language request into the same source. Compare the ordered records from model-generated source, direct input and an application. A denied operation stays denied on all three paths.
4. **Interactive results.** Reconnect from a second client, refresh without another planning call, pin to Home and reopen in Studio. Verify a text-only client can use the result. Check cancellation and revocation before enabling writes.
5. **Interoperability.** Export versioned source, contract requirements, view and trigger. Exclude secrets, author grants and conversation history. Import into an independent host, bind a different provider and run offline from the original assistant. Compare fixture IDs, error semantics and coverage. Reject unsupported versions explicitly.

Publish grammar fixtures, protocol traces and interaction transcripts alongside their specifications before claiming compatibility. Public interoperability should not require importing a Go package from this repository.
