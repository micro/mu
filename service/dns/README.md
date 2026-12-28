# DNS

Open /dns in Services to select a record type and look up a name.

In a signed-in Micro chat, enter `dns lookup example.org`,
`dns lookup example.org MX`, `dig example.org`, `dig example.org MX`
or `dns TXT _dmarc.example.org`. A is the default. A, AAAA, MX, TXT, NS,
CNAME and SOA accept a single fully qualified name. These commands use the
service gateway and skip model inference. Normal assistant access and quota
rules still apply.

The authenticated MCP tool `dns_lookup` accepts
`{"name":"example.org","type":"MX"}`. Answers include owner, type, TTL
(seconds) and record data. NXDOMAIN means the name does not exist.
NODATA means the resolver returned no matching answers.

By default the DNS service uses nameservers in /etc/resolv.conf and SMTP
keeps the Go system resolver. To use your own recursive resolver, set
MU_DNS_SERVER to a literal IP or IP:port (IPv6 with a port uses brackets).
This selects the upstream for the DNS service, outbound MX lookup and SPF
TXT and IP lookups. Test mail delivery before changing production settings.
Choose a resolver whose answers may be visible to signed-in users. Do not
point it at confidential internal zones. There is no public DNS listener,
zone management or resolver override in requests.
