package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/dir"
	"mu/internal/settings"
)

var startTime = time.Now()

// CacheStatsFunc is injected by ai package to avoid import cycle
var CacheStatsFunc func() (hits, misses, readTokens, creationTokens int)

// StatusCheck represents a single status check result
type StatusCheck struct {
	Name    string `json:"name"`
	Status  bool   `json:"status"`
	Details string `json:"details,omitempty"`
	State   string `json:"state,omitempty"` // pending or unavailable; neither is a failed check
}

// StatusResponse represents the full status response
type StatusResponse struct {
	Healthy     bool          `json:"healthy"`
	Uptime      string        `json:"uptime"`
	GoVersion   string        `json:"go_version"`
	Memory      MemoryStatus  `json:"memory"`
	Disk        DiskStatus    `json:"disk"`
	Services    []StatusCheck `json:"services"`
	Config      []StatusCheck `json:"config"`
	OnlineUsers int           `json:"online_users"`
	IndexStats  IndexStatus   `json:"index"`
}

// DiskStatus represents disk usage
type DiskStatus struct {
	UsedGB  float64 `json:"used_gb"`
	TotalGB float64 `json:"total_gb"`
	Percent float64 `json:"percent"`
}

// IndexStatus represents search index status
type IndexStatus struct {
	Entries int `json:"entries"`
}

// MemoryStatus represents memory usage
type MemoryStatus struct {
	Alloc      uint64 `json:"alloc_mb"`
	Sys        uint64 `json:"sys_mb"`
	NumGC      uint32 `json:"num_gc"`
	Goroutines int    `json:"goroutines"`
}

// DKIMStatusFunc is set by main to avoid import cycle
var DKIMStatusFunc func() (enabled bool, domain, selector string)

// DigestStatusFunc is set by main to report digest status
var DigestStatusFunc func() (ok bool, details string)

// BriefStatusFunc is set by main to report on the line at the top of Home.
//
// Worth a row of its own rather than folding into the digest, because the way
// it fails is silent: the model answers with an empty string, no error, and
// Home simply carries yesterday's sentence or none. Nothing else on the page
// would say so.
var BriefStatusFunc func() (ok bool, details string)

// ServiceHealth represents a public-facing service health check
type ServiceHealth struct {
	Name   string `json:"name"`
	Status bool   `json:"status"`
	Path   string `json:"path,omitempty"`
}

// HealthCheckFunc is set by main to run service health checks (avoids import cycles)
var HealthCheckFunc func() []ServiceHealth

// StatusHandler handles the public /status endpoint
func StatusHandler(w http.ResponseWriter, r *http.Request) {
	status := checkPublicStatus()

	if r.URL.Query().Get("format") == "json" || WantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(status)
		return
	}

	RespondPublic(w, r, Response{Title: "Status", Description: "Check the availability of Micro and its services.",
		HTML: renderPublicStatusHTML(status)})
}

// InternalStatus is an operator-only snapshot; callers must require admin access.
func InternalStatus() StatusResponse { return buildStatus() }

// RenderInternalStatusHTML returns the internal status HTML for embedding in the admin server page
func RenderInternalStatusHTML() string {
	status := buildStatus()
	return renderStatusHTML(status)
}

