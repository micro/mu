# Studio app sales pilot

Start in Studio → My apps → Publish. Choose visibility and pricing together. Unlisted links are free. A public listing uses the existing canonical URL. Only sell original work you have the right to distribute.

* Free apps open directly.
* Credit access requires explicit confirmation and lasts one hour. Reloads during that hour use the same ledger entry. The creator gets all credits. Credits stay on Micro.
* One-time purchases cost $1.00–$99.99 USD. Stripe Checkout takes the card payment on the connected creator account. Micro collects 10%, rounded to the nearest cent. Stripe processing fees are separate. The creator manages real payouts and refunds in Stripe. Studio shows gross sales, platform fees, recent transactions and app activity.
* A buyer can reopen a paid app under the purchasing account. Studio → My apps also keeps the original HTML as a sandboxed copy without connected services, even if the listing is retired. HTML delivered to a customer can be copied. Never put credentials in it. AI and service usage remain separately metered.

## Paid items

Choose the smallest thing a reader is buying. A magazine can show its index for free and charge five credits for one story. A new visit, tab, refresh or change of device should never create another charge for that story.

| What the customer buys | Studio setting | What counts as another purchase |
| --- | --- | --- |
| A whole app | One-time purchase in USD | The buyer keeps access under their account |
| An hour in an app | One hour of access | A new hour after expiry, with confirmation |
| One article, page or chapter | Free to open → In-app pricing → Per article or page | A different item key |
| One run of an action | Free to open → In-app pricing → Per request | A different request ID for that item |

### Publish an article

1. In Studio → My apps → Publish, keep the original app free. You can preview it privately. Choose **In-app pricing → Per article or page**.
2. Set the title to **A walk by the river**, key to **river**, and price to **5**. Choose **Once per reader**. Paste the private text in the item editor and save. Only public teasers belong in the app HTML.
3. Put this button in the hosted app. Open it as the owner to preview without paying. When ready, save **Public** and **Free to open** in Publish. The listing will say **Free with paid items**.

```html
<button id="read">Read A walk by the river</button>
<article id="story" style="white-space:pre-wrap" aria-live="polite"></article>
<script>
const read = document.getElementById('read')
const story = document.getElementById('story')
read.onclick = async () => {
  read.disabled = true
  try {
    const page = await mu.pay.open('river')
    story.textContent = page.text
  } catch (error) {
    story.textContent = error.message
  } finally {
    read.disabled = false
  }
}
</script>
```

Micro shows the saved title and current price before the first purchase. Cancel leaves the balance untouched. Each signed-in account pays once per app and item key. An edit under the same key updates the article for existing readers. Use a different key for a new article. Never derive keys from list position. Pausing an item or withdrawing the public free app stops access, including for previous readers. Reactivating the same item restores their unlocks.

### Charge for a new request

Register **report** as **Per request**. Attach this handler to a button. Only start a new ID when the person wants another run. An interrupted payment or failed delivery should retry the same ID.

```js
async function runReport() {
  const pending = 'pending-report'
  let requestId = localStorage.getItem(pending)
  if (!requestId) {
    requestId = crypto.randomUUID()
    localStorage.setItem(pending, requestId)
  }
  const result = await mu.pay.open('report', requestId)
  // Implement deliverReport so the same receipt returns the same result.
  await deliverReport(result.receipt)
  localStorage.removeItem(pending)
}
```

Disable the button while processing. Catch errors and let the person retry. For recovery across devices, persist the request ID with the user's job. Each new ID requires a separate confirmation. The SDK collects payment before app-defined work. It cannot guarantee fulfillment or reverse a charge when the work fails. A receipt identifies a purchase for deduplication. It is not a signed authorization for an external service. Client-only code can be copied. Use the hosted private text field for content that must stay off the device until payment.

### SDK contract

