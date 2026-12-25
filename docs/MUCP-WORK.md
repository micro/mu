<!-- SPDX-License-Identifier: Apache-2.0 -->

# Delegating work across runtimes

Draft for discussion, unimplemented. This optional profile uses the [HTTPS binding](MUCP-HTTP.md).
Existing clients continue to use [Assistant.Submit](MUCP-RUNTIME.md).
A useful interoperability test is asking a second operator to test a public commit,
going offline, then collecting the result from another device.

## Address and authority

A destination consists of an HTTPS origin, a local actor ID and a named capability.
The user chooses the origin. DNS locates it and TLS authenticates it. Discover the
primary contract with GET / and Micro-Protocol mucp/1. Only use this profile if
the contract explicitly advertises mu.work.v1. Never infer support from a hostname.

On service work, Work.Discover takes an actor ID and returns authorized capabilities,
input and output schema identifiers, maximum duration, retention and approval requirements.
Use a grant issued for this origin, caller, actor and capability with an expiry and
a cost ceiling (zero by default). No implicit onward delegation. Never forward a
home session cookie, source control credential or another server's bearer token.
If work requires payment, return a quote before accepting work. Approval binds the
quote ID, input and maximum charge. Expired quotes require fresh consent.

## Example submission

    POST / HTTP/1.1
    Host: builds.example.org
    Micro-Protocol: mucp/1
    Micro-Service: work
    Micro-Endpoint: Work.Submit
    Micro-Id: request_00000001
    Authorization: Bearer <destination grant>
    Content-Type: application/json

    {"messageId":"test_00000000001","actor":"builder","capability":"test.v1",
     "input":{"repo":"https://github.com/micro/mu","commit":"ff5219bfa6a020f29d6d2adc76f8a1395ea9f485"}}

Persist acceptance before returning {"id":"op_123","state":"queued","revision":1}.
Scope messageId to the authenticated caller and actor for at least seven days.
Retry lost replies with a fresh Micro-Id and identical payload. Return the existing
receipt on replay and reject changed payloads under the same key with 409.
A single receipt does not guarantee exactly-once external effects. Propagate
idempotency keys to downstream writers or reconcile uncertain results before retry.

## Recovery and cancellation

Work.Read and Work.Cancel accept {"id":"op_123"}. Check caller ownership on every
request. Return the same shape as Submit, increasing revision on each change.
Clients poll with backoff, respect Retry-After and ignore stale revisions.
Queued work can start, expire or be cancelled. Running work can succeed, fail,
expire or be cancelled. Cancellation requests stop future steps. A completed
operation wins a race with cancellation. Return its terminal receipt on retries.
Report any committed effects even on failure. Revocation stops new effects.

Success includes typed output and optional artifacts with opaque IDs, media type,
byte length, SHA-256 and expiry. Work.Artifact takes operation and artifact IDs
and returns authorized bounded chunks with offset and total length. Verify the
assembled digest before use. Never execute returned content automatically.

Before enabling this profile, test two independent servers with dropped replies,
conflicting retries, wrong audiences, cross-account reads, expired quotes,
cancellation during a write, worker restart and a corrupt artifact.
