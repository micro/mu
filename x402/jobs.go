package x402

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"mu/agent"
	"mu/internal/api"
	"mu/internal/origin"
	"mu/internal/quota"
	"mu/internal/service"
	"mu/service/apps"
	"mu/x402/gateway"
	"mu/x402/payment"
)

type jobPolicy struct {
	Cents   int  `json:"cents"`
	Publish bool `json:"publish"`
}
type job struct {
	*agent.Specialist
	jobPolicy
}

func jobs() []job {
	var policies map[string]jobPolicy
	if !payment.Enabled() || origin.Self() == "" || json.Unmarshal([]byte(os.Getenv("MU_PAID_JOBS")), &policies) != nil {
		return nil
	}
	c, err := agent.LoadCatalogue()
	if err != nil {
		return nil
	}
	var list []job
	for key, p := range policies {
		// Unqualified keys retain the existing agent routes and policy format.
		// Workflows require a separately named opt-in; they cannot publish HTML.
		ref := "agent/" + key
		if strings.HasPrefix(key, "workflow/") {
			ref = key
		}
		a := c[ref]
		if a == nil || !a.Available() || p.Cents <= 0 || p.Cents > 10000 {
			continue
		}
		if a.Kind == "workflow" {
			// Longer jobs need durable execution, not a long HTTP request.
			if p.Publish || a.Calls < 1 || a.Calls > 2 {
				continue
			}
		} else if p.Publish && !quota.Metered(quota.OpAppPublish) {
			continue
		}
		list = append(list, job{a, p})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].path() < list[j].path() })

	return list
}
func (j job) path() string {
	if j.Kind == "workflow" {
		return "/jobs/workflow/" + j.Slug
	}
	return "/jobs/" + j.Slug
}
func (j job) operation() string {
	if j.Kind == "workflow" {
		return "workflow_job_" + j.Slug
	}
	return "job_" + j.Slug
}
func (j job) example() map[string]any {
	m := map[string]any{"input": j.Example}
	if j.Publish {
		m["publish"] = true
	}
	return m
}
func (j job) schema() map[string]any {
	props := map[string]any{"input": map[string]any{"type": "string", "maxLength": 12000, "minLength": 1}}
	required := []string{"input"}
	if j.Publish {
		props["publish"] = map[string]any{"type": "boolean", "const": true, "description": "Publish generated HTML publicly"}
		required = append(required, "publish")
	}
	return map[string]any{"type": "object", "required": required, "properties": props, "additionalProperties": false}
}
func (j job) description() string {
	if j.Publish {
		return "Public HTML publication included. " + j.Description
	}
	return j.Description
}
func jobHandler(w http.ResponseWriter, r *http.Request) {
	if !origin.IsX402Host(r) || origin.URL(r) == origin.Self() {
		http.NotFound(w, r)
		return
	}
	for _, j := range jobs() {
		if r.URL.Path == j.path() {
			j.serve(w, r)
			return
		}
	}
	http.NotFound(w, r)
}

var jobSlots = make(chan struct{}, 8)

