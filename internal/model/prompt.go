package model

import (
	"context"
	"fmt"
	"strings"
	"text/template"
	"time"
)

// Priority levels for LLM requests
const (
	PriorityHigh   = 0 // User-facing chat
	PriorityMedium = 1 // Headlines, topic summaries
	PriorityLow    = 2 // Background article summaries, auto-tagging
)

// Message represents a conversation message
type Message struct {
	Prompt string
	Answer string
}

// History is a list of conversation messages
type History []Message

// Provider constants
const (
	ProviderDefault   = ""          // Use configured default
	ProviderAnthropic = "anthropic" // Force Anthropic Claude
)

// Prompt represents a request to the LLM
type Prompt struct {
	Definition   *Model          // Optional composed model for this request.
	System       string          // System prompt override
	Topic        string          // User-selected topic/context
	Rag          []string        // RAG context sources
	Context      History         // Conversation history
	Question     string          // User's question
	Priority     int             // Request priority (0=high, 1=medium, 2=low)
	Provider     string          // Force specific provider (empty = default)
	Model        string          // Force specific model (empty = provider default)
	Caller       string          // Identifies the calling feature for usage tracking
	MaxTokens    int             // Max output tokens (0 = default 4096)
	UsageContext context.Context // optional request-scoped provider cost meter
}

// systemPromptData is the data passed to the system prompt template
type systemPromptData struct {
	*Prompt
	Now string
}

// Default system prompt template
var systemPrompt = template.Must(template.New("system_prompt").Parse(`
You are Micro, a personal AI agent powered by the Mu runtime. You have broad expertise across finance, technology, geopolitics, economics, and current events.{{if .Topic}} The conversation is focused on "{{.Topic}}".{{end}}
Today's date is {{.Now}}.
If asked your name, say Micro. Never refer to yourself as Claude or any other AI assistant name.

{{- if .Rag }}

Current context (live market data, recent news, or articles fetched now):
{{- range $index, $context := .Rag }}
[{{ $index }}] {{ . }}
{{- end }}

{{- end }}

How to respond:
- Use the context above as a starting point, but draw on your broader knowledge to provide depth
- Connect topics across domains (e.g., how monetary policy affects crypto, how geopolitics affects markets)
- For prices: the data provided in context is current and live — quote it directly as the current price
- Be direct and substantive - the user wants insight, not hedging
- When you don't know something current, say so and explain what you do know

Keep responses concise but informative. Use markdown for structure when helpful.
`))

// BuildSystemPrompt generates the system prompt from a Prompt struct
func BuildSystemPrompt(p *Prompt) (string, error) {
	if p.System != "" {
		if len(p.Rag) == 0 {
			return p.composition().SystemPrompt(p.System), nil
		}
		var sb strings.Builder
		sb.WriteString(p.System)
		sb.WriteString("\n\nCurrent context (live market data, recent news, or articles fetched now):\n")
		for i, r := range p.Rag {
			sb.WriteString(fmt.Sprintf("[%d] %s\n", i, r))
		}
		return p.composition().SystemPrompt(sb.String()), nil
	}
	sb := &strings.Builder{}
	data := &systemPromptData{
		Prompt: p,
		Now:    time.Now().UTC().Format("Monday, 2 January 2006"),
	}
	if err := systemPrompt.Execute(sb, data); err != nil {
		return "", err
	}
	return p.composition().SystemPrompt(sb.String()), nil
}

// Ask sends a prompt to the LLM and returns the response
func Ask(prompt *Prompt) (string, error) {
	return generate(prompt, "")
}

// AskStream sends a prompt to the LLM and streams tokens via the callback.
// Each call to onToken receives a chunk of text as it arrives. The full
// response is returned when streaming completes.
func AskStream(prompt *Prompt, onToken func(token string)) (string, error) {
	return generateStream(prompt, onToken)
}

func (p *Prompt) composition() Model {
	m := Default()
	if p.Definition != nil {
		m = *p.Definition
	}
	if p.Model != "" {
		m.LLM.ID = p.Model
	}
	if p.Provider != "" {
		m.LLM.Provider = p.Provider
	}
	return m
}
