// Package text is language work as a capability: summarise it, pull structure
// out of it, sort it into a label, put it in another language.
//
// Named for what it is about rather than for what runs it. "ai" is not a domain
// — it is how these happen to be implemented, and this repository does not put
// implementation vocabulary in a service name any more than it puts it in the
// product. A caller wants something done to some text; that the doing involves
// a model is our business.
//
// Deliberately not scoped. Nothing here is anybody's private data — text goes
// in, an answer comes back, nothing is kept — which is what lets a paying agent
// with no account use every one of these. That property is the point: these are
// the tools with a real marginal cost and no reputation attached, so they are
// exactly what an anonymous caller should be able to buy.
//
// What is sold is not the model. Anyone can reach a model. What is sold is a
// fixed price for a finished piece of work, payable in USDC with no signup —
// six cents to turn a page into JSON, known before the call rather than
// totted up per token afterwards.
package text

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"mu/internal/app"
	"mu/internal/model"
	"mu/internal/quota"
	"mu/internal/service"
)

// maxInput is the most text one call will consider, in UTF-8 bytes.
//
// Our cost varies with input length and the price does not: a two-hundred word
// summary and a fifty-thousand word one both cost the caller the same. Something
// has to give, and a documented cap is kinder than a surprise — a caller who
// knows the limit can split the work, where a caller who is billed by the token
// only finds out afterwards.
//
// Roughly 30k characters is about 8k tokens, which every model here handles
// comfortably and no honest single call exceeds.
const maxInput = 30000

// clip trims input to the cap and says whether it had to.
func clip(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) <= maxInput {
		return s, false
	}
	end := maxInput
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end], true
}

// note is appended to an answer built from clipped input, so a caller is never
// told a truncated answer is a complete one.
const note = "\n\n(Input exceeded %d UTF-8 bytes; the input was %d bytes. Only the initial text was read.)"

// ask runs a prompt and returns the answer.
//
// Every method here is the same shape — a system prompt, some text, one
// answer — so they share one path rather than four almost-identical ones.
func ask(ctx context.Context, system, question, modelID, caller string, maxTokens int) (string, error) {
	out, err := model.Ask(&model.Prompt{
		System:       system,
		Question:     question,
		Model:        modelID,
		Caller:       caller,
		MaxTokens:    maxTokens,
		UsageContext: ctx,
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(out) == "" {
		return "", fmt.Errorf("the model returned nothing")
	}
	return strings.TrimSpace(out), nil
}

// withNote appends the truncation note when input was clipped.
func withNote(out string, clipped bool, original int) string {
	if !clipped {
		return out
	}
	return out + fmt.Sprintf(note, maxInput, original)
}

// Load registers the service.
func Load() {
	if err := service.Register(Spec); err != nil {
		app.Log("text", "service register failed: %v", err)
	}
}

var Spec = service.Spec{
	Name:        "text",
	Handler:     new(Server),
	Description: "Summarise and translate text",
	Page:        "/text",
	Icon:        "text.svg",
	Endpoints: map[string]service.Endpoint{
		"Summarise": {
			Aliases: []string{"text_summarize"},
			Doc: "Summarise text into a few sentences. Pass style=bullets for a list, " +
				"or 1–30 sentences or bullets. Capped at 30,000 UTF-8 bytes",
			Cost: quota.OpTextSummarise,
		},
		"Extract": {
			Doc: "Turn text into JSON matching a schema you give. Pass the fields you want " +
				"as a JSON schema or a plain description; returns JSON only. Capped at 30,000 UTF-8 bytes",
			Cost: quota.OpTextExtract,
		},
		"Classify": {
			Doc: "Sort text into one of the labels you give, with a confidence. " +
				"For routing and triage. Up to 32 labels and 30,000 UTF-8 bytes",
			Cost: quota.OpTextClassify,
		},
		"Translate": {
			Doc: "Translate text into another language, preserving formatting. " +
				"Capped at 30,000 UTF-8 bytes",
			Cost: quota.OpTextTranslate,
		},
	},
}
