package agent

// Pending replies are delivery work, not user-visible tasks. They reuse Ask and
// the conversation record. A running reply is never replayed after a restart:
// an interrupted tool may already have changed something outside this process.
import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/thread"
)

type pendingReply struct {
	Deferred       bool          `json:"deferred,omitempty"`
	Ref            string        `json:"ref,omitempty"`
	EnvelopeDigest string        `json:"envelope_digest,omitempty"`
	MessageRef     string        `json:"message_ref,omitempty"`
	Context        ClientContext `json:"context,omitempty"`
	Digest         string        `json:"digest"`
	ID             string        `json:"id"`
	Account        string        `json:"account"`
	Thread         string        `json:"thread"`
	Text           string        `json:"text,omitempty"`
	Agent          string        `json:"agent,omitempty"`
	State          string        `json:"state"`
	Created        time.Time     `json:"created"`
}

const repliesFile = "agent_replies.json"

// Wake idle workers only after a new message is durable. The timer also
// recovers outstanding jobs after restart or a failed persistence attempt.
var replyReady = make(chan struct{}, 4)

var replies = struct {
	sync.Mutex
	once   sync.Once
	jobs   map[string]pendingReply
	active map[string]string // job -> account; never persisted
	err    error
}{jobs: map[string]pendingReply{}, active: map[string]string{}}

func init() {
	auth.AccountDeleteHooks = append(auth.AccountDeleteHooks, func(accountID string) {
		loadReplies()
		replies.Lock()
		defer replies.Unlock()
		if replies.err != nil {
			return
		}
		for id, j := range replies.jobs {
			if j.Account == accountID {
				delete(replies.jobs, id)
			}
		}
		if err := data.SaveJSON(repliesFile, replies.jobs); err != nil {
			app.Log("agent", "removing account reply queue: %v", err)
		}
	})
}

func loadReplies() {
	replies.once.Do(func() {
		if err := restoreReplies(); err != nil {
			replies.err = err
			return
		}
		// Keep one execution per account, with capacity for other people to work.
		for i := 0; i < cap(replyReady); i++ {
			go func() {
				for {
					runReply()
					select {
					case <-replyReady:
					case <-time.After(time.Second):
					}
				}
			}()
		}
	})
}

// restoreReplies never replays an execution that may have performed side effects.
// "finishing" only says persistence was being retried; it does not prove that
// the outcome reached disk before the process stopped.
func restoreReplies() error {
	if err := data.LoadJSON(repliesFile, &replies.jobs); err != nil && !os.IsNotExist(err) {
		return err
	}
	if replies.jobs == nil {
		replies.jobs = map[string]pendingReply{}
	}
	for id, j := range replies.jobs {
		if j.State == "running" || j.State == "finishing" {
			j.State = "interrupted"
			replies.jobs[id] = j
		}
	}
	return nil
}

// A queued receipt can survive a crash between saving the job and its message.
func persistReplyMessage(j pendingReply) error {
	at := j.Created
	if j.Deferred {
		at = time.Now().UTC()
	}
	if thread.Add(thread.Message{Account: j.Account, Thread: j.Thread, Role: thread.RolePerson, Text: j.Text, Ref: replyMessageRef(j), At: at}) == "" {
		return errNoConversation
	}
	return thread.Flush()
}

func replyOutcomeRecorded(j pendingReply) bool {
	for _, m := range thread.Messages(j.Account, j.Thread, 0) {
		if m.Role == thread.RoleAgent && (m.Ref == "reply-answer:"+j.ID || m.Ref == "reply-error:"+j.ID || m.Ref == "reply-interrupted:"+j.ID) {
			return true
		}
	}
	return false
}

// SubmitReply acknowledges only a durable job and message. The optional client
// reference deduplicates SMTP retries within the retained seven-day receipt window.
func SubmitReply(accountID, threadID, text, ref string) error {
	return submitReply(accountID, threadID, text, ref, ClientContext{})
}

