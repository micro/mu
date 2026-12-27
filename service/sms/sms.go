// Package sms is a phone number: text somebody, and read what they text back.
//
// Mail is here because a sending domain is not something a caller can casually
// acquire — an SMTP server with DKIM and a reputation is weeks of work and a
// standing relationship with a provider. A phone number is the same argument
// and harder: you cannot get one without a company, a billing relationship and,
// in most countries, a registered sender identity. Email and the phone are the
// two addresses everybody has, and only one of them was here.
//
// What makes this different from every other service in the catalogue is that a
// mistake costs money and reputation in the same instant. A search that runs
// twice wastes a fraction of a cent. A text sent to the wrong number cannot be
// recalled, is charged either way, and a few thousand of them gets the sending
// number blocked by carriers — for everybody on the instance, not just whoever
// sent them. So the rules below are not defensive programming, they are the
// service:
//
//   - Verifying a number is what routes it: prove a number is yours and texts
//     arriving from it reach your account rather than whoever last texted it.
//   - Only to countries the operator allows, because a text to a premium
//     destination costs fifty times what one to a mobile does, and those ranges
//     are where revenue-share fraud lives.
//   - A daily cap per account, tighter for an account nobody has vouched for
//     yet. Zero turns sending off instance-wide.
//   - The same message to the same number twice in a row is refused. A price
//     stops somebody who has to pay; it does nothing about a loop.
//   - STOP is honoured forever, per number, without asking anybody.
//   - Signed in only. An anonymous caller paying per message over x402 is still
//     a spammer, and the number's reputation is not something a payment can
//     make whole.
//
// There was one more, and it is gone: you could only text a number already in
// your contacts, verified as yours, or one that texted you first. It sounded
// careful and bought nothing — contacts_add takes a number and a name, so two
// calls defeated it, and meanwhile it made "text this person" a thing an agent
// could not do. It was also stricter than Twilio itself, which sits underneath
// and lets a funded account text anyone. A rule an attacker steps over and a
// user trips on is not a control.
//
// What replaces it is what actually holds: money, rate, consent and a ban
// button. SMS_KNOWN_ONLY brings it back for an operator who wants it.
//
// The price does the rest of the work; see quota.json.
package sms

import (
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/contacts"
	"mu/internal/phone"
	"mu/internal/quota"
	"mu/internal/settings"
	"mu/internal/userdb"
)

const (
	ns       = "sms"
	msgs     = "messages" // what was sent and received
	numbers  = "numbers"  // numbers this account has verified as its own
	optouts  = "optouts"  // numbers that said STOP — instance-wide
	routes   = "routes"   // number → the account an inbound reply belongs to
	sends    = "sends"    // provider message id → the message it names
	claims   = "claims"   // number → the account that proved the number is theirs
	instance = "instance" // what the instance owns rather than any account

	maxBody     = 480 // as long as one call may be
	maxSegments = 3   // and the most segments we will pay for in one
)

// Message is one text, in or out.
type Message struct {
	ID        string `json:"id"`
	Direction string `json:"direction"` // "out" or "in"
	Number    string `json:"number"`    // the other end, always E.164
	Text      string `json:"text"`
	Segments  int    `json:"segments"`
	// Channel is which carrier this rode on: empty for a text, "whatsapp" for
	// WhatsApp. Empty rather than "sms" so every message written before there
	// was more than one channel reads correctly.
	Channel string `json:"channel,omitempty"`
	// SID is the provider's own id for the message, on the ones this instance
	// sent. It is what a delivery receipt names, and it is the only way one
	// finds the message it is about — see status.go.
	//
	// A separate field from ID, which is this record's id here. Send used to
	// overwrite ID with the SID on the value it returned and leave the stored
	// record alone, so the same field meant one thing to whoever had just sent
	// a message and another to whoever read the history back.
	SID string    `json:"sid,omitempty"`
	At  time.Time `json:"at"`
	// Status is the last thing the provider said became of it: queued, sent,
	// delivered, undelivered, failed. Empty on an inbound message, and on an
	// outbound one until the first receipt arrives.
	Status string `json:"status,omitempty"`
	// StatusAt is when that was said, which is the half of "slow" that is not
	// ours. At is when we handed the message over; the gap between them is the
	// carrier's.
	StatusAt time.Time `json:"status_at,omitempty"`
}

