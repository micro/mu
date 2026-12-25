package blog

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-fed/httpsig"
	"mu/internal/app"
	"mu/internal/auth"
	"mu/internal/data"
	"mu/internal/flag"
	"mu/internal/safefetch"
)

// A local author must be explicitly enabled by the operator. A read-only
// installation never makes outbound requests or creates signing keys.
func federating(user string) bool {
	if user == "" || APDomain() == "localhost" || strings.ContainsAny(user, "/?#") {
		return false
	}
	for _, id := range strings.Split(os.Getenv("BLOG_FEDERATE_USERS"), ",") {
		if strings.TrimSpace(id) == user {
			return true
		}
	}
	return false
}

var apLock sync.Mutex
var apSlots = make(chan struct{}, 4)
var apDeliveries = make(chan struct{}, 4)
var apClient = &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{DialContext: safefetch.DialPublic, MaxResponseHeaderBytes: 32768}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func apFile(id, suffix string) string {
	return fmt.Sprintf("activitypub/%x.%s", sha256.Sum256([]byte(apBaseURL()+"/@"+id)), suffix)
}
func signingKey(id string) (*rsa.PrivateKey, error) {
	apLock.Lock()
	defer apLock.Unlock()
	path := apFile(id, "key")
	b, err := data.LoadFile(path)
	if err == nil {
		return x509.ParsePKCS1PrivateKey(b)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	return key, data.SaveFile(path, string(x509.MarshalPKCS1PrivateKey(key)))
}
func actorKey(user, id string) (map[string]string, error) {
	key, e := signingKey(user)
	if e != nil {
		return nil, e
	}
	der, e := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if e != nil {
		return nil, e
	}
	return map[string]string{"id": id + "#main-key", "owner": id, "publicKeyPem": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))}, nil
}

type remoteActor struct {
	ID        string `json:"id"`
	Inbox     string `json:"inbox"`
	PublicKey struct{ ID, Owner, PublicKeyPem string }
}
type follow struct {
	ID, Type, Actor string
	Object          json.RawMessage
}
type subscriber struct{ ID, Inbox string }

func publicHost(raw string) string {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Port() != "" || len(raw) > 2048 {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func verifyActor(r *http.Request, body []byte, actor string) (remoteActor, error) {
	var a remoteActor
	invalid := errors.New("invalid signed activity")
	host := publicHost(actor)
	if host == "" || host == strings.ToLower(APDomain()) || !strings.EqualFold(r.Host, APDomain()) || r.Header.Get("Authorization") != "" {
		return a, invalid
	}
	date, e := http.ParseTime(r.Header.Get("Date"))
	sum := sha256.Sum256(body)
	if e != nil || time.Since(date).Abs() > 5*time.Minute || r.Header.Get("Digest") != "SHA-256="+base64.StdEncoding.EncodeToString(sum[:]) {
		return a, invalid
	}
	// Require signed routing, freshness and body digest. Reject ambiguous fields.
	signed := map[string]bool{}
	for _, part := range strings.Split(r.Header.Get("Signature"), ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' || strings.ContainsAny(v[1:len(v)-1], "\\\"") {
			return a, invalid
		}
		if strings.EqualFold(k, "headers") {
			if k != "headers" || len(signed) > 0 {
				return a, invalid
			}
			for _, name := range strings.Fields(v[1 : len(v)-1]) {
				signed[strings.ToLower(name)] = true
			}
		}
	}
	if len(r.Header.Values("Signature")) != 1 || !signed["(request-target)"] || !signed["host"] || !signed["date"] || !signed["digest"] {
		return a, invalid
	}
	v, e := httpsig.NewVerifier(r)
	if e != nil {
		return a, invalid
	}
	req, e := http.NewRequestWithContext(r.Context(), "GET", actor, nil)
	if e != nil {
		return a, invalid
	}
	req.Header.Set("Accept", "application/activity+json")
	res, e := apClient.Do(req)
	if e != nil {
		return a, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 128<<10)).Decode(&a) != nil || a.ID != actor || a.PublicKey.Owner != actor || a.PublicKey.ID != v.KeyId() || publicHost(a.Inbox) != host {
		return a, invalid
	}
	block, _ := pem.Decode([]byte(a.PublicKey.PublicKeyPem))
	if block == nil {
		return a, invalid
	}
	k, e := x509.ParsePKIXPublicKey(block.Bytes)
	pk, ok := k.(*rsa.PublicKey)
	if e != nil || !ok || pk.N.BitLen() < 2048 || pk.N.BitLen() > 8192 {
		return a, invalid
	}
	return a, v.Verify(pk, httpsig.RSA_SHA256)
}