func submitReply(accountID, threadID, text, ref string, context ClientContext) error {
	loadReplies()
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > 8000 {
		return fmt.Errorf("write a message of up to 8,000 characters")
	}
	acc, err := auth.GetAccount(accountID)
	if err != nil || acc == nil || acc.Banned || !auth.Trusted(accountID) {
		return fmt.Errorf("account verification required")
	}
	t := thread.Get(accountID, threadID)
	if t == nil || t.Imported || thread.IsHeld(*t) {
		return errNoConversation
	}
	if t.Agent != "" && Platform(t.Agent) == nil {
		if _, err := AskAs(accountID, t.Agent); err != nil {
			return err
		}
	}
	threadID = t.ID
	id := newFlowID()
	if ref != "" {
		id = replyID(accountID, threadID, ref)
	}
	replies.Lock()
	defer replies.Unlock()
	if replies.err != nil {
		return fmt.Errorf("reply queue unavailable")
	}
	if j, ok := replies.jobs[id]; ok {
		digest := sha256.Sum256([]byte(text))
		if j.Digest != hex.EncodeToString(digest[:]) || (j.EnvelopeDigest != "" && j.EnvelopeDigest != replyEnvelope(text, t.Agent, context.Voice)) {
			return fmt.Errorf("message identifier already used")
		}
		if j.State == "queued" && !j.Deferred {
			return persistReplyMessage(j)
		}
		return thread.Flush()
	}
	deferred := false
	total, own := 0, 0
	for key, j := range replies.jobs {
		if j.State == "done" {
			if time.Since(j.Created) > 7*24*time.Hour {
				delete(replies.jobs, key)
			}
			continue
		}
		total++
		if j.Account == accountID {
			own++
			if j.Thread == threadID {
				deferred = true
			}
		}
	}
	if total >= 64 || own >= 4 || len(replies.jobs) >= 10000 {
		return fmt.Errorf("reply queue is full; try again later")
	}
	if reason, ok := affordable(accountID); !ok {
		return fmt.Errorf("%s", reason)
	}
	// Persist the conversation before a queued job can survive a restart.
	if err := thread.Flush(); err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(text))
	j := pendingReply{Deferred: deferred, Ref: ref, EnvelopeDigest: replyEnvelope(text, t.Agent, context.Voice), Context: context, Digest: hex.EncodeToString(digest[:]), ID: id, Account: accountID, Thread: threadID, Text: text, Agent: t.Agent, State: "queued", Created: time.Now().UTC()}
	if strings.HasPrefix(ref, "<") && strings.HasSuffix(ref, ">") && !strings.ContainsAny(ref, "\r\n ") && len(ref) <= 998 {
		j.MessageRef = ref
	}
	replies.jobs[id] = j
	if err := data.SaveJSON(repliesFile, replies.jobs); err != nil {
		delete(replies.jobs, id)
		return err
	}
	// A follow-up belongs after the preceding answer. Keep it only in the
	// durable queue until its turn so it cannot leak into earlier history.
	if !deferred {
		if err := persistReplyMessage(j); err != nil {
			return err
		}
	}
	select {
	case replyReady <- struct{}{}:
	default:
	}
	return nil
}

func runReply() {
	processReply(Ask)
}

func processReply(ask func(AskRequest) (Answer, error)) {
	replies.Lock()
	if replies.err != nil {
		replies.Unlock()
		return
	}
	busy := map[string]bool{}
	for _, account := range replies.active {
		busy[account] = true
	}
	var job pendingReply
	for _, j := range replies.jobs {
		if !busy[j.Account] && j.State != "done" && (job.ID == "" || j.Created.Before(job.Created)) {
			job = j
		}
	}
	if job.ID == "" {
		replies.Unlock()
		return
	}
	original := job.State
	if original == "queued" {
		if thread.Get(job.Account, job.Thread) != nil {
			if err := persistReplyMessage(job); err != nil {
				replies.Unlock()
				return
			}
		}
		job.State = "running"
		replies.jobs[job.ID] = job
		if err := data.SaveJSON(repliesFile, replies.jobs); err != nil {
			job.State = "queued"
			replies.jobs[job.ID] = job
			replies.Unlock()
			return
		}
	}
	replies.active[job.ID] = job.Account
	replies.Unlock()
	defer func() {
		replies.Lock()
		delete(replies.active, job.ID)
		replies.Unlock()
	}()
	t := thread.Get(job.Account, job.Thread)
	acc, accErr := auth.GetAccount(job.Account)
	if t != nil && accErr == nil && acc != nil && !acc.Banned && !thread.IsHeld(*t) && auth.Trusted(job.Account) {
		switch original {
		case "queued":
			// Recheck the captured specialist; never silently replace it on execution.
			answer, err := ask(AskRequest{System: voiceGuidance(job.Context), Context: job.Context, Account: job.Account, On: job.Thread, Client: t.Client, Agent: job.Agent, Text: job.Text, MessageRef: replyMessageRef(job), AnswerRef: "reply-answer:" + job.ID})
			if err == nil && strings.TrimSpace(answer.Text) == "" {
				err = fmt.Errorf("no answer was recorded")
			}
			if err != nil {
				app.Log("agent", "queued reply %s failed: %v", job.ID, err)
				if err = AnsweredOnce(job.Account, job.Thread, agentErrorMessage(err), "", "reply-error:"+job.ID); err != nil {
					markReply(job, "interrupted")
					return
				}
			}
		case "interrupted":
			if replyOutcomeRecorded(job) {
				break
			}
			if job.Text != "" {
				if err := persistReplyMessage(job); err != nil {
					return
				}
			}
			if err := AnsweredOnce(job.Account, job.Thread, "The server stopped while processing this reply. It has not been retried because an action may already have happened. Please review before asking again.", "", "reply-interrupted:"+job.ID); err != nil {
				return
			}
		}
	}
	// On a flush failure, retry persistence only, never model/tool execution.
	if err := thread.Flush(); err != nil {
		markReply(job, "finishing")
		return
	}
	markReply(job, "done")
}