// RenderSettledInternalStatusHTML is for the admin snapshot worker only.
// Resolve cold DNS checks before freezing the HTML for a minute. The request
// itself continues to poll the worker, rather than caching “checking” as final.
func RenderSettledInternalStatusHTML() string {
	status := buildStatus()
	deadline := time.Now().Add(dnsTimeout + time.Second)
	for {
		pending := false
		for i, check := range status.Config {
			if check.State != "pending" {
				continue
			}
			domain := os.Getenv("MAIL_DOMAIN")
			selector := settings.Get("MAIL_SELECTOR")
			if selector == "" {
				selector = "default"
			}
			switch check.Name {
			case "DKIM DNS Record":
				status.Config[i] = dnsStatus(check.Name, selector+"._domainkey."+domain, "v=DKIM1")
			case "SPF DNS Record":
				status.Config[i] = dnsStatus(check.Name, domain, "v=spf1")
			case "DMARC DNS Record":
				status.Config[i] = dnsStatus(check.Name, "_dmarc."+domain, "v=DMARC1")
			case "MX DNS Record":
				status.Config[i] = dnsMXStatus(check.Name, domain)
			}
			if status.Config[i].State == "pending" {
				pending = true
			}
		}
		if !pending {
			break
		}
		if time.Now().After(deadline) {
			for i := range status.Config {
				if status.Config[i].State == "pending" {
					status.Config[i].State = "unavailable"
					status.Config[i].Details = "DNS lookup unavailable; will retry"
				}
			}
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return renderStatusHTML(status)
}

func buildStatus() StatusResponse {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	services := []StatusCheck{}
	config := []StatusCheck{}

	// Check DKIM
	if DKIMStatusFunc != nil {
		enabled, domain, selector := DKIMStatusFunc()
		services = append(services, StatusCheck{
			Name:    "DKIM Signing",
			Status:  enabled,
			Details: formatDKIMDetails(enabled, domain, selector),
		})
	}

	// The listeners, off included. This read MAIL_PORT raw and reported
	// "Port off" with a tick beside it, because any non-empty string counted as
	// running — which is the one answer a status page must not give.
	// The defaults come from the constants the listeners themselves read, not
	// from copies here: this table held its own and they drifted, so the page
	// whose job is saying what is running reported a port nothing was on.
	for _, l := range []struct{ name, key, fallback string }{
		{"SMTP Server", "MAIL_PORT", MailPort},
		{"IMAP Server", "IMAP_PORT", IMAPPort},
		{"Submission", "SUBMISSION_PORT", SubmissionPort},
		{"XMPP Server", "XMPP_PORT", XMPPPort},
	} {
		addr, on := ListenAddr(l.key, l.fallback)
		details := "Off"
		if on {
			details = fmt.Sprintf("Port %s", strings.TrimPrefix(addr, ":"))
		}
		services = append(services, StatusCheck{Name: l.name, Status: on, Details: details})
	}

	// Check LLM provider
	llmProvider, llmConfigured := checkLLMConfig()
	services = append(services, StatusCheck{
		Name:    "LLM Provider",
		Status:  llmConfigured,
		Details: llmProvider,
	})

	// And the agent's, which is the one most people mean.
	if AgentStatus != nil {
		agentModel, agentOK := AgentStatus()
		services = append(services, StatusCheck{
			Name:    "Agent model",
			Status:  agentOK,
			Details: agentModel,
		})
	}

	// Add cache stats if Anthropic is configured (stats injected via CacheStatsFunc)
	if os.Getenv("ANTHROPIC_API_KEY") != "" && CacheStatsFunc != nil {
		hits, misses, readTokens, _ := CacheStatsFunc()
		total := hits + misses
		var cacheDetails string
		if total > 0 {
			hitRate := float64(hits) / float64(total) * 100
			cacheDetails = fmt.Sprintf("%.0f%% hit rate (%d/%d), %dk tokens saved", hitRate, hits, total, readTokens/1000)
		} else {
			cacheDetails = "No requests yet"
		}
		services = append(services, StatusCheck{
			Name:    "Prompt Cache",
			Status:  true,
			Details: cacheDetails,
		})
	}

	// Check YouTube API
	youtubeConfigured := os.Getenv("YOUTUBE_API_KEY") != ""
	services = append(services, StatusCheck{
		Name:   "YouTube API",
		Status: youtubeConfigured,
	})

	// Check Google Places API
	googleConfigured := settings.Get("GOOGLE_API_KEY") != ""
	services = append(services, StatusCheck{
		Name:   "Google Places API",
		Status: googleConfigured,
	})

	// Check Payments. Credits are the one thing a caller pays in, so this
	// reports whether they can be bought rather than enumerating rails.
	stripeConfigured := TopUpConfigured != nil && TopUpConfigured()
	paymentsConfigured := stripeConfigured
	quotaMode := "Unlimited (self-hosted)"
	if stripeConfigured {
		quotaMode = "Credits, topped up by card"
	}
	services = append(services, StatusCheck{
		Name:    "Payments",
		Status:  paymentsConfigured,
		Details: quotaMode,
	})

	// Check Daily Digest
	if DigestStatusFunc != nil {
		ok, details := DigestStatusFunc()
		services = append(services, StatusCheck{
			Name:    "Daily Digest",
			Status:  ok,
			Details: details,
		})
	}

	// Check the line at the top of Home
	if BriefStatusFunc != nil {
		ok, details := BriefStatusFunc()
		services = append(services, StatusCheck{
			Name:    "Brief",
			Status:  ok,
			Details: details,
		})
	}

	// Check Search Index
	indexStats := data.GetStats()
	searchStatus := indexStats.TotalEntries > 0
	searchDetails := fmt.Sprintf("FTS5 (%d entries)", indexStats.TotalEntries)
	services = append(services, StatusCheck{
		Name:    "Search",
		Status:  searchStatus,
		Details: searchDetails,
	})

	// Configuration checks
	mailDomain := os.Getenv("MAIL_DOMAIN")
	config = append(config, StatusCheck{
		Name:    "MAIL_DOMAIN",
		Status:  mailDomain != "" && mailDomain != "localhost",
		Details: maskDomain(mailDomain),
	})

	mailSelector := settings.Get("MAIL_SELECTOR")
	if mailSelector == "" {
		mailSelector = "default"
	}
	config = append(config, StatusCheck{
		Name:    "MAIL_SELECTOR",
		Status:  mailSelector != "",
		Details: mailSelector,
	})

	// Check DNS records — from the cache, never on the request. See dnsAnswer.
	if mailDomain != "" && mailDomain != "localhost" && mailSelector != "" {
		config = append(config, dnsMXStatus("MX DNS Record", mailDomain))
		config = append(config, dnsStatus("DKIM DNS Record",
			mailSelector+"._domainkey."+mailDomain, "v=DKIM1"))
		config = append(config, dnsStatus("SPF DNS Record", mailDomain, "v=spf1"))
		config = append(config, dnsStatus("DMARC DNS Record", "_dmarc."+mailDomain, "v=DMARC1"))
	}

	// Calculate overall health
	healthy := true
	for _, s := range services {
		if s.Name == "DKIM Signing" && !s.Status {
			healthy = false
		}
		if s.Name == "LLM Provider" && !s.Status {
			healthy = false
		}
	}

	// Get disk usage
	diskUsed, diskTotal, diskPercent := getDiskUsage()

	return StatusResponse{
		Healthy:   healthy,
		Uptime:    formatUptime(time.Since(startTime)),
		GoVersion: runtime.Version(),
		Memory: MemoryStatus{
			Alloc:      m.Alloc / 1024 / 1024,
			Sys:        m.Sys / 1024 / 1024,
			NumGC:      m.NumGC,
			Goroutines: runtime.NumGoroutine(),
		},
		Disk: DiskStatus{
			UsedGB:  float64(diskUsed) / 1024 / 1024 / 1024,
			TotalGB: float64(diskTotal) / 1024 / 1024 / 1024,
			Percent: diskPercent,
		},
		Services:    services,
		Config:      config,
		OnlineUsers: auth.OnlineCount(),
		IndexStats: IndexStatus{
			Entries: indexStats.TotalEntries,
		},
	}
}

func formatDKIMDetails(enabled bool, domain, selector string) string {
	if !enabled {
		return "Not configured"
	}
	return fmt.Sprintf("%s (selector: %s)", domain, selector)
}

// LLMStatus is set by main.go to internal/model's own view of the model: which
// provider a question would go to, and whether it is answering. A hook because
// internal/model imports this package, so the dependency cannot run the other way.
var LLMStatus func() (string, bool)

// AgentStatus is which model the agent runs on, which is a different question
// from LLMStatus and was being answered by it.
//
// Two independent resolutions exist: ai.resolveProvider decides where a chat
// message, a summary or a moderation call goes, and agent.nativeLLM decides
// where the tool-calling loop goes. They disagreed for months — the agent had
// no Anthropic branch at all, so an instance with both keys ran the agent on
// DeepSeek while this page reported anthropic/claude-sonnet-4-6 and nothing
// anywhere named the model that had actually answered.
//
// They agree again, and the point of reporting both is that nothing stops them
// diverging: setting AGENT_MODEL is supposed to diverge them, and an operator
// who has done that deliberately should be able to see it rather than read a
// line about the wrong path.
var AgentStatus func() (string, bool)

func checkLLMConfig() (provider string, configured bool) {
	if LLMStatus != nil {
		return LLMStatus()
	}
	return "Not configured", false
}

// DiskUsage is how full the disk holding the data directory is.
//
// Exported because the status page is no longer the only reader: admin's
// watcher asks the same question on a timer, and two implementations of "how
// full is the disk" would eventually disagree about it. Zeroes when the
// filesystem will not say.
func DiskUsage() (used, total uint64, percent float64) { return getDiskUsage() }

// getDiskUsage returns disk usage for the data directory
func getDiskUsage() (used, total uint64, percent float64) {
	dataDir := dir.Data()

	// Try to get disk stats using syscall
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dataDir, &stat); err != nil {
		return 0, 0, 0
	}

	total = stat.Blocks * uint64(stat.Bsize)
	free := stat.Bfree * uint64(stat.Bsize)
	used = total - free
	percent = float64(used) / float64(total) * 100
	return
}

func maskDomain(domain string) string {
	if domain == "" || domain == "localhost" {
		return domain
	}
	return domain
}

// A DNS lookup is not a page render.
//
// Mail DNS questions were once asked live on every draw of /status and
// /admin/server. Resolver calls have no useful page-render deadline, and
// against a resolver that is not answering they retry until the stub gives up
// — seconds on a page whose other work is microseconds. That is what a
// twenty-five second /admin/server was, and /status is public, so anyone could
// hold a request open that long.
//
// A published DNS record changes about once in the life of an instance, so the
// answer keeps for dnsTTL and a stale one is refreshed behind the page rather
// than in front of it. Nothing here ever blocks: the first ask on a cold
// process starts the lookup and says so, and the next render has the answer.
const (
	dnsTTL     = 15 * time.Minute
	dnsTimeout = 5 * time.Second
	dnsRetry   = time.Minute
)

type dnsAnswerState struct {
	ok          bool
	unavailable bool
	checked     time.Time // zero until the first lookup returns
	asking      bool
}

var (
	dnsMu      sync.Mutex
	dnsAnswers = map[string]*dnsAnswerState{}
)

// dnsAnswer reports whether a TXT record containing want is published at
// question, and whether that has been established yet.
func dnsAnswer(question, want string) (ok, known, unavailable bool) {
	dnsMu.Lock()
	defer dnsMu.Unlock()

	a := dnsAnswers[question]
	if a == nil {
		a = &dnsAnswerState{}
		dnsAnswers[question] = a
	}
	ttl := dnsTTL
	if a.unavailable {
		ttl = dnsRetry
	}
	if !a.asking && time.Since(a.checked) > ttl {
		a.asking = true
		go lookupDNS(question, want)
	}
	return a.ok, !a.checked.IsZero(), a.unavailable
}

// lookupDNS asks, with a deadline, and records what came back.
func lookupDNS(question, want string) {
	ctx, cancel := context.WithTimeout(context.Background(), dnsTimeout)
	defer cancel()

	found := false
	txts, err := net.DefaultResolver.LookupTXT(ctx, question)
	if err == nil {
		for _, txt := range txts {
			if strings.Contains(txt, want) {
				found = true
				break
			}
		}
	}

	dnsMu.Lock()
	defer dnsMu.Unlock()
	a := dnsAnswers[question]
	if a == nil {
		return
	}
	a.ok = found
	var dnsErr *net.DNSError
	a.unavailable = err != nil && !(errors.As(err, &dnsErr) && dnsErr.IsNotFound)
	a.checked = time.Now()
	a.asking = false
}

// dnsStatus is one of those answers as a row on the status page. An answer that
// has not come back yet says so rather than reporting a missing record, because
// "not checked" and "not published" are different things and only one of them
// is somebody's problem.
func dnsStatus(name, question, want string) StatusCheck {
	ok, known, unavailable := dnsAnswer(question, want)
	return dnsCheck(name, ok, known, unavailable)
}

// dnsMXStatus reports whether the configured mail domain publishes at least
// one MX target. It deliberately does not call that target reachable: firewall,
// TLS proxy and listener checks require a real client from outside the host.
func dnsMXStatus(name, domain string) StatusCheck {
	ok, known, unavailable := dnsMXAnswer(domain)
	return dnsCheck(name, ok, known, unavailable)
}

func dnsMXAnswer(domain string) (ok, known, unavailable bool) {
	key := "mx:" + domain
	dnsMu.Lock()
	defer dnsMu.Unlock()

	a := dnsAnswers[key]
	if a == nil {
		a = &dnsAnswerState{}
		dnsAnswers[key] = a
	}
	ttl := dnsTTL
	if a.unavailable {
		ttl = dnsRetry
	}
	if !a.asking && time.Since(a.checked) > ttl {
		a.asking = true
		go lookupMX(key, domain)
	}
	return a.ok, !a.checked.IsZero(), a.unavailable
}

func lookupMX(key, domain string) {
	ctx, cancel := context.WithTimeout(context.Background(), dnsTimeout)
	defer cancel()

	mx, err := net.DefaultResolver.LookupMX(ctx, domain)
	dnsMu.Lock()
	defer dnsMu.Unlock()
	a := dnsAnswers[key]
	if a == nil {
		return
	}
	a.ok = err == nil && len(mx) > 0
	var dnsErr *net.DNSError
	a.unavailable = err != nil && !(errors.As(err, &dnsErr) && dnsErr.IsNotFound)
	a.checked = time.Now()
	a.asking = false
}

func dnsCheck(name string, ok, known, unavailable bool) StatusCheck {
	c := StatusCheck{Name: name, Status: ok}
	if !known {
		c.Details = "checking…"
		c.State = "pending"
	} else if unavailable {
		c.Details = "DNS lookup unavailable; will retry"
		c.State = "unavailable"
	} else if !ok {
		c.Details = "Record not found"
	} else {
		c.Details = "Record published"
	}
	return c
}

func formatUptime(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60

	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", minutes)
}

func renderStatusHTML(status StatusResponse) string {
	var sb strings.Builder

	// Overall status
	statusIcon := "✓"
	statusClass := "status-ok"
	statusText := "Healthy"
	if !status.Healthy {
		statusIcon = "✗"
		statusClass = "status-error"
		statusText = "Issues Detected"
	}

	sb.WriteString(`<div class="status-page page-section">`)

	// Header
	sb.WriteString(fmt.Sprintf(`<div class="section-actions">
<span class="%s status-icon">%s</span>
<span class="text-18">%s</span>
</div>`, statusClass, statusIcon, statusText))

	// Disk warning
	diskWarning := ""
	if status.Disk.Percent > 90 {
		diskWarning = ` status-error`
	} else if status.Disk.Percent > 75 {
		diskWarning = ` status-warn`
	}

	// System Info
	sb.WriteString(`<div class="page-section">
<h3>System</h3>
<div class="metric-grid">
<div class="metric">
<div class="metric-label">Uptime</div>
<div class="metric-value">` + status.Uptime + `</div>
</div>
<div class="metric">
<div class="metric-label">Memory</div>
<div class="metric-value">` + fmt.Sprintf("%dMB / %dMB", status.Memory.Alloc, status.Memory.Sys) + `</div>
</div>
<div class="metric">
<div class="metric-label">Disk</div>
<div class="metric-value` + diskWarning + `">` + fmt.Sprintf("%.1fGB / %.1fGB (%.0f%%)", status.Disk.UsedGB, status.Disk.TotalGB, status.Disk.Percent) + `</div>
</div>
<div class="metric">
<div class="metric-label">Online Users</div>
<div class="metric-value">` + fmt.Sprintf("%d", status.OnlineUsers) + `</div>
</div>
<div class="metric">
<div class="metric-label">Index Entries</div>
<div class="metric-value">` + fmt.Sprintf("%d", status.IndexStats.Entries) + `</div>
</div>
</div>
</div>`)

	// Services
	sb.WriteString(`<div class="page-section">
<h3>Services</h3>`)
	for _, svc := range status.Services {
		icon := "✓"
		class := "status-ok"
		if !svc.Status {
			icon = "✗"
			class = "status-error"
		}
		details := ""
		if svc.Details != "" {
			details = fmt.Sprintf(`<span class="status-details">%s</span>`, svc.Details)
		}
		sb.WriteString(fmt.Sprintf(`<div class="detail-row">
<span class="status-name">%s</span>
<span class="status-value inline-row">%s<span class="status-icon %s">%s</span></span>
</div>`, svc.Name, details, class, icon))
	}
	sb.WriteString(`</div>`)

	// Configuration
	sb.WriteString(`<div class="page-section">
<h3>Configuration</h3>`)
	for _, cfg := range status.Config {
		icon := "✓"
		class := "status-ok"
		if cfg.State == "pending" || cfg.State == "unavailable" {
			icon = "—"
			class = "text-muted"
		} else if !cfg.Status {
			icon = "✗"
			class = "status-error"
		}
		details := ""
		if cfg.Details != "" {
			details = fmt.Sprintf(`<span class="status-details">%s</span>`, cfg.Details)
		}
		sb.WriteString(fmt.Sprintf(`<div class="detail-row">
<span class="status-name">%s</span>
<span class="status-value inline-row">%s<span class="status-icon %s">%s</span></span>
</div>`, cfg.Name, details, class, icon))
	}
	sb.WriteString(`</div>`)

	sb.WriteString(`</div>`)

	return sb.String()
}
