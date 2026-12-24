# Copilot instructions

Before making changes, read the repository root `AGENTS.md` and `docs/AGENT_WORKFLOW.md`. These are the source of truth for Micro's product context, architecture, shared UX rules, investigation-first workflow, implementation discipline, verification, and safety boundaries.

Treat issues as connected product work, not isolated prompts. Follow parent/related issues and inspect the current code before proposing or implementing changes.

For cross-module, shared-UX, or architectural work, investigate first and produce a dependency-ordered plan before editing. Reuse canonical implementations; do not create parallel chat, composer, navigation, editor, or other shared interaction systems.

Inspect the actual `app.Module` type and declarations before changing module composition. Modules own domain capabilities; the platform owns the shared experience.

Verify complete user journeys across affected modules and mobile/desktop layouts. Report only tests and checks actually run, and state remaining gaps explicitly.

Do not release, deploy/restart production, spend paid-provider credits, change payments/credentials/secrets, or perform destructive data operations without explicit approval.