func markReply(job pendingReply, state string) {
	replies.Lock()
	defer replies.Unlock()
	if _, exists := replies.jobs[job.ID]; !exists {
		return
	}
	job.State = state
	if state == "done" {
		job.Text = ""
		job.Context = ClientContext{}
	}
	replies.jobs[job.ID] = job
	if err := data.SaveJSON(repliesFile, replies.jobs); err != nil {
		// Keep the in-memory terminal state so a storage error cannot replay work.
		if state == "done" {
			job.State = "finishing"
			replies.jobs[job.ID] = job
		}
		app.Log("agent", "persisting reply %s: %v", job.ID, err)
	}
}

// replyPending is machine-readable delivery state. Keep it independent of
// replyStatus, which is reserved for notices that actually need to be shown.
func replyPending(accountID, threadID string) bool {
	replies.Lock()
	defer replies.Unlock()
	for _, j := range replies.jobs {
		if j.Account == accountID && j.Thread == threadID {
			switch j.State {
			case "queued", "running", "interrupted", "finishing":
				return true
			}
		}
	}
	return false
}

func replyStatus(accountID, threadID string) string {
	replies.Lock()
	defer replies.Unlock()
	for _, j := range replies.jobs {
		if j.Account != accountID || j.Thread != threadID {
			continue
		}
		if j.State == "interrupted" || j.State == "finishing" {
			return "Saving the outcome."
		}
	}
	return ""
}

// Serialize opening and submitting so a retried first message keeps its agent
// and conversation, even when the acceptance response was lost.
var promptMu sync.Mutex

func queuePrompt(account, id, text, ref, agent, attachment string, context ClientContext) (string, error) {
	if len(ref) < 16 || len(ref) > 128 || strings.TrimSpace(text) == "" || len([]rune(text)) > 8000 {
		return "", fmt.Errorf("a message identifier and up to 8,000 characters are required")
	}
	promptMu.Lock()
	defer promptMu.Unlock()
	if id == "" {
		sum := sha256.Sum256([]byte(ref))
		key := "prompt:" + hex.EncodeToString(sum[:])
		if t := thread.Find(account, thread.WebClient, key); t != nil {
			if t.Agent != agent || thread.Attachment(account, t.ID) != attachment {
				return "", fmt.Errorf("message identifier already used")
			}
			id = t.ID
		} else {
			if reason, ok := affordable(account); !ok {
				return "", fmt.Errorf("%s", reason)
			}
			id = Opened(account, thread.WebClient, key, "", agent)
			thread.SetAttachment(account, id, attachment)
		}
	}
	if err := submitReply(account, id, text, ref, context); err != nil {
		return "", err
	}
	// Acknowledging a web prompt is also a visit, so Home can offer to
	// continue it even if the owner navigates away before the reply arrives.
	if t := thread.Get(account, id); t != nil && t.Client == thread.WebClient {
		thread.Visit(account, id)
	}
	return id, nil
}

func replyID(accountID, threadID, ref string) string {
	sum := sha256.Sum256([]byte(accountID + "\x00" + threadID + "\x00" + ref))
	return hex.EncodeToString(sum[:])
}

func replyMessageRef(j pendingReply) string {
	if j.MessageRef != "" {
		return j.MessageRef
	}
	return "reply:" + j.ID
}

func replyEnvelope(text, agent string, voice bool) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%t\x00%s", agent, voice, strings.TrimSpace(text))))
	return hex.EncodeToString(sum[:])
}
