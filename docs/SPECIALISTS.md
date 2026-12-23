# Agents and workflows

An agent defines a purpose, instructions and a set of permitted services. A workflow defines a reusable process executed by agents. The current catalogue format runs an ordered sequence of agent instructions against supplied input; Studio supports authoring and scheduling these bounded sequences.

Micro works with no catalogue. To install one, set MU_CATALOGUE_DIR to an absolute path containing agents/ and workflows/ and restart the process. This may be a local directory or a reviewed Git checkout. Configure a model that supports public requests (including a local OpenAI-compatible server). The catalogue never supplies credentials or a model. Only install definitions you intend to make discoverable on this server.

For Git sources, clone the chosen repository, check out a reviewed commit with git checkout --detach, and mount it read-only. No background fetch, installer script, repository account or hosted Micro subscription is needed. To update, stage a new reviewed checkout, validate it and switch the configured directory. To remove, unset the variable. Files are read at request time. Invalid files reject the snapshot. Each file is limited to 16 KiB and each folder to 1,000 entries.

## Files

Use a lowercase slug for each directory. Front matter is a JSON object delimited by lines of three dashes. JSON keeps lists and types explicit. Instructions remain Markdown.

    agents/editor/AGENT.md

    ---
    {"name":"Editor","description":"Shorten supplied text","services":[],"example":"Shorten this sentence."}
    ---
    Preserve facts. Return the edited text and call out ambiguous sentences.

    workflows/revise/WORKFLOW.md

    ---
    {"name":"Revise","description":"Edit and check","example":"Edit my draft."}
    ---
    1. editor | Rewrite the supplied draft.
    2. editor | Check the rewrite against the original and return the final version.

Services must be available in the runtime's public guest scope. An empty list disables tools. Unavailable dependencies hide a task. Standalone runs have no private tools, saved conversation, account profile or creator credentials. Input can still leave the device and may reach a model and public search providers. Never put secrets in catalogue files. A workflow has one to five sequential instructions. Each receives the original input and previous output. No shell, loops, nested workflows or automatic publication. Runs stop at a failed step. Completed calls can consume credits. The run budget is 50 seconds times the number of steps. Results include completed slugs. No durable resume.

## Studio workflows

Create a workflow in Studio → Workflows, or customize an installed
template into your own private copy. Select Micro (text only), an installed agent, or
one of your hosted agents with an explicit public-only service scope. Private-service,
unrestricted, app-specific and paid-session agents cannot be selected. Workflows use
supplied input and public tools only; they do not inherit private mail, calendars or chats.

Write one Markdown document. An optional first-level heading names the workflow.
Lists and subheadings stay together in one assistant request. Editing an existing
multi-assistant template preserves its assignments and dividers.

Save the document, then run now or schedule once, daily, weekdays or
weekly in your account timezone. Recurrence reuses the supplied input. Studio shows the
standard credit quote; public tool calls may add charges. Runs are queued using Micro's
existing durable scheduler, with results delivered to Inbox. If the definition, agent
scope, selected agent model or standard price changes, an outdated run stops and a
recurring schedule is paused. Cancel future occurrences or dismiss completed runs from
Studio. Completed steps can incur credits even if a subsequent step fails. Private
definitions cannot yet be published or exported; built-in daily briefs still use their
existing separate scheduler.

## Calling from an app

    if (window.mu?.agents && await mu.agents.available('editor')) {
      const result = await mu.agents.run('editor', draft)
    }

Use the equivalent mu.workflows methods for workflows. Both support list(). Request a run only on a user action. The sandbox asks for approval for each run and displays submitted text and the credit estimate. Keep the local UI useful when unavailable. GET /agent/run/catalogue lists metadata and credits_per_call. Authenticated POST to the same resource accepts kind, slug, input (up to 12,000 UTF-8 bytes), calls and credits (calls times credits_per_call). Browser requests require CSRF. A stale price or step count returns 409. The server reserves credits per step.

## Optional wallet jobs

On a distinct configured x402 host with a receiving address, set MU_PAID_JOBS to a JSON object such as {"editor":{"cents":5}}. Prices are integer cents from 1 to 10000. Only explicitly selected agents or bounded workflows are exposed. Check model spend before enabling. A job accepts POST /jobs/editor with {"input":"Shorten this sentence."}. Send no account credentials. Unpaid requests return a 402 challenge. Sign the quoted terms and repeat the same POST. The gateway verifies before inference, checks for a non-empty result, settles once and returns result and completed. It never reserves account credits for wallet work. Limit of eight concurrent jobs per process plus existing per-payer agent controls. Check settlement receipts before retrying after an ambiguous failure. Failed work can still cost the operator model tokens.

A short two-step or one-step workflow can be separately enabled with a key such as `"workflow/revise":{"cents":25}` in MU_PAID_JOBS and called at POST /jobs/workflow/revise with the same input body. Moving a slug into this namespace does not change existing agent routes. Workflows cannot opt into publication; jobs with more than two steps are not advertised. Synchronous execution has an overall 50-second budget (the host must also allow sufficient time for verification and settlement). Longer-running outcomes require a durable job protocol. Treat the price in this example as illustrative, not a recommended selling price.

For HTML-producing agents only, setting publish to true in operator policy also requires publish true in the request and metered app publishing. The existing app publisher validates the output before settlement, saves publicly under wallet ownership and returns the hosted URL. Use synthetic, publication-safe data. A disabled policy cannot publish. Disable jobs by unsetting MU_PAID_JOBS. This does not remove previously published apps.

## Distribution

Set X402_CONTACT_EMAIL only to a public business contact. GET /openapi.json on the developer host describes paid POST operations, example payloads and x-payment-info. The live challenge determines payment. The endpoints page, skill and /llms.txt include enabled jobs.

    curl -fsS https://your-host.example/openapi.json > openapi.json
    python3 scripts/marketplace.py openapi.json > drafts.json

The script prepares offline drafts. Review descriptions, origin, examples and prices before submission. Register the origin on Agent402 and x402scan. Check probe methods for each route before submitting to 402 Index, x402dash or x402 Trust. Never enable mutations via GET for a crawler. Choose one job for PayAPI and confirm its payout address. Run a funded canary only after the operator approves the spend. Check the payment response, delivered result and actual index status separately. Agentic Market uses Bazaar discovery after verified payment. PayAI has its own facilitator catalogue. Do not change facilitators solely for indexing.

## XYZ on Micro

With MU_CATALOGUE_DIR unset, the configured https://micro.mu origin uses the bundled XYZ snapshot. Other hosts can select it with MU_CATALOGUE_DIR=builtin:xyz. An explicit directory replaces the bundle. An explicitly empty setting disables it. Refresh from a reviewed XYZ commit using `python3 scripts/xyz-agents.py ../xyz` and review agent/xyz.json before merging. This includes portable definitions and their license. App sync does not update agent instructions.

Search `/agents` to start or resume a conversation. Installed assistants use
`/agent/xyz.<slug>` and can only use their declared public services. A normal chat
has conversation history. Opening a chat never schedules a run.

Use Studio → Workflows to save instructions, run them, manage recurring updates
and check delivery. Home → Recent → More → Background tasks opens `/work` for
individual tasks, scheduled task history and builds.
