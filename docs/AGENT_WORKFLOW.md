# Agent engineering workflow

This document defines how coding agents should work in Micro. It supplements the product and architecture context in the root `AGENTS.md`; it does not replace it.

## Core expectation

Work on Micro as one coherent product, not as a sequence of isolated tickets. Before changing code, understand the product intent, current architecture, existing implementations, shared interaction patterns, and relevant decisions. Prefer extending or reusing the canonical implementation over adding another one.

## Required context before implementation

1. Read the root `AGENTS.md` and the relevant sections of `docs/ARCHITECTURE.md`.
2. Read the issue and its linked parent, related issues, PRs, and recent decisions. Follow links rather than assuming the issue contains all context.
3. Inspect the actual code: package ownership, module declarations, routes, shared components, service contracts, tests, and callers. Search for existing implementations before creating new ones.
4. Trace the complete user journey across the relevant modules and clients. Consider mobile and desktop, signed-in and fresh-account states, permissions, persistence, errors, and empty states as applicable.
5. Identify the source of truth and canonical owner for each concept touched. Do not create duplicate state, routes, components, abstractions, or competing ways to do the same thing.

## Understand first; change second

For any task that crosses package boundaries, changes shared UX or architecture, or has ambiguous scope, begin with an investigation and implementation plan before editing.

The investigation must state:
- the user outcome and relevant product decision;
- the existing implementation and its ownership;
- shared components/services/contracts that should be reused;
- affected modules, routes, clients and data flows;
- inconsistencies, conflicts, migration or compatibility risks;
- a dependency-ordered plan and how each step will be verified.

Do not start implementation if the architecture or product intent is materially ambiguous. Ask a focused question or document the unresolved decision. For small, local, unambiguous fixes, perform this investigation proportionately and proceed.

## Product architecture and `app.Module`

`app.Module` is the module composition boundary. Inspect its real definition and current declarations before relying on examples or inventing fields. Modules declare what they contribute; the platform composes the overall experience.

- A module owns its domain, data and domain-specific behaviour.
- Shared shell, navigation, route metadata and common interaction patterns have canonical platform ownership.
- Navigation and views should be composed from module declarations where the architecture supports it; avoid parallel hard-coded registries.
- Do not introduce a second owner for an existing concept or move responsibilities across packages without an explicit architectural reason.
- Keep domain boundaries clear: for example, creating workflows belongs to Studio; running and tracking work belongs to Work; reusable capabilities belong to Services.

## One platform, one interaction model

Implement shared interactions once and reuse them across modules. This includes chat/conversation UI and composer, message rendering, search, lists, menus, dialogs, editors, forms, notifications, loading/empty/error states, and responsive navigation.

For example, Home, Studio, Apps and agent surfaces must not each grow their own subtly different chat implementation. Use the canonical chat capability with explicit context/configuration. Context may change the data or available actions; it must not fork the interaction model.

Use established products as references for principles, not as branding to copy:
- Apple: clarity, consistency, hierarchy, restraint, predictable behaviour and considered defaults.
- Gmail: information organisation, scanning, lists, search, navigation and managing complexity without clutter.
- ChatGPT and Claude: focused conversation, composer behaviour, readable responses, tool progress and continuity.

Micro's own visual direction remains restrained, mobile-first, fast, and consistent with its established warm paper-white / black / white / grey palette. Do not add decorative chrome, unnecessary cards, heavy shadows, tracking, or dependencies.

## Implementation discipline

- Prefer the smallest coherent change that improves the whole journey.
- Reuse existing components and contracts. If a shared primitive is missing, establish one at the correct ownership boundary before adding multiple consumers.
- Avoid giant shared components filled with page-specific conditionals. Prefer small explicit inputs, slots, and composable primitives.
- Do not solve a local symptom by adding a parallel abstraction or special case when the underlying shared behaviour should be fixed.
- Preserve public URLs, APIs, data formats, permissions and existing user data unless a migration is designed and tested.
- Keep changes scoped and reviewable. Split work by dependency and ownership, not into arbitrary disconnected tickets.
- Update canonical documentation when a durable architectural or UX decision changes.

## Verification is product-level

Passing unit tests is necessary but not sufficient. Verify:
- the requested user outcome end to end;
- reuse of canonical components and ownership boundaries;
- consistency across all affected modules and clients;
- mobile and desktop behaviour;
- permissions, account isolation, persistence and revocation where relevant;
- loading, empty, error, cancellation and retry behaviour;
- regression tests for the shared primitive and its consumers.

Run the relevant focused tests, then broader checks appropriate to the change. Report exact commands and outcomes. Do not claim tests, visual checks, or manual verification that were not actually performed. If a browser or environment is unavailable, say so and provide the remaining verification steps.

## Working with issues and multiple agents

- Treat GitHub issues as durable intent and coordination, not isolated specifications. Read parent/related issues and keep implementation aligned with them.
- For a broad outcome, maintain one coherent plan and dependency order. Use child issues or PRs for implementation slices, each linked to the parent and sharing the same architecture.
- Do not have parallel agents independently redesign or modify the same shared primitive, package boundary, or navigation system. Establish ownership and sequence first.
- Before opening a PR, inspect nearby open PRs and avoid duplicate or conflicting work. Rebase or coordinate when shared files overlap.
- PR descriptions should explain the user outcome, architectural fit, files changed, tests run, screenshots for UI changes where possible, and remaining risks.
- Do not close a parent issue merely because a subset of tasks or documentation is complete. Verify its acceptance criteria.

## Autonomy and safety

Agents may make routine, scoped code and documentation changes, add tests, and prepare reviewable PRs. Do not release, deploy/restart production, spend paid-provider credits, alter payments, credentials or secrets, perform destructive data operations, or make other high-consequence changes without explicit approval.

Keep model usage, retries, concurrency and background activity bounded. No unbounded autonomous loops or hidden recurring work. Make long-running work observable and cancellable.

## Completion report

Every substantial task must report:
1. What changed and why.
2. How it fits the existing architecture and which shared implementations it reuses.
3. Exact files and PRs/issues involved.
4. Tests and verification actually performed, with results.
5. Known gaps, risks, and decisions still needed.

Do not equate a merged PR or green CI with a successful product outcome.