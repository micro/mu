package agent

// Talking to an agent from a program.
//
// There was no way to. The Connect page offered an "Endpoint", and it was
// /mcp — which is the *tools* this agent may use, for something else's agent to
// call. Point Claude at it and Claude uses your services under its own
// instruction; your agent's prompt, its memory and its name are not involved.
// Over MCP an agent is a scoped API key, and the page implying otherwise was
// the honest complaint that started this.
//
// The other door was no better an answer: email reaches exactly the right agent
// but is asynchronous, which is right for a person and wrong for a program
// waiting on a reply. There was a third, /a2a, running a generic account-less
// orchestration that was nobody's agent — it has been deleted rather than
// explained.
//
// So: POST /agent/<name>, with the account's token. Same agent, same standing
// instruction, same scope, same conversation record as the chat page at that
// address — because it is the same call. What differs is that a program made it.
//
// # Why it is not a service
//
// A service answers a question about state and tools are derived from it. This
// consumes tools, so it declares no Spec and appears in no catalogue — the rule
// in AGENTS.md, which is also why agent_ask was removed as a tool. It is a door
// onto the agent, next to /mcp, and it lives here because the agent is what it
// serves.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"mu/internal/api"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/pay"
	"mu/internal/result"
	"mu/internal/thread"
)

// AskRequest is what a program sends.
//
// Text is the question. Thread continues a conversation — pass back what the
// last answer returned and the agent has the history, which is the whole
// difference between an agent and a completion endpoint. Leave it out and one
// is opened.
type apiAsk struct {
	Session    string        `json:"session,omitempty"`
	PublicOnly bool          `json:"public_only,omitempty"`
	Context    ClientContext `json:"context,omitempty"`
	// Prompt is the question. It is what everything else in this codebase
	// calls the thing you send an agent — the page posts a prompt, QueryOpts
	// takes one, a task's Run builds one — and this door called it "text",
	// which made one idea have two names depending on which door you came
	// through.
	Prompt string `json:"prompt"`
	// Text is the name this door shipped with. Kept, because a program that
	// learned it last week should not find it gone; prompt wins where both are
	// sent, because it is the name.
	Text string `json:"text,omitempty"`
	// Thread is a conversation id from a previous answer.
	Thread string `json:"thread,omitempty"`
}

// ask is what was actually asked, under whichever name it arrived.
func (a apiAsk) ask() string {
	if p := strings.TrimSpace(a.Prompt); p != "" {
		return p
	}
	return strings.TrimSpace(a.Text)
}

// apiAnswer is what comes back.
//
// Thread is returned always, including on the first call, because a caller that
// wants a second turn needs it and has no other way to learn it. Execution
// records remain internal; callers continue conversations using Thread.
type apiAnswer struct {
	Results []result.Item `json:"results,omitempty"`
	Text    string        `json:"text"`
	Thread  string        `json:"thread,omitempty"`
	Agent   string        `json:"agent,omitempty"`
}

// askLimit bounds one question. Long enough for a paragraph with a document
// quoted in it; short enough that a pasted book is not a prompt.
const askLimit = 8000