func (j job) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" && r.Method != "GET" && r.Method != "HEAD" {
		w.WriteHeader(405)
		return
	}
	resource := origin.URL(r) + r.URL.Path
	r = payment.JobRequest(r, j.Cents, j.description(), j.schema(), j.example())
	if !payment.HasPayment(r) || r.Method != "POST" {
		if !payment.WritePaymentRequired(w, "agent_job", resource, r, "Payment required for this specialist job") {
			w.WriteHeader(503)
		}
		return
	}
	var body struct {
		Input   string `json:"input"`
		Publish bool   `json:"publish"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(body.Input) == "" || len(body.Input) > 12000 || j.Publish != body.Publish {
		http.Error(w, "Invalid job input or publication consent", 400)
		return
	}
	select {
	case jobSlots <- struct{}{}:
		defer func() { <-jobSlots }()
	default:
		http.Error(w, "Busy", 429)
		return
	}
	v, err := payment.Verify(r, "agent_job", resource)
	if err != nil || v.Payer() == "" {
		http.Error(w, "Payment verification failed", 402)
		return
	}
	// Synchronous public jobs share the existing request-time budget,
	// including multi-step workflows. Cancellation never settles a result.
	ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
	defer cancel()
	status := j.finish(w, ctx, body.Input, v.Payer(), v.Settle, j.RunWalletJob)
	if status >= 400 {
		v.RecordUncharged(status)
	}
}

type runJob func(context.Context, string, string) (agent.CatalogueResult, error)

func (j job) finish(w http.ResponseWriter, ctx context.Context, input, payer string, settle func() (*payment.SettleResponse, error), run runJob) int {
	answer, err := run(ctx, payer, input)
	if err != nil || strings.TrimSpace(answer.Result) == "" || ctx.Err() != nil {
		http.Error(w, "Job failed", 502)
		return 502
	}
	commit := func() (string, string, error) {
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		receipt, err := settle()
		if err != nil || receipt == nil || !receipt.Success || receipt.Transaction == "" || receipt.Payer != "" && !strings.EqualFold(receipt.Payer, payer) {
			return "", "", errors.New("settlement failed")
		}
		b, _ := json.Marshal(receipt)
		for _, key := range []string{payment.HeaderPaymentRespV1, payment.HeaderPaymentRespV2} {
			w.Header().Set(key, base64.StdEncoding.EncodeToString(b))
		}
		if receipt.ExtensionResponses != "" {
			w.Header().Set(payment.HeaderExtensionResponses, receipt.ExtensionResponses)
		}
		return payer, receipt.Transaction, nil
	}
	if j.Publish {
		doc := strings.TrimSpace(answer.Result)
		if strings.HasPrefix(doc, "```html") {
			doc = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(doc, "```html"), "```"))
		}
		grant, release := apps.WithPublishPayment(service.WithAccount(ctx, "x402:"+payer), commit)
		defer release()
		var result apps.PublishResponse
		err = (apps.Server{}).Publish(grant, &apps.PublishRequest{Name: j.Name, HTML: doc}, &result)
		if err != nil {
			http.Error(w, "Publish failed. Check any payment receipt before retrying.", 502)
			return 502
		}
		answer.Result = result.URL
	} else if _, _, err = commit(); err != nil {
		http.Error(w, "Settlement failed", 502)
		return 502
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(answer)
	return http.StatusOK
}

func openAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		w.WriteHeader(405)
		return
	}
	base := origin.URL(r)
	paths := map[string]any{}
	add := func(path, name, desc string, cents int, schema, example map[string]any) {
		offers := payment.Offers(base+path, cents)
		if len(offers) == 0 {
			return
		}
		paths[path] = map[string]any{"post": map[string]any{
			"operationId": name, "description": desc, "summary": name,
			"x-payment-info": map[string]any{"protocol": "x402", "price": fmt.Sprintf("%.2f", float64(cents)/100), "network": payment.Network(), "accepts": offers},
			"requestBody":    map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": schema, "example": example}}},
			"responses":      map[string]any{"200": map[string]string{"description": "Successful result"}, "402": map[string]string{"description": "Wallet payment required"}}}}
	}
	if payment.Enabled() && origin.IsX402Host(r) && origin.Self() != "" && base != origin.Self() {
		for _, path := range gateway.PaidRESTPaths() {
			if t, ok := api.ToolByName(api.RESTToolName(path)); ok {
				add(path, t.Name, t.Description, max(1, quota.OperationCost(t.WalletOp)), api.ToolSchema(t), gateway.ExampleInput(t))
			}
		}
		for _, j := range jobs() {
			add(j.path(), j.operation(), j.description(), j.Cents, j.schema(), j.example())
		}
	}
	info := map[string]any{"title": x402Name(), "version": "1.0.0"}
	if email := os.Getenv("X402_CONTACT_EMAIL"); email != "" {
		info["contact"] = map[string]string{"email": email}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"openapi": "3.1.0", "info": info, "servers": []map[string]string{{"url": base}}, "paths": paths})
}
