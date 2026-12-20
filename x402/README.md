# x402 host

`internal/server` checks `x402.IsHost` once and delegates the configured host to
`x402.Handler`. Unknown host routes return 404; they never enter the consumer
router. Keep host-specific behavior here.

- The root package owns landing, tools, pricing, login, account, service tokens,
  OAuth consent, the dark shell and routing.
- `billing` owns credits, allowances, subscriptions, Stripe, crypto top-ups,
  usage and the browser checkout script. Both hosts call this implementation.
- `gateway` owns API credential normalization, wallet authentication, payment
  challenges, quota enforcement and settlement middleware on both hosts.
- `payment` owns the x402 protocol and facilitator client.

Account identity and credential persistence remain in `internal/auth`; the tool
catalogue and dispatcher remain in `internal/api`. No duplicate stores or ledger
migration are involved. Existing ledger filenames and webhook routes are kept.

Browser flow: sign up or sign in with a username/password, verify your email,
add credits or choose a
subscription, create a service token, then use it as `Authorization: Bearer …` on
this host's `/mcp` or `/api/v1/` endpoint. Checkout returns to the originating host.
Password signup rules, captcha, invite enforcement, rate limiting and verification
email delivery live in `registration` and are shared by both hosts. Stripe event
setup targets the primary configured origin, while checkout/portal returns use
the originating host. A bare `X402_HOST` denotes its public HTTPS origin; use an
explicit `http://` URL for an HTTP development host.

The `x402_session` cookie is host-only. Explicit API credentials take precedence;
the consumer `session` cookie is ignored. Service tokens use the shared account
and service scopes, not separate balances or identities. Token creation here is
limited to service access and a 90-day lifetime. Account management requires a
browser session and mutations require CSRF validation.

Direct x402 wallet payments still work without signing in. They settle per call;
requests authenticated with a service token use the shared credit balance.

## Optional discovery attribution

On the dedicated x402 host, a payment challenge advertises optional discovery
metadata in the `M3O-Discovery` response header and, for v2 when the header budget permits, in the
`m3o-discovery` extension (`info` and `schema`). Clients may send
`M3O-Discovery-Source: agentic.market` and
`M3O-Discovery-Via: router.example, client.example` on the first call and paid
retry, or append `source` and `via` to the extension's `info` when echoing it
into the paid v2 payload. Only report public hostnames actually known and safe
to share. Do not send full URLs, private hostnames, identifiers, or secrets.
Unknown values can be omitted; no metadata is required. The original source and
up to four ordered intermediaries are caller-reported, separate from the
HTTP Referer, Bazaar registration, payment chain and transaction. Micro ignores
invalid reports, prefers the explicit headers, and removes the extension before
contacting the facilitator. It never modifies pricing, signature validation or
funds flow based on attribution. Admin x402 groups receipts by reported source
(or separately labelled HTTP referrer when no source is reported); detailed
stages, receipts and CSV include the source and trail. Old entries remain valid.

### Reverse-proxy response headers

A v2 `PAYMENT-REQUIRED` header contains the base64-encoded challenge, including
Bazaar discovery schemas. It can exceed nginx's default upstream response
header buffer even when the Micro process is healthy. In the nginx location
proxying the x402 host, configure, for example:

```nginx
proxy_buffer_size 32k;
proxy_buffers 8 32k;
proxy_busy_buffers_size 64k;
```

Keep the buffers scoped to the appropriate virtual host/location, validate the
configuration with `nginx -t`, and reload nginx. An unpaid POST should return
402 with the complete `PAYMENT-REQUIRED` header, not 502. A large header can
mark an upstream failed; `no live upstreams` alone does not imply a Micro crash
or a traffic attack. Use the actual upstream listen address when checking
connectivity; compare direct and proxied requests and check the service journal.

## Public prices and provider estimates

The dedicated x402 host uses per-canonical-tool prices in
`internal/quota/x402.go`. Account credit charges remain in `quota.json`.
The public rate is used both for the challenge/verification and for the
REST discovery and OpenAPI catalogue. Unreviewed tools retain their previous
credit-derived public rate (minimum one cent). A multi-destination route
comparison has its own public price even though it shares the ETA credit
operation. Check the live 402 before signing any payment.

New settled public receipts attach provider call counts, model tokens and
estimated list-rate provider cost for text, Google Places, Google Routes
and Brave. The admin x402 summary shows the measured subset and estimated
contribution; older receipts and unmeasured providers are not treated as
zero-cost. These estimates exclude infrastructure, failed/unsettled calls
and provider-specific billing adjustments, and are not an invoice or a
profit statement. Provider terms, quotas and actual billed rates should be
reviewed independently before scaling the public endpoints.

## Operator economics

Admin → Usage → Economics combines the retained credit ledger and provider
estimates for the current and preceding 29 UTC calendar days. Current paid
periods include personal and group allowances, including exhausted or
cancel-at-end periods; they are not a current Stripe subscriber count or MRR.
The report distinguishes recorded Stripe gross top-up amounts, USDC credit
issuance, grants, creator credits and net service usage by funding source.
The existing app-order ledger contributes platform gross sales, connected creator gross sales and computed application fees, excluding revoked orders. These are not reconciled cash or fee settlements. Pending reservations are excluded; refunds are attributed to their recorded
date and may make a window's net amount negative. Unknown historical additions
and debits remain unclassified. Account deletion can remove ledger history.

The x402 breakdown covers the latest 1,000 retained receipts by kind and asset
(network), independent of the ledger window. Credit top-up settlements may also
be represented by credit issuance: never sum those figures. Provider cost
estimates are coverage-limited, not invoices. The report does not reconcile
subscription cash, external refunds, sponsorship, creator payouts, hosting,
taxes or payment fees. Use those separate records for financial reporting and
pricing decisions. The panel is admin-only, read-only and does not run a new
collector or change prices, allowances, settlement or service eligibility.
