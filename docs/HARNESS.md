# Workspace agent checks

Run `python3 scripts/eval-harness.py` from the repository root with Python
3.9+ and the Go toolchain. With dependencies cached, the checks need no model
keys. The runner defaults to GOMAXPROCS=1 and serial packages. A missing,
skipped or failed case fails the run. Rerun the printed test with go test
in its package for diagnostics. These contracts measure deterministic
behaviour. They do not measure recommendation quality or machine capacity.

## What belongs where

- Go Micro owns service discovery, tool dispatch, middleware, loop limits
  and model retries. See agent/native.go for how Mu composes those options.
- Mu owns account identity, accessible tools, provider choice, billing,
  conversation history and recipients. Keep native scope and principal
  enforcement at dispatch even when a model receives a filtered tool list.
- Move interrupted model turns onto Go Micro checkpoints once the framework
  can stop on uncertain writes. Scope storage and run IDs by account, set a
  retention policy for saved arguments and results, and test cross-account
  denial before enabling this. Keep local delegation disabled until the
  framework release includes inherited tool policy.
- Keep preparation, delivery and receipts in agent/exec. A completed model
  turn cannot prove an email arrived. For Morning Brief, interrupt after
  preparation, restart, then verify a single delivery of the saved result
  without regenerating it. Reconcile uncertain sends with the destination.

Before enabling this on a personal server, measure a full day of Brief
on one core. Record source age, peak memory, model calls, cost, time to
delivery and duplicate sends, including a simulated provider outage.