func deliver(ctx context.Context, user, inbox string, activity any) error {
	if publicHost(inbox) == "" || !federating(user) {
		return errors.New("delivery disabled")
	}
	b, e := json.Marshal(activity)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", inbox, bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/activity+json")
	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	key, e := signingKey(user)
	if e != nil {
		return e
	}
	signer, _, e := httpsig.NewSigner([]httpsig.Algorithm{httpsig.RSA_SHA256}, httpsig.DigestSha256, []string{httpsig.RequestTarget, "host", "date", "digest", "content-type"}, httpsig.Signature, 0)
	if e != nil {
		return e
	}
	if e = signer.SignRequest(key, apBaseURL()+"/@"+user+"#main-key", req, b); e != nil {
		return e
	}
	res, e := apClient.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("delivery status %d", res.StatusCode)
	}
	return nil
}

func subscribers(user string) (map[string]subscriber, error) {
	m := map[string]subscriber{}
	e := data.LoadJSON(apFile(user, "json"), &m)
	if errors.Is(e, os.ErrNotExist) {
		e = nil
	}
	return m, e
}
func changeFollow(user string, a remoteActor, id string, undo bool) error {
	apLock.Lock()
	defer apLock.Unlock()
	m, e := subscribers(user)
	if e != nil {
		return e
	}
	if undo {
		if m[a.ID].ID != id {
			return nil
		}
		delete(m, a.ID)
	} else {
		if _, exists := m[a.ID]; !exists && len(m) >= 1000 {
			return errors.New("follower limit reached")
		}
		m[a.ID] = subscriber{id, a.Inbox}
	}
	return data.SaveJSON(apFile(user, "json"), m)
}
func InboxHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	user := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/@"), "/inbox")
	if !federating(user) {
		http.NotFound(w, r)
		return
	}
	acc, e := auth.GetAccount(user)
	if e != nil || acc.Banned || acc.ID != user {
		http.NotFound(w, r)
		return
	}
	select {
	case apSlots <- struct{}{}:
		defer func() { <-apSlots }()
	default:
		w.WriteHeader(503)
		return
	}
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	var activity follow
	if e != nil || json.Unmarshal(body, &activity) != nil || activity.ID == "" || len(activity.ID) > 2048 {
		w.WriteHeader(400)
		return
	}
	target := apBaseURL() + "/@" + user
	f := activity
	undo := activity.Type == "Undo"
	if undo {
		f = follow{}
		if json.Unmarshal(activity.Object, &f) != nil || f.Actor != activity.Actor {
			w.WriteHeader(400)
			return
		}
	}
	var obj string
	if f.Type != "Follow" || f.ID == "" || len(f.ID) > 2048 || json.Unmarshal(f.Object, &obj) != nil || obj != target {
		w.WriteHeader(422)
		return
	}
	a, e := verifyActor(r, body, activity.Actor)
	if e != nil {
		w.WriteHeader(401)
		return
	}
	if !undo {
		accept := map[string]any{"@context": "https://www.w3.org/ns/activitystreams", "type": "Accept", "actor": target, "id": fmt.Sprintf("%s#accept-%x", target, sha256.Sum256([]byte(f.ID))), "object": map[string]string{"type": "Follow", "actor": f.Actor, "object": target, "id": f.ID}, "to": []string{a.ID}}
		if deliver(r.Context(), user, a.Inbox, accept) != nil {
			w.WriteHeader(502)
			return
		}
	}
	if changeFollow(user, a, f.ID, undo) != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(202)
}

func creation(obj map[string]any) map[string]any {
	return map[string]any{"@context": "https://www.w3.org/ns/activitystreams", "id": fmt.Sprint(obj["id"]) + "#create", "actor": obj["attributedTo"], "type": "Create", "published": obj["published"], "to": obj["to"], "object": obj}
}

// First delivery is best effort. The public outbox remains pullable.
func announceArticle(p Post) {
	if p.Private || !federating(p.AuthorID) {
		return
	}
	select {
	case apDeliveries <- struct{}{}:
	default:
		app.Log("blog", "ActivityPub workers busy for post %s", p.ID)
		return
	}
	go func() {
		defer func() { <-apDeliveries }()
		apLock.Lock()
		followers, e := subscribers(p.AuthorID)
		apLock.Unlock()
		if e != nil {
			return
		}
		acc, e := auth.GetAccount(p.AuthorID)
		if e != nil || acc.Banned {
			return
		}
		activity := creation(postToObject(apBaseURL(), acc, &p))
		for _, f := range followers {
			current, ok := ModerationPublication("post", p.ID)
			if !federating(p.AuthorID) || !ok || current.Revision != postPublicationRevision(&p) || flag.IsHidden("post", p.ID) {
				return
			}
			if err := deliver(context.Background(), p.AuthorID, f.Inbox, activity); err != nil {
				app.Log("blog", "ActivityPub delivery failed for post %s", p.ID)
			}
		}
	}()
}
