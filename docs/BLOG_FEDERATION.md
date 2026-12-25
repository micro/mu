# Blog federation

WebFinger, actor profiles, public post objects and outboxes are readable without
enabling delivery. Use the stable account ID in `acct:alice@example.org`.
The outbox contains Create activities wrapping an Article for titled posts and
a Note for untitled ones. Private and hidden posts are excluded.

To enable public follow requests and delivery for specific authors, configure
`MU_DOMAIN=example.org` and `BLOG_FEDERATE_USERS=alice,bob` and restart. Only
enable authors who want their new public posts copied to other servers.
Use HTTPS and preserve the original Host, Date, Digest, Signature and request
target at the proxy. Keep the account signing keys and follower records in the
instance's private activitypub data directory in backups.

This initial profile supports signed Follow and Undo of an embedded Follow.
It resolves a public HTTPS actor with a single RSA key and same-host inbox.
Redirects, custom ports and authenticated actor fetches are unsupported.
The server signs Accept and sends new public articles on a best-effort basis.
There is a limit of 1,000 followers per author. Delivery has no persistent retry
queue. Existing remote copies can survive edits, hiding or deletion. No remote
replies, shared inbox, Update or Delete delivery yet. An unsupported inbox
operation returns an error. Test on a staging domain before enabling delivery.