// APIHandler serves POST /agent/<name>.
//
// Registered alongside the page at the same path, because they are the same
// place: GET reads the conversation, POST asks a question. A second path —
// /api/agent/<name> — would be a second name for one thing, and the address of
// an agent is the address of an agent.
func APIHandler(w http.ResponseWriter, r *http.Request) {
	r = api.CredentialRequest(r)
	if !api.AuthorizeProduct(w, r, "agent", true) {
		return
	}
	// Bearer token or session. RequireSession takes both, which is what makes
	// the same endpoint work from a program and from the page's own script.
	sess, acc, err := auth.RequireSession(r)
	if err != nil || acc == nil {
		app.Unauthorized(w, r)
		return
	}
	accountID := sess.Account

	// /agent is an address, the same as agent@ is.
	//
	// It took a name and nothing else, so the shortest way to ask this instance
	// a question from a program was POST /agent/micro — which names the default
	// agent, which is the one thing a caller should not have to know. Writing to
	// agent@<domain> has never needed a name; the plain address means "whatever
	// answers here", and the tag is how you ask for one in particular. The two
	// doors should read the same way, because they are the same door: see
	// mail.SharedAgentAddressFor, where an empty tag is the default agent for
	// exactly this reason.
	//
	// So POST /agent is the default and POST /agent/<name> is a specialist,
	// which lines up agent@ with /agent and agent+news@ with /agent/news.
	slug := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, "/"), "/agent")
	slug = strings.TrimPrefix(slug, "/")
	agentID := ""
	switch {
	case slug == "":
		// Whatever answers here, which is the same agent agent@ reaches and
		// the same one /agent redirects a browser to.
		agentID = DefaultPlatformAgent
	case strings.Contains(slug, "/"):
		app.NotFound(w, r, "no agent named")
		return
	default:
		// The same lookup the page does, so /agent/research and POST
		// /agent/research cannot disagree about which agent that is.
		var ok bool
		agentID, ok = agentSlugTarget(accountID, slug)
		if !ok {
			app.NotFound(w, r, "no agent called "+slug)
			return
		}
	}

	var req apiAsk
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, askLimit*4)).Decode(&req); err != nil {
		app.BadRequest(w, r, "send JSON: {\"prompt\": \"...\"}")
		return
	}
	if err := req.Context.validateMessages(); err != nil {
		app.BadRequest(w, r, err.Error())
		return
	}
	req.Text = req.ask()
	if req.Text == "" {
		app.BadRequest(w, r, "nothing to ask")
		return
	}
	if len(req.Text) > askLimit {
		req.Text = req.Text[:askLimit]
	}
	if req.PublicOnly && req.Session != "" {
		app.BadRequest(w, r, "paid sessions cannot use public_only")
		return
	}
	if slug == "" && !req.PublicOnly && req.Session == "" && req.Thread != "" {
		if th := thread.Get(accountID, req.Thread); th != nil && th.Agent != "" {
			agentID = th.Agent
		}
	}
	if slug == "" && !req.PublicOnly && req.Session == "" && req.Thread == "" {
		if id := DefaultAgent(accountID); id != "" {
			agentID = id
		}
	}
	if err := pay.Check(accountID, agentID, req.Session, req.Thread); err != nil {
		http.Error(w, err.Error(), http.StatusPaymentRequired)
		return
	}
	// Restricted requests never resolve private history, instructions, memory or tools.
	if req.PublicOnly {
		if req.Thread != "" {
			app.BadRequest(w, r, "public requests cannot resume a conversation")
			return
		}
		if _, ok := affordable(accountID); !ok {
			w.WriteHeader(http.StatusPaymentRequired)
			return
		}
		opts := publicVoiceOptions(r.Context())
		opts.Context.Messages = req.Context.Messages
		answer, err := QueryWithOpts(accountID, req.Text, opts)
		if err != nil {
			app.ServerError(w, r, "Public answer unavailable. Try again after unlocking.")
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		app.RespondJSON(w, apiAnswer{Text: answer})
		return
	}
	// A conversation belonging to somebody else is not a conversation. Checked
	// before the model is asked, so a forged id is a refusal rather than an
	// answer filed on a stranger's thread.
	if req.Thread != "" && thread.Get(accountID, req.Thread) == nil {
		app.NotFound(w, r, "no conversation here with that id")
		return
	}

	// On, not Thread. They are different fields for different things and this
	// used the wrong one, six lines below validating it as the other.
	//
	// AskRequest.Thread is the *client's own* key for a conversation — mail's
	// chain key, a channel id — which Ask resolves with thread.Open. On is a
	// conversation in the record the caller is already holding, by id, which
	// Ask resolves with thread.Get. What this door hands back is an id, and the
	// check above looks it up with thread.Get, so an id is what comes in.
	//
	// Passed as Thread it was searched for as a key, matched nothing, and
	// opened a *new* conversation whose key happened to be the previous
	// conversation's id. So the second call came back with a different thread
	// id and an agent that had never heard of the first question — the exact
	// failure the field exists to prevent, on the exact endpoint whose whole
	// claim is that passing the id back continues the conversation.
	voiceInstruction := voiceGuidance(req.Context)

	res, err := Ask(AskRequest{
		System:  voiceInstruction,
		Session: req.Session,
		Context: req.Context,
		Account: accountID,
		Client:  thread.WebClient,
		On:      req.Thread,
		Text:    req.Text,
		Agent:   agentID,
		Trigger: "api",
	})
	if err != nil {
		if errors.Is(err, pay.ErrInactive) {
			http.Error(w, err.Error(), http.StatusPaymentRequired)
			return
		}
		if errors.Is(err, pay.ErrNotFound) {
			app.NotFound(w, r, "paid session not found")
			return
		}
		app.ServerError(w, r, "that one did not work")
		return
	}

	thread.MarkSeen(accountID, res.Thread)
	app.RespondJSON(w, apiAnswer{
		Results: res.Results,
		Text:    res.Text,
		Thread:  res.Thread,
		Agent:   SlugFor(accountID, agentID),
	})
}

// credits says a count so the refusal reads as a sentence.
func credits(n int) string {
	if n == 1 {
		return "1 credit"
	}
	return strconv.Itoa(n) + " credits"
}

func voiceGuidance(context ClientContext) string {
	if !context.Voice {
		return ""
	}
	return "The user is speaking through a voice client. Keep spoken answers concise and clear, while preserving important caveats. Use your permitted services for their requests. For a request to play a video, search if necessary, choose the best relevant result, then use video Read so the client receives a selected playable result. Do not claim playback has started: the client handles playback. Never claim to have fetched a personal brief or headlines without reading the available source. YouTube playback requires a visible player; do not promise audio-only or background playback."
}
