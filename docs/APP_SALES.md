# Studio app sales pilot

Start in Studio → My apps → Publish. Choose visibility and pricing together. Unlisted links are free. A public listing uses the existing canonical URL. Only sell original work you have the right to distribute.

* Free apps open directly.
* Credit access requires explicit confirmation and lasts one hour. Reloads during that hour use the same ledger entry. The creator gets all credits. Credits stay on Micro.
* One-time purchases cost $1.00–$99.99 USD. Stripe Checkout takes the card payment on the connected creator account. Micro collects 10%, rounded to the nearest cent. Stripe processing fees are separate. The creator manages real payouts and refunds in Stripe. Studio shows gross sales, platform fees, recent transactions and app activity.
* A buyer can reopen a paid app under the purchasing account. Studio → My apps also keeps the original HTML as a sandboxed copy without connected services, even if the listing is retired. HTML delivered to a customer can be copied. Never put credentials in it. AI and service usage remain separately metered.

## Micro-owned apps

Original apps owned by the instance operator or an administrator use STRIPE_SECRET_KEY and STRIPE_WEBHOOK_SECRET with the existing /stripe/webhook. No Connect account or marketplace fee applies. Ensure the existing endpoint receives checkout.session.completed, checkout.session.async_payment_succeeded, charge.refunded and charge.dispute.created. Verify purchase and refund in test mode before going live. Back up market.db with the app store. Without Connect, other creators can publish free apps and hourly credit passes.

## Optional third-party cash sales

1. Use a staging instance with a public HTTPS origin. Enable Stripe Connect for Standard accounts and direct charges. Start with Stripe test keys. Keep test and production databases separate.
2. Set STRIPE_SECRET_KEY. Register a **connected accounts** webhook at /stripe/connect/webhook for checkout.session.completed, checkout.session.async_payment_succeeded, charge.refunded and charge.dispute.created. Store its signing secret as STRIPE_CONNECT_WEBHOOK_SECRET. Keep the existing platform billing webhook separate.
3. Back up market.db in the Mu data directory using SQLite's backup mechanism. It stores connected account IDs, purchases and original HTML. Preserve it alongside the app store and credit ledger. Run a single instance with persistent storage for this pilot.
4. In Studio → Sales, finish seller onboarding. Confirm both charges and payouts are enabled. Create a $4.99 listing. From another account, cancel a checkout, retry, pay with a Stripe test card, then refresh and reopen. Confirm one sale and a $0.50 application fee. Check an unrelated account cannot open the original. Test a full refund and confirm access is revoked.
5. Verify payout eligibility, refund handling, platform fee refunds, taxes and seller terms for the pilot before enabling live keys. In Stripe, explicitly handle the application fee when refunding a direct charge. A dispute suspends access. Resolve won disputes manually during this pilot. Partial refunds retain access. Sales figures exclude revoked purchases and are not a bank reconciliation.
6. Switch to live credentials and the live connected webhook only after testing. Without Connect configuration, third-party cash checkout stays disabled. Existing purchases remain readable.

## First cohort

Start with Project Quote for freelancers and Bond Garden for parents. Test pricing with adults. Keep the Kids launcher free. Share each canonical link with a relevant audience once the seller account is ready.

Suggested invitation for existing builders

> Have a small HTML app you made with ChatGPT, Claude or Codex? Bring it to Micro Studio, publish it at a permanent link and set a one-time price. We'd like to help ten creators make their first sale. What have you built, and who would use it?

Count distinct owners with a paid order in market.db. Track repeat buyers, refunds, application fees and actual generation costs separately. Validate ten independent first sales before expanding the pilot.

## Publishing through an assistant

With a Micro account, send existing HTML to apps_create. It defaults to private. Set public to true when the creator asks to publish, or change visibility later with apps_share. Both are free by default. AI generation through apps_build costs 39 credits and each apps_edit costs 10 credits. A build with two edits is 59 credits.

For a wallet without an account, call apps_publish on the configured x402 host via MCP or POST /api/v1/apps/publish. The default fee is $0.05 per new public app. No AI generation, paid listing or automatic Showcase submission is included. Send finished HTML only, with no credentials or private data.

```json
{"name":"Hello","description":"A greeting","html":"<!doctype html><html><body><h1>Hello</h1></body></html>"}
```

Read the 402 challenge, approve the exact amount and retry with a signed x402 payment. Save the returned URL, slug and payment receipt. A new payment is a new publication. If a payment settles but saving fails, retain the transaction reference for reconciliation. The owner identity is the verified payer wallet.

For discovery, configure X402_HOST, MU_DOMAIN, X402_PAY_TO and the CDP facilitator with x402 v2. Use a separate funded wallet to perform one publication. Inspect EXTENSION-RESPONSES for the Bazaar result and confirm the listing independently in Agentic Market. A successful local payment simulation does not establish listing status.

### Paying from a Micro wallet

For a paid publication through the configured x402 host, call `wallet_call` with a signed-in account and wallet write access. This spends real Base USDC. Use `apps_create` with `public: true` for free account publishing. Obtain the user's approval for the exact content and spending limit first.

```json
{
  "tool": "apps_publish",
  "arguments": "{\"name\":\"Hello\",\"html\":\"<html><body>Hello</body></html>\"}",
  "max_cents": 5
}
```

The wallet signs on the server for the configured recipient only. The response includes the tool result, transaction ID and amount in millionths of a USDC. Check settlement before retrying a timeout. The per-call and daily caps also apply. The daily counter is local to the running process.
