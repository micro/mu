// Package audio provides voice recordings over Mu's existing Files store.
// It introduces neither a second file store nor an external audio provider.
package audio

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"mu/internal/app"
	"mu/internal/files"
	"mu/internal/service"
)

// UploadLimit leaves room for base64 and JSON in the runtime's 1 MiB API limit.
// The browser multipart uploader uses the existing Files maximum instead.
const UploadLimit = 700 << 10

type Clip struct {
	*files.File `json:"file"`
	Playback    string `json:"playback" description:"Playback URL; private until explicitly shared"`
}

func clip(f *files.File) *Clip {
	return &Clip{File: f, Playback: "/audio/play/" + f.ID}
}

// Accept only recognized media containers, never caller-supplied MIME types.
// WebM and MP4 may also contain video; the audio player only exposes sound.
func audioType(raw []byte) string {
	switch http.DetectContentType(raw) {
	case "audio/wave":
		return "audio/wav"
	case "audio/mpeg":
		return "audio/mpeg"
	case "application/ogg":
		return "audio/ogg"
	case "video/webm":
		return "audio/webm"
	case "video/mp4":
		return "audio/mp4"
	default:
		return ""
	}
}

func save(owner, name string, raw []byte) (*Clip, error) {
	if owner == "" {
		return nil, service.Fail(401, "sign in to save audio")
	}
	if len(raw) == 0 || len(raw) > files.MaxBytes {
		return nil, service.Fail(400, "choose a recording up to 10 MB")
	}
	kind := audioType(raw)
	if kind == "" {
		return nil, service.Fail(400, "choose a supported audio recording (WAV, MP3, Ogg, WebM or MP4)")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Voice note"
	}
	if len(name) > 255 {
		return nil, service.Fail(400, "recording name is too long")
	}
	if !strings.HasSuffix(strings.ToLower(name), extension(kind)) && !(kind == "audio/mp4" && strings.HasSuffix(strings.ToLower(name), ".mp4")) {
		name += extension(kind)
	}
	f, err := files.Put(owner, name, kind, string(raw), "")
	if err != nil {
		return nil, err
	}
	return clip(f), nil
}

func extension(kind string) string {
	switch kind {
	case "audio/wav":
		return ".wav"
	case "audio/mpeg":
		return ".mp3"
	case "audio/ogg":
		return ".ogg"
	case "audio/webm":
		return ".webm"
	case "audio/mp4":
		return ".m4a"
	}
	return ""
}

func list(owner string) []*Clip {
	out := make([]*Clip, 0)
	for _, f := range files.List(owner) {
		if extension(f.Type) != "" {
			out = append(out, clip(f))
		}
	}
	return out
}

// read checks storage permissions and validates bytes again, because other
// Files doors can create or replace records without Audio's validation.
func read(owner, id string) (*Clip, []byte, error) {
	f, raw, err := files.Get(owner, id)
	if err != nil || extension(f.Type) == "" || audioType(raw) != f.Type {
		return nil, nil, service.Fail(404, "recording not found")
	}
	return clip(f), raw, nil
}

type Server struct{}

type UploadRequest struct {
	Name    string `json:"name,omitempty" description:"Name of the recording"`
	Content string `json:"content" required:"true" description:"Base64 audio recording, up to 700 KiB decoded"`
}
type ClipResponse struct {
	Clip *Clip `json:"clip"`
}

func (Server) Upload(ctx context.Context, req *UploadRequest, rsp *ClipResponse) error {
	if len(req.Content) > base64.StdEncoding.EncodedLen(UploadLimit) {
		return service.Fail(400, "recording exceeds the API's 700 KiB limit")
	}
	raw, err := base64.StdEncoding.DecodeString(req.Content)
	if err != nil || len(raw) > UploadLimit {
		return service.Fail(400, "invalid or oversized base64 recording")
	}
	rsp.Clip, err = save(service.AccountFrom(ctx), req.Name, raw)
	return err
}

type ListRequest struct{}
type ListResponse struct {
	Clips []*Clip `json:"clips" description:"Audio recordings among the caller's recent files, newest first"`
}

func (Server) List(ctx context.Context, _ *ListRequest, rsp *ListResponse) error {
	owner := service.AccountFrom(ctx)
	if owner == "" {
		return service.Fail(401, "sign in to list recordings")
	}
	rsp.Clips = list(owner)
	return nil
}

type GetRequest struct {
	ID string `json:"id" required:"true" description:"Recording ID"`
}

func (Server) Get(ctx context.Context, req *GetRequest, rsp *ClipResponse) error {
	c, _, err := read(service.AccountFrom(ctx), req.ID)
	rsp.Clip = c
	return err
}

type ShareRequest struct {
	ID     string `json:"id" required:"true" description:"Recording ID"`
	Public bool   `json:"public" required:"true" description:"True allows anyone with the link to listen or download; false makes it private"`
}

func (Server) Share(ctx context.Context, req *ShareRequest, rsp *ClipResponse) error {
	owner := service.AccountFrom(ctx)
	c, _, err := read(owner, req.ID)
	if err != nil || owner == "" || c.Owner != owner {
		return service.Fail(404, "recording not found")
	}
	f, err := files.Share(owner, req.ID, req.Public)
	if err != nil {
		return err
	}
	rsp.Clip = clip(f)
	return nil
}

type DeleteResponse struct {
	Result string `json:"result"`
}

func (Server) Delete(ctx context.Context, req *GetRequest, rsp *DeleteResponse) error {
	owner := service.AccountFrom(ctx)
	c, _, err := read(owner, req.ID)
	if err != nil || owner == "" || c.Owner != owner {
		return service.Fail(404, "recording not found")
	}
	if err := files.Delete(owner, req.ID); err != nil {
		return err
	}
	rsp.Result = fmt.Sprintf("Deleted %s", c.Name)
	return nil
}

var Spec = service.Spec{
	Name: "audio", Handler: new(Server), Description: "Record, store, play and share audio", Page: "/audio", Icon: "audio.svg", Scoped: true,
	Endpoints: map[string]service.Endpoint{
		"Upload": {Writes: true, Doc: "Save a private audio recording from base64 (up to 700 KiB)."},
		"List":   {Doc: "List your recent audio recordings."},
		"Get":    {Doc: "Get audio metadata and playback/download links."},
		"Share":  {Writes: true, Destructive: true, Doc: "Explicitly make a recording accessible to anyone with its link, or private again."},
		"Delete": {Destructive: true, Doc: "Permanently delete a recording you own."},
	},
}

func Load() {
	if err := service.Register(Spec); err != nil {
		app.Log("audio", "service register failed: %v", err)
	}
}