// Took is how long the provider had the message before it reported this status,
// or zero where nothing has been reported.
func (m Message) Took() time.Duration {
	if m.StatusAt.IsZero() || m.At.IsZero() || m.StatusAt.Before(m.At) {
		return 0
	}
	return m.StatusAt.Sub(m.At)
}

// ── Numbers ─────────────────────────────────────────────────────

// Senders are the numbers this instance can send from, in the order configured.
//
// More than one, because one number does not serve two countries. A US long
// code texting a UK handset is filtered or dropped by UK carriers, and a UK
// number texting a US handset is blocked outright unless it is registered
// American traffic — so "send from our number" is only a sentence in a country
// that has a number. TWILIO_FROM takes a list, and the one matching the
// destination is used.
func Senders() []string {
	var out []string
	for _, part := range strings.Split(settings.Get("TWILIO_FROM"), ",") {
		if n := e164(part); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// From is the first configured number — what the page shows and what an agent
// is told to expect a reply on. FromFor is what actually sends.
func From() string {
	if s := Senders(); len(s) > 0 {
		return s[0]
	}
	return ""
}

// FromFor picks the number to text a destination from: the one in the same
// country, or nothing.
//
// Nothing, rather than falling back to whichever number is first. A message
// sent from the wrong country is charged at the international rate, arrives
// looking like a foreign stranger if it arrives at all, and cannot be replied
// to — a clear refusal is worth more than a delivery receipt for a message
// nobody read.
func FromFor(to string) string {
	digits := strings.TrimPrefix(e164(to), "+")
	best, bestLen := "", 0
	for _, cc := range allowedCountries() {
		if !strings.HasPrefix(digits, cc) {
			continue
		}
		for _, s := range Senders() {
			if strings.HasPrefix(strings.TrimPrefix(s, "+"), cc) && len(cc) > bestLen {
				best, bestLen = s, len(cc)
			}
		}
	}
	return best
}

// Ours reports whether a number is one this instance sends from.
func Ours(number string) bool {
	n := e164(number)
	for _, s := range Senders() {
		if s == n {
			return true
		}
	}
	return false
}

// messagingService is Twilio's own sender pool, if the operator uses one.
//
// It is the better answer for more than one country: Twilio holds the numbers,
// and with Geomatch on it picks the one whose country matches the handset —
// the same rule as FromFor, applied by the party that knows which of your
// numbers are registered for what. Set it and the numbers below are only used
// to say what a reply will come from.
func messagingService() string {
	return strings.TrimSpace(settings.Get("TWILIO_MESSAGING_SERVICE_SID"))
}

// Configured reports whether this instance can send at all.
func Configured() bool {
	if user, pass := credentials(); user == "" || pass == "" {
		return false
	}
	return messagingService() != "" || len(Senders()) > 0
}

// Missing names what is not configured, one thing at a time.
//
// The page said "no phone number configured" for every kind of absence, which
// sent an operator to look at the number when the number was fine and the
// credential beside it was empty. Four separate settings have to line up and
// only one of them is a phone number.
func Missing() []string {
	var out []string
	if strings.TrimSpace(settings.Get("TWILIO_ACCOUNT_SID")) == "" {
		out = append(out, "TWILIO_ACCOUNT_SID — the account, which starts with A then C")
	}
	if _, pass := credentials(); pass == "" {
		out = append(out, "TWILIO_AUTH_TOKEN — the account's auth token, or an "+
			"API key in TWILIO_API_KEY and TWILIO_API_SECRET to send with")
	}
	if messagingService() == "" && len(Senders()) == 0 {
		out = append(out, "TWILIO_FROM — a number to send from, one per country served")
	}
	return out
}

// CanReceive reports whether an inbound message can be verified as genuine,
// which is the difference between receiving texts and refusing all of them.
//
// Separate from Configured because the two need different credentials and the
// gap between them is invisible: sending takes an API key, a signature takes
// the account's own auth token, and a setup with only the first sends happily
// while every reply is rejected.
func CanReceive() string {
	if AccountSID() == "" {
		return "TWILIO_ACCOUNT_SID is not an account — an API key (SK…) belongs in " +
			"TWILIO_API_KEY and TWILIO_API_SECRET, and this wants the AC… account it belongs to"
	}
	t := authToken()
	if t == "" {
		return "TWILIO_AUTH_TOKEN is not set to the account's auth token, which is the only " +
			"thing a webhook signature can be checked against"
	}
	// An account auth token is thirty-two hexadecimal characters. An API key
	// secret is the same length and is not hex, which is the whole of the
	// confusion this service has already been through once — and the two are
	// indistinguishable by eye in a settings form. Checking the shape says so
	// without printing a secret or having anybody read one out.
	if !looksLikeAuthToken(t) {
		return "TWILIO_AUTH_TOKEN is not shaped like an account auth token — those are 32 " +
			"hexadecimal characters, and this is " + strconv.Itoa(len(t)) +
			" characters with others in it, which is what an API key secret looks like"
	}
	return ""
}

// e164 normalises a number to +<digits>.
//
// Everything downstream — the allowlist, the opt-out list, matching an inbound
// message to a contact — compares numbers as strings, so they have to be the
// same string. "+1 (555) 010-9999", "+15550109999" and "+1-555-010-9999" are
// one number and would otherwise be three.
// e164 is internal/phone's, and so is everything below about who a number
// belongs to. A phone number is a phone number whether it is carrying a text or
// a WhatsApp message, and service/whatsapp had to import this package to say so.
// e164 is the one way a number becomes a number here.
//
// Every entry point runs it — Send, StartVerify, Confirm — rather than each
// caller remembering to. The page did remember and /account did not, so a UK
// number typed as 07700900123 reached countryAllowed as "0…" and came back
// "this instance does not send to 0…". One implementation, several doors, and
// the door that forgot was the newest one.
//
// A number with no country code is refused unless SMS_DEFAULT_COUNTRY says
// which one to assume. Deriving it from the number this instance texts from
// was tried and is wrong: an instance may send from more than one country —
// TWILIO_FROM is a list — and picking the first turned 07700900123 into
// +17700900123, which is a real US number belonging to somebody else.
// TestNumbersAreOneNumberHoweverTheyAreWritten was already holding that line.
func e164(s string) string { return phone.Normalise(s) }

// Normalise is e164 for anything outside this package.
func Normalise(s string) string { return phone.Normalise(s) }

// NumberOwner is the account that proved this number is theirs, if any.
func NumberOwner(num string) string { return phone.Owner(num) }

// allowedCountries is the set of country codes this instance will text.
//
// A text to a UK or US mobile costs about a cent to a few cents. A text to
// some destinations costs thirty times that, and those destinations are where
// revenue-share fraud lives: the attacker owns the range and is paid for the
// traffic they trick you into sending. An allowlist is the only control that
// bounds the loss, because no per-message price is high enough for all of them.
func allowedCountries() []string {
	v := strings.TrimSpace(settings.Get("SMS_COUNTRIES"))
	if v == "" {
		// Cheap, well-policed destinations. An operator wanting more says so.
		v = "1,44,353,33,49,34,39,31"
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimPrefix(strings.TrimSpace(p), "+"); p != "" {
			out = append(out, p)
		}
	}
	// Longest first, so "1" cannot shadow a longer code it prefixes.
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func countryAllowed(number string) bool {
	digits := strings.TrimPrefix(number, "+")
	for _, cc := range allowedCountries() {
		if strings.HasPrefix(digits, cc) {
			return true
		}
	}
	return false
}

// ── Opt-out ─────────────────────────────────────────────────────

// stopWords are what somebody texts back to make it stop. Carriers require
// these to work, and a person who has said stop has said it to the number, not
// to whichever account happened to be behind it.
var stopWords = map[string]bool{
	"stop": true, "stopall": true, "unsubscribe": true,
	"cancel": true, "end": true, "quit": true,
}

// OptOut records that a number wants no more messages, from anybody here.
func OptOut(number string) {
	number = e164(number)
	if number == "" || OptedOut(number) {
		return
	}
	if _, err := userdb.Create(ns, instance, optouts,
		map[string]interface{}{"number": number, "at": time.Now().Format(time.RFC3339)},
		false); err != nil {
		app.Log("sms", "recording opt-out for %s: %v", number, err)
	}
}

// OptIn undoes an opt-out, which only the number itself can ask for.
func OptIn(number string) {
	number = e164(number)
	recs, err := userdb.List(ns, instance, optouts, "mine",
		map[string]interface{}{"number": number}, "", "", 5)
	if err != nil {
		return
	}
	for _, r := range recs {
		userdb.Delete(ns, instance, optouts, r.ID) //nolint:errcheck
	}
}

// OptedOut reports whether this number has said stop.
func OptedOut(number string) bool {
	recs, err := userdb.List(ns, instance, optouts, "mine",
		map[string]interface{}{"number": e164(number)}, "", "", 1)
	return err == nil && len(recs) > 0
}

// ── Who you may text ────────────────────────────────────────────

// Known reports whether this owner already has a relationship with a number.
//
// Three ways to have one, and none of them can be manufactured by the caller in
// the same breath as the send: somebody in the address book, a number the owner
// proved is theirs, or a number that texted them first. Anything else is a
// stranger, and texting strangers is the whole of the abuse.
func Known(owner, number string) bool {
	number = e164(number)
	if number == "" {
		return false
	}
	if Verified(owner, number) {
		return true
	}
	for _, c := range contacts.List(owner) {
		if e164(c.Phone) == number {
			return true
		}
	}
	recs, err := userdb.List(ns, owner, msgs, "mine",
		map[string]interface{}{"number": number, "direction": "in"}, "", "", 1)
	return err == nil && len(recs) > 0
}

// Verify marks a number as the owner's own.
func Verify(owner, number string) error { return phone.Verify(owner, number) }

// Verified reports whether this number belongs to this owner.
func Verified(owner, number string) bool { return phone.Verified(owner, number) }

// Forget drops a number this owner had verified.
func Forget(owner, number string) { phone.Forget(owner, number) }

// Numbers lists what this owner has verified as theirs.
func Numbers(owner string) []string { return phone.Numbers(owner) }

// ── The daily cap ───────────────────────────────────────────────

// DailyLimit is how many messages one account may send in a day.
//
// The price is the first control and this is the second, because they fail
// differently: a price stops somebody who has to pay, a cap stops a loop that
// found a way not to. A runaway agent with a funded balance is the case that
// costs real money, and it is not a hypothetical.
//
// Set it to zero and nobody sends anything. That is the kill switch, and it is
// the same setting rather than a second one, because an operator reaching for
// it is in a hurry.
// The number itself now lives in quota.json, beside the price, under limit —
// because what a text costs and how many of them an account may send are the
// same kind of decision made by the same person, and this owning one while the
// price lived in a JSON file is why email was about to invent a second name for
// the same idea. SMS_DAILY_LIMIT still overrides it; that is limit_env.
func DailyLimit() int {
	if n := quota.DailyLimit(quota.OpSMSSend); n != quota.NoLimit {
		return n
	}
	return limitSetting("SMS_DAILY_LIMIT", 20)
}

// limitSetting reads a cap, and unlike app.EnvInt it believes a zero.
//
// EnvInt treats 0 as "not set" and hands back the default, which is right for
// a size and wrong for a limit: an operator typing zero into /admin/config to stop
// the texts would have been told twenty.
func limitSetting(key string, def int) int {
	v := strings.TrimSpace(settings.Get(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return def
	}
	return n
}

// LimitFor is the cap for one account.
//
// An account made in the last day gets a much smaller one. Signing up is free
// and takes a minute, so the cap on a fresh account is the only thing between
// a script and twenty texts an hour — and somebody genuinely texting a friend
// on their first day is not sending fifty.
func LimitFor(owner string) int { return LimitOn(ChannelSMS, owner) }

// LimitOn is how many messages this owner may send on a channel today.
//
// # Two bugs lived here
//
// NoLimit meant two different things and this read the wrong one. quota's
// override answers NoLimit for "this account is exempt" — the operator and the
// agent, who are not capped for the same reason they are not charged — and
// quota.DailyLimit answers NoLimit for "quota.json does not cap this
// operation". They are the same constant, and turning the first back into the
// instance default silently threw the exemption away. An admin on their own
// instance, who owns the number and pays the bill, was stopped at five texts by
// a cap meant for strangers signing up.
//
// And the cap was per account rather than per channel, so a WhatsApp reply
// counted against the SMS allowance and WHATSAPP_DAILY_LIMIT was read by
// nothing — a documented setting that did nothing, added in the same change
// that argued the two channels are billed differently and must be capped
// differently.
func LimitOn(channel Channel, owner string) int {
	op := opFor(channel)

	// Exempt is asked first and separately, because it is a different question
	// from "what is the number" and the two answers used to collide.
	if quota.Exempt(owner, op) {
		return quota.NoLimit
	}

	limit := quota.DailyLimit(op)
	if limit == quota.NoLimit {
		limit = defaultLimitOn(channel)
	}
	if limit == 0 {
		return 0
	}
	if auth.IsNewAccount(owner) {
		if n := limitSetting("SMS_NEW_ACCOUNT_LIMIT", 3); n < limit {
			return n
		}
	}
	return limit
}

// defaultLimitOn is the fallback when quota.json says nothing about a channel.
func defaultLimitOn(channel Channel) int {
	if channel == ChannelWhatsApp {
		return limitSetting("WHATSAPP_DAILY_LIMIT", 20)
	}
	return limitSetting("SMS_DAILY_LIMIT", 20)
}

// KnownOnly reports whether sending is restricted to numbers the caller already
// has a relationship with. Off by default — see the package comment.
func KnownOnly() bool {
	v := strings.ToLower(strings.TrimSpace(settings.Get("SMS_KNOWN_ONLY")))
	return v == "1" || v == "true" || v == "yes"
}

// Repeated reports whether this exact message went to this exact number a
// moment ago.
//
// The loop is the failure that costs money without anybody deciding to spend
// it: an agent that retries on a timeout, or one told to "keep them posted",
// sends the same sentence forty times and every one of them is charged and
// delivered. A person who genuinely wants to say the same thing twice can wait
// a few minutes or change a word.
func Repeated(owner, number, text string) bool {
	cutoff := time.Now().Add(-repeatWindow)
	for _, m := range History(owner, 20) {
		if m.At.Before(cutoff) {
			break
		}
		if m.Direction == "out" && m.Number == number && m.Text == text {
			return true
		}
	}
	return false
}

const repeatWindow = 5 * time.Minute

// SentToday counts what this owner has sent since midnight.
func SentToday(owner string) int { return SentTodayOn(ChannelSMS, owner) }

// SentTodayOn counts what this owner has sent on one channel in the last day.
//
// Per channel, because the allowances are. Counting both together meant a
// WhatsApp reply used up a text, which is two different bills and two different
// reputations sharing one number.
func SentTodayOn(channel Channel, owner string) int {
	since := time.Now().Add(-24 * time.Hour)
	recs, err := userdb.List(ns, owner, msgs, "mine",
		map[string]interface{}{"direction": "out"}, "", "", 500)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range recs {
		// Absent on every message written before there was more than one
		// channel, which reads correctly as a text.
		on, _ := r.Data["channel"].(string)
		if Channel(on) != channel {
			continue
		}
		at, _ := r.Data["at"].(string)
		if t, err := time.Parse(time.RFC3339, at); err == nil && t.After(since) {
			n++
		}
	}
	return n
}

// ── Messages ────────────────────────────────────────────────────

// Segments is how many messages a body will actually be charged as.
//
// A text is 160 characters of GSM-7, or 70 of UCS-2 the moment one character
// falls outside that alphabet — an emoji, a curly quote pasted from a document.
// The provider bills per segment, so a 200-character message with one emoji in
// it is three messages and three times the price. Counting it here is what lets
// the caller be charged what it costs rather than what it looked like.
func Segments(text string) int {
	unicode := false
	for _, r := range text {
		if r > 127 {
			unicode = true
			break
		}
	}
	n := len([]rune(text))
	single, multi := 160, 153
	if unicode {
		single, multi = 70, 67
	}
	if n <= single {
		return 1
	}
	return (n + multi - 1) / multi
}

// Record stores a message. Direction is "out" or "in".
func Record(owner, direction, number, text string, segments int) *Message {
	return RecordOn(ChannelSMS, owner, direction, number, text, segments)
}

// RecordOn is Record, saying which channel carried it.
//
// The channel is on the message because the reply has to go back the same way.
// A WhatsApp conversation answered by text is a different conversation to the
// person on the other end — a second thread on their phone, from a number they
// do not recognise — and the record is the only thing that knows which it was.
func RecordOn(channel Channel, owner, direction, number, text string, segments int) *Message {
	return recordOn(channel, owner, direction, number, text, segments, "")
}

var recordMu sync.Mutex

// recordOn is RecordOn, also writing the provider's id for the message.
//
// Unexported and with the id last, because only one caller has one — the send
// path, which learns it from the provider a line earlier — and the two public
// names are the ones every other caller wants.
func recordOn(channel Channel, owner, direction, number, text string, segments int, sid string) *Message {
	return storeMessage(channel, owner, direction, number, text, segments, sid, false, "")
}

// receiveOn is used only after the provider webhook authenticates the request.
// Importing or recording a message is not evidence of authenticated arrival.
func receiveOn(channel Channel, owner, number, text string, segments int, sid string) *Message {
	return storeMessage(channel, owner, "in", number, text, segments, sid, true, "")
}

func storeMessage(channel Channel, owner, direction, number, text string, segments int, sid string, authenticated bool, replyTo string) *Message {
	recordMu.Lock()
	defer recordMu.Unlock()
	if sid != "" {
		prior, err := userdb.List(ns, owner, msgs, "mine", map[string]interface{}{"sid": sid}, "", "", 1)
		if err != nil {
			return &Message{}
		}
		if len(prior) > 0 {
			list := messagesFrom(prior)
			if len(list) > 0 {
				return &list[0]
			}
		}
	}
	verifiedOwner := false
	if authenticated && direction == "in" {
		known, verified := KnownSender(number)
		verifiedOwner = verified && known == owner
	}

	if direction == "out" {
		route(channel, owner, e164(number))
	}
	m := &Message{
		Direction: direction,
		Number:    e164(number),
		Text:      text,
		Segments:  segments,
		Channel:   string(channel),
		SID:       sid,
		At:        time.Now(),
	}
	rec, err := userdb.Create(ns, owner, msgs, map[string]interface{}{
		"verified_owner": verifiedOwner,
		"reply_to":       replyTo,
		"direction":      m.Direction,
		"number":         m.Number,
		"text":           m.Text,
		"segments":       m.Segments,
		"channel":        m.Channel,
		"sid":            m.SID,
		"at":             m.At.Format(time.RFC3339),
	}, false)
	if err != nil {
		app.Log("sms", "storing %s message for %s: %v", direction, owner, err)
		return m
	}
	m.ID = rec.ID
	return m
}

// History returns this owner's messages, newest first.
func History(owner string, limit int) []Message {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return messageHistory(owner, nil, limit)
}

func conversationHistory(owner, number string, channel Channel) []Message {
	where := map[string]interface{}{"number": number, "channel": string(channel)}
	if channel == ChannelSMS {
		// Missing channel is a legacy SMS; neither form may absorb WhatsApp.
		where["channel"] = map[string]interface{}{"ne": string(ChannelWhatsApp)}
	}
	return messageHistory(owner, where, 200)
}

func messageHistory(owner string, where map[string]interface{}, limit int) []Message {
	recs, err := userdb.List(ns, owner, msgs, "mine", where, "at", "desc", limit)
	if err != nil {
		return nil
	}
	return messagesFrom(recs)
}

func messagesFrom(recs []userdb.Record) []Message {
	out := make([]Message, 0, len(recs))
	for _, r := range recs {
		m := Message{ID: r.ID}
		m.Direction, _ = r.Data["direction"].(string)
		m.Number, _ = r.Data["number"].(string)
		m.Text, _ = r.Data["text"].(string)
		// Which channel carried it. Absent on every message written before
		// there was more than one, which reads correctly as a text.
		m.Channel, _ = r.Data["channel"].(string)
		// The provider's id and what it last said about the message. Absent on
		// everything inbound, and on anything sent before there were receipts.
		m.SID, _ = r.Data["sid"].(string)
		m.Status, _ = r.Data["status"].(string)
		if s, ok := r.Data["status_at"].(string); ok {
			m.StatusAt, _ = time.Parse(time.RFC3339, s)
		}
		if f, ok := r.Data["segments"].(float64); ok {
			m.Segments = int(f)
		} else if n, ok := r.Data["segments"].(int); ok {
			m.Segments = n
		}
		if s, ok := r.Data["at"].(string); ok {
			m.At, _ = time.Parse(time.RFC3339, s)
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// route remembers who last texted a number, so a reply can be given back to
// them. It is written on every send.
//
// A separate record rather than a scan of the messages, because a message
// belongs to its owner and one account cannot read another's — which is the
// right rule, and leaves the router with nothing to search. This is the one
// fact the instance itself needs to know, so the instance owns it.
var routeMu sync.Mutex

func route(channel Channel, owner, number string) {
	routeMu.Lock()
	defer routeMu.Unlock()
	recs, err := userdb.List(ns, instance, routes, "mine",
		map[string]interface{}{"number": number, "channel": string(channel)}, "", "", 1)
	data := map[string]interface{}{
		"number": number, "channel": string(channel), "owner": owner, "at": time.Now().Format(time.RFC3339),
	}
	if err != nil {
		return
	}
	if len(recs) == 1 {
		// A shared number cannot identify which account a reply is for when
		// several accounts have written. Never let the last sender take it.
		if previous, _ := recs[0].Data["owner"].(string); previous != owner {
			data["owner"] = ""
		}
		userdb.Update(ns, instance, routes, recs[0].ID, data, false) //nolint:errcheck
		return
	}
	userdb.Create(ns, instance, routes, data, false) //nolint:errcheck
}

// OwnerOf resolves an SMS reply without an operator fallback.
func OwnerOf(number string) string { return OwnerOn(ChannelSMS, number) }

// OwnerOn scopes reply routes to their transport. Legacy unscoped routes are
// not trusted: they may have been created by replying to misrouted strangers.
func OwnerOn(channel Channel, number string) string {
	routeMu.Lock()
	defer routeMu.Unlock()
	number = e164(number)
	if number == "" {
		return ""
	}
	// Somebody who proved this number is theirs owns what comes from it,
	// whoever happened to text it last.
	if owner := phone.Owner(number); owner != "" {
		return owner
	}
	recs, err := userdb.List(ns, instance, routes, "mine",
		map[string]interface{}{"number": number, "channel": string(channel)}, "", "", 1)
	if err == nil && len(recs) > 0 {
		if owner, _ := recs[0].Data["owner"].(string); owner != "" {
			return owner
		}
	}
	return ""
}

// KnownSender identifies only a verified account owner. Sending somebody a
// message permits correspondence; it never grants access to the sender's agent.
func KnownSender(number string) (owner string, known bool) {
	number = e164(number)
	if number == "" {
		return "", false
	}
	owner = phone.Owner(number)
	return owner, owner != ""
}

// DeleteAll removes everything sms holds for an owner (account deletion).
//
// Opt-outs are not this owner's to delete: they belong to the number that asked
// to be left alone, and closing an account is not that number changing its mind.
func DeleteAll(owner string) {
	if owner == "" || owner == instance {
		return
	}
	if n, err := userdb.DeleteOwner(ns, owner); err != nil {
		app.Log("sms", "deleting %s's messages: %v", owner, err)
	} else if n > 0 {
		app.Log("sms", "deleted %d sms records for %s", n, owner)
	}
}