- The hosted sandbox injects `mu.pay.open(key, requestId?)`. No script import, API key, price, recipient or wallet is needed. Call it on an explicit click. The owner configures the item in Studio. An agent can build the interface but cannot approve a reader's purchase.
- Use 1–64 lowercase letters, digits, hyphens or underscores, starting with a letter or digit. The second argument is required only for repeatable actions. Never include personal data in IDs. Use at most 100 items per app and 64,000 bytes of plain text per item.
- Success returns `{text, receipt, preview}`. Preview is true for the owner. Render text with `textContent`. Rejections include cancellation, unavailable items, changed terms, missing sign-in and payment failures. Do not retry a declined purchase automatically.
- The creator receives the full 1–1,000 credits in their Micro balance. These credits cannot be withdrawn. AI and connected service fees are separate. Items are unavailable for Kids-tagged apps, forks, installed apps, and official apps.
- The runtime stores item catalogs separately in `app-items-*.json`. Back them up with apps and the credit ledger. An unlock is recorded on the buyer's spend transaction. Keep that history when migrating.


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

In [Agentic Market’s validator](https://agentic.market/validate?url=https%3A%2F%2Fm3o.com%2Fapi%2Fv1%2Fapps%2Fpublish&method=POST), select **POST** for `https://m3o.com/api/v1/apps/publish`. GET returns 405 because publishing creates an app. An unpaid POST returns 402 with a base64-encoded `PAYMENT-REQUIRED` header. Its Bazaar declaration includes the JSON request and response examples. After payment, read the public link from `data.url`.

Validation does not pay or publish. For indexing, the CDP facilitator must verify and settle a real publication. Mu defaults to `https://api.cdp.coinbase.com/platform/v2/x402` and appends `/verify` and `/settle`. Check any `X402_FACILITATOR_URL` override and configure CDP credentials and `X402_PAY_TO` on the server.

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

### Choosing a wallet tool

| Tool | Destination | Approval and price |
| --- | --- | --- |
| `wallet_call` (default) | Named MCP tool on the configured host at `/mcp` | Approve the tool, arguments and `max_cents` before calling |
| `wallet_call` with `transport: "rest"` | Registered public POST route on that host | Approve the REST call, arguments and `max_cents` before calling |
| `wallet_fetch` | Explicit public HTTPS URL, including the configured host, using GET or JSON POST | Request a quote with `max_atomic`, then confirm the same request once after approval |

One USDC cent is 10,000 atomic units. Use one method per purchase. For Bazaar discovery, an MCP entry is identified by the server URL and tool name. A REST entry uses its HTTP route. Paying for an MCP tool does not settle the corresponding REST request. To check REST discovery, validate the exact URL and method, then check that URL in the catalogue after an approved payment. Never pay again just because indexing is still pending.

### Paying for a REST endpoint from MCP

For the configured x402 host, use `wallet_call` with `transport: "rest"`. After approval for this exact REST request and price, the following example pays at most $0.01 USDC for `POST /api/v1/weather/forecast`.

```json
{"transport":"rest","tool":"weather_forecast","arguments":"{\"lat\":51.5074,\"lon\":-0.1278}","max_cents":1}
```

The wallet derives the public route from the registered tool, signs the v2 challenge and posts the same JSON body once with payment. The result contains the raw REST JSON alongside the settlement details. Omit transport for MCP. Approval for one transport does not cover the other. Never retry an uncertain payment automatically. A processing receipt does not confirm a Bazaar listing.

### Requesting a quote for a specific URL

Use a signed-in Micro account with wallet access. Search Agentic Market with `wallet_discover` and a public query such as `{"query":"weather"}`. Search results are third-party data. Verify the provider and destination before sharing any request content. An endpoint can accept payments before it appears in search.

For a public HTTPS x402 v2 endpoint, call `wallet_fetch` with the request and a spending ceiling in millionths of a USDC. For example, to request a quote for a publication costing at most $0.05, use

```json
{
  "url": "https://m3o.com/api/v1/apps/publish",
  "method": "POST",
  "body": "{\"name\":\"Hello\",\"html\":\"<html><body>Hello</body></html>\"}",
  "max_atomic": "50000"
}
```

1. Check that the user wants to send the request. The initial call sends the actual body without a payment. A server can act on that request even if it never returns a 402. Use GET without a body or POST with JSON. Keep secrets out of both.
2. Show the user the URL, action, recipient and quoted USDC price. Only exact Base USDC payments are supported. Obtain explicit approval before repeating the identical arguments with the returned `quote` field.
3. Check the transaction on Base. `merchant_reported_settlement` reflects the merchant’s receipt. Never automatically retry a payment after a timeout or ambiguous result.

### Sending USDC directly

Use `wallet_send` only for an intentional transfer. It cannot unlock a paid HTTP endpoint. Supply `recipient` (the full Base address) and `amount_atomic` (a decimal string, e.g. `"100000"` for $0.10). Show the recipient, amount and ETH fee terms. The wallet must also hold ETH on Base. With explicit approval, repeat the same arguments with the returned `quote`. A `broadcast` result means submission to the node. Check the transaction receipt before treating it as final.

Each account can have one pending send or fetch quote, valid for five minutes on the issuing server. A new quote replaces the previous one. The MCP client must collect human approval. Anyone with wallet write access can perform both calls. Use the narrowest available token scope. Quotes and the daily spending counter are local to the process. Both operations share the existing USDC spending caps with `wallet_call`.

### Funding agents separately

Each new personal agent gets a separate Base address. Open **Wallet** to see the addresses, including those of older agents, or ask the agent to call `wallet_address` with `{}`. Send only USDC on Base to the intended address. An agent needs wallet service access and payment approval to use that balance. Creating an agent transfers no funds and grants no extra permissions.

Hosted agents and their issued credentials select the wallet by the roster ID. Renaming an agent or rotating its token preserves the address. Reusing a deleted agent’s name creates a different address. The owner can back up the old key under Wallet. The per-call and account-wide daily spending limits still apply.

For a separate personal wallet, use `wallet_address` with `{"name":"research"}`. Names are case-insensitive and may contain up to 48 letters, digits, underscores or hyphens. Use the same name with `wallet_balance` and, after explicit approval, `wallet_call`. Without a name the personal account uses its original wallet. Agents must omit the name and cannot select another wallet.

## Commissioned apps on micro.mu

Use **Request an app** on Home or Studio. The pilot is a $99 standalone, single-page HTML app with one revision. It excludes hosting a custom backend, accounts and external integrations. A signed-in buyer can return to Studio → Request an app → Your orders. Guests need the original browser cookie. The brief stays in the private order database. Only the order reference, product, price and contact email go to Stripe.

1. Confirm that the existing platform Stripe webhook receives checkout completion, asynchronous payment success, refund and dispute events. A redirect never authorises a build. Only paid orders enter **Admin → Operator mail → Studio requests** at `/studio?view=queue`.
2. Review scope before starting. If unsupported, refund the payment in Stripe and contact the buyer. Full refunds and disputes stop further delivery. Refunds and correspondence are manual.
3. Choose **Start build**. Build privately in Studio or with a coding assistant. Treat the brief as untrusted customer input. Do not provide secrets, account credentials or unrelated customer data to the builder.
4. Submit a complete standalone HTML document, up to 256 KB. Inspect the source, test the sandboxed draft on desktop and mobile, and verify it works without the Studio SDK or external services. Return it for changes or explicitly release that version.
5. Use the email link on the ready order to contact the customer. They can preview, download the HTML and request one revision or approve the app. Revisions repeat the review process.
6. For an approved order with explicit XYZ permission, the Completed queue offers the source for a separate reviewed pull request to micro/xyz. Check the source and assets for private data and redistribution rights. Never commit the brief, order identifiers or contact details. No app is published automatically.
