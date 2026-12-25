package agent

import (
	"regexp"
	"strings"
)

// Keep product advice in the current conversation. A mixed request that
// asks for evidence or an action still needs the normal tool-capable agent.
var (
	productName    = regexp.MustCompile(`\bmicro\b`)
	adviceQuestion = regexp.MustCompile(`\b(what (would|will|does) it take|what('s| is) it going to take|how (can|could|should|would|do) (i|we)|what (should|could|would) (i|we)|what do you think|what('s| is) missing|what are the tradeoffs)\b`)
	needsService   = regexp.MustCompile(`\b(check|read|look up|look at|search|find|recall|review|inspect|fetch|latest|current|today|inbox|mail|email|calendar|events|notes|history|files|messages|previous|based on my|send|schedule|remind|create|build|publish|install|delete|update|save|run|deploy)\b`)
)

func conversationOptions(prompt string, opts QueryOpts) QueryOpts {
	if !opts.interactive || opts.Public || opts.NoTools || opts.Definition != nil || opts.GroupActor != "" ||
		opts.walletAgent != "" || opts.PaidSession != "" || len(opts.Tools) != 0 || opts.Extra != "" {
		return opts
	}
	if opts.System != "" && opts.System != PlatformOpts(Platform(DefaultPlatformAgent)).System {
		return opts
	}
	q := strings.ReplaceAll(strings.ToLower(prompt), "’", "'")
	if productName.MatchString(q) && adviceQuestion.MatchString(q) && !needsService.MatchString(q) {
		opts.NoTools = true
		opts.System = "You are Micro, a personal AI workspace with conversations, apps, agents and services. Give practical advice from the current conversation. Start with your recommendation, explain the most important gap and suggest a concrete next step. Distinguish proposals from verified capabilities. Do not claim to have inspected the user's account."
	}
	return opts
}
