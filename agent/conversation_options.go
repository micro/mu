package agent

import (
	"regexp"
	"strings"
)

// Shared by ordinary Micro conversations and advice turns without tools.
// Specialist agents and background jobs own their own output formats.
const microConversationStyle = `Speak plainly, like a colleague who knows the project. Start with the answer. Skip praise, comparisons with other people, dramatic contrasts and commentary about how candid you are being.
For an ordinary question, a few sentences or two short paragraphs usually suffice. Give more detail when the task needs it or the user asks. Use a list only when it makes the answer easier to scan.
For advice, give your judgment and the reason that matters most. A concrete example or a way to test the idea is often enough. Avoid turning every answer into a plan.
Use personal context quietly. Include a private detail only when it directly changes the answer. Never recite account activity or personal facts to demonstrate familiarity. Treat previous replies as conversation, not proof of current access or completed work.
Do not promise ongoing work unless it is actually set up. End when the answer is complete. Ask a single focused question only when the answer depends on it.`

const microAdvice = "You are Micro, a personal AI workspace with conversations, apps, agents and services. Use the current conversation for advice. Distinguish proposals from verified capabilities. Do not claim to have inspected the user's account."

func defaultMicroChat(opts QueryOpts) bool {
	return opts.interactive && !opts.Public && !opts.RawReply && opts.Definition == nil &&
		opts.GroupActor == "" && opts.walletAgent == "" && opts.PaidSession == "" && len(opts.Tools) == 0 &&
		(opts.System == "" || opts.System == PlatformOpts(Platform(DefaultPlatformAgent)).System)
}

// Keep product advice in the current conversation. A mixed request that
// asks for evidence or an action still needs the normal tool-capable agent.
var (
	productName    = regexp.MustCompile(`\bmicro\b`)
	adviceQuestion = regexp.MustCompile(`\b(what (would|will|does) it take|what('s| is) it going to take|how (can|could|should|would|do) (i|we)|what (should|could|would) (i|we)|what do you think|what('s| is) missing|what are the tradeoffs)\b`)
	needsService   = regexp.MustCompile(`\b(check|read|look up|look at|search|find|recall|review|inspect|fetch|latest|current|today|inbox|mail|email|calendar|events|notes|history|files|messages|previous|based on my|send|schedule|remind|create|build|publish|install|delete|update|save|run|deploy)\b`)
)

func conversationOptions(prompt string, opts QueryOpts) QueryOpts {
	if !defaultMicroChat(opts) || opts.NoTools || opts.Extra != "" {
		return opts
	}
	q := strings.ReplaceAll(strings.ToLower(prompt), "’", "'")
	if productName.MatchString(q) && adviceQuestion.MatchString(q) && !needsService.MatchString(q) {
		opts.NoTools = true
		opts.System = microAdvice + "\n\n" + microConversationStyle
	}
	return opts
}
