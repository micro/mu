package audio

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"mu/internal/auth"
	"mu/internal/files"
	"mu/internal/service"
)

// A complete tiny PCM WAV fixture, not a network or provider call.
func wav() []byte {
	b := make([]byte, 46)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], 8000)
	binary.LittleEndian.PutUint32(b[28:], 16000)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], 2)
	return b
}

func TestAudioSharesCanonicalFilesAndOwnerBoundary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := service.WithAccount(context.Background(), "audio-owner")
	foreign := service.WithAccount(context.Background(), "audio-other")
	s := Server{}
	var uploaded ClipResponse
	if err := s.Upload(ctx, &UploadRequest{Name: "Note", Content: base64.StdEncoding.EncodeToString(wav())}, &uploaded); err != nil {
		t.Fatal(err)
	}
	c := uploaded.Clip
	if c == nil || c.Public || c.Name != "Note.wav" || c.Type != "audio/wav" || c.Playback != "/audio/play/"+c.ID {
		t.Fatalf("invalid stored clip: %#v", c)
	}
	f, body, err := files.Get("audio-owner", c.ID)
	if err != nil || f.Public || !bytes.Equal(body, wav()) {
		t.Fatal("recording not in canonical Files", err)
	}
	var l ListResponse
	if err := s.List(foreign, &ListRequest{}, &l); err != nil || len(l.Clips) != 0 {
		t.Fatal("foreign clip listed", err)
	}
	if err := s.Get(foreign, &GetRequest{ID: c.ID}, new(ClipResponse)); err == nil {
		t.Fatal("foreign clip read")
	}
	if err := s.Share(foreign, &ShareRequest{ID: c.ID, Public: true}, new(ClipResponse)); err == nil {
		t.Fatal("foreign share succeeded")
	}
	if err := s.Share(ctx, &ShareRequest{ID: c.ID, Public: true}, new(ClipResponse)); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(foreign, &GetRequest{ID: c.ID}, new(DeleteResponse)); err == nil {
		t.Fatal("public clip deleted by foreign caller")
	}
	if _, body, err := read("", c.ID); err != nil || !bytes.Equal(body, wav()) {
		t.Fatal("shared playback inaccessible", err)
	}
	if err := s.Share(ctx, &ShareRequest{ID: c.ID, Public: false}, new(ClipResponse)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := read("", c.ID); err == nil {
		t.Fatal("unshared recording still accessible")
	}
	if err := s.Delete(ctx, &GetRequest{ID: c.ID}, new(DeleteResponse)); err != nil {
		t.Fatal(err)
	}
	if len(files.List("audio-owner")) != 0 {
		t.Fatal("deleted recording remains in Files")
	}
}

func TestAudioRejectsNonMediaAndBounds(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "audio-input-owner"
	ctx := service.WithAccount(context.Background(), owner)
	for _, value := range []string{"!", base64.StdEncoding.EncodeToString([]byte("<script>alert(1)</script>")), base64.StdEncoding.EncodeToString(make([]byte, UploadLimit+1))} {
		if err := (Server{}).Upload(ctx, &UploadRequest{Content: value}, new(ClipResponse)); err == nil {
			t.Fatal("invalid audio accepted")
		}
	}
	f, err := files.Put(owner, "evil.wav", "audio/wav", "<html>untrusted</html>", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := read(owner, f.ID); err == nil {
		t.Fatal("false audio MIME accepted for inline playback")
	}
}

func TestAudioPageCSRFAndPrivatePlayback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const owner = "audio-web-owner"
	auth.SetAccountForTest(&auth.Account{ID: owner})
	defer auth.RemoveAccountForTest(owner)
	sess, err := auth.CreateSession(owner)
	if err != nil {
		t.Fatal(err)
	}
	req := func(method, path string, body *bytes.Buffer) *http.Request {
		r := httptest.NewRequest(method, path, body)
		r.AddCookie(&http.Cookie{Name: "session", Value: sess.Token})
		return r
	}
	upload := func(csrf bool) *httptest.ResponseRecorder {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		m.WriteField("action", "upload")
		f, _ := m.CreateFormFile("file", "voice.wav")
		f.Write(wav())
		m.Close()
		r := req(http.MethodPost, "/audio", &b)
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set("Accept", "application/json")
		if csrf {
			r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w
	}
	if w := upload(false); w.Code != 403 {
		t.Fatalf("missing CSRF: %d", w.Code)
	}
	if len(list(owner)) != 0 {
		t.Fatal("invalid upload wrote file")
	}
	if w := upload(true); w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	clips := list(owner)
	if len(clips) != 1 {
		t.Fatalf("clips: %d", len(clips))
	}
	c := clips[0]
	r := req(http.MethodGet, "/audio", &bytes.Buffer{})
	w := httptest.NewRecorder()
	Handler(w, r)
	if strings.Contains(w.Body.String(), `data-audio-recorder`) || !strings.Contains(w.Body.String(), c.Playback) || !strings.Contains(w.Body.String(), `/audio/new`) {
		t.Fatal("recording collection or editor link missing")
	}
	r = req(http.MethodGet, "/audio/new", &bytes.Buffer{})
	w = httptest.NewRecorder()
	Handler(w, r)
	if !strings.Contains(w.Body.String(), `data-audio-recorder`) || !strings.Contains(w.Body.String(), `record-editor`) || !strings.Contains(w.Body.String(), `All recordings`) {
		t.Fatal("recording editor missing")
	}
	w = httptest.NewRecorder()
	Handler(w, httptest.NewRequest(http.MethodGet, c.Playback, nil))
	if w.Code != 404 {
		t.Fatal("anonymous playback of private recording")
	}
	r = req(http.MethodGet, c.Playback, &bytes.Buffer{})
	r.Header.Set("Range", "bytes=0-11")
	w = httptest.NewRecorder()
	Handler(w, r)
	if w.Code != 206 || w.Body.String() != string(wav()[:12]) || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("range: %d %q", w.Code, w.Body.String())
	}
	form := url.Values{"action": {"share"}, "public": {"1"}, "id": {c.ID}}
	r = req(http.MethodPost, "/audio", bytes.NewBufferString(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("X-CSRF-Token", auth.CSRFToken(r))
	w = httptest.NewRecorder()
	Handler(w, r)
	if w.Code != 303 {
		t.Fatalf("share: %d", w.Code)
	}
	w = httptest.NewRecorder()
	Handler(w, httptest.NewRequest(http.MethodGet, c.Playback, nil))
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), wav()) {
		t.Fatalf("public playback: %d", w.Code)
	}
}

func TestTaglessMP3(t *testing.T) {
	// Existing real, licensed repository MP3, stripped of optional ID3 metadata.
	raw, err := os.ReadFile("../../examples/apps/education/content/arabic-audio/category-1.mp3")
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 10 || string(raw[:3]) != "ID3" {
		t.Fatal("fixture lacks ID3 header")
	}
	n := 10 + (int(raw[6]) << 21) + (int(raw[7]) << 14) + (int(raw[8]) << 7) + int(raw[9])
	if n >= len(raw) {
		t.Fatal("invalid fixture tag")
	}
	raw = raw[n:]
	if audioType(raw) != "audio/mpeg" {
		t.Fatal("tagless MP3 not recognized")
	}
	t.Setenv("HOME", t.TempDir())
	c, err := save("mp3-owner", "Recording", raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, stored, err := read("mp3-owner", c.ID); err != nil || !bytes.Equal(stored, raw) {
		t.Fatalf("tagless MP3 playback: %v", err)
	}
	for _, invalid := range [][]byte{
		{0xff, 0xfb, 0x90, 0x00},
		{0xff, 0xfb, 0xf0, 0x00},
		append([]byte{0xff, 0xf1, 0x50, 0x00}, make([]byte, 1000)...),
		append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 1000)...),
	} {
		if audioType(invalid) != "" {
			t.Fatalf("invalid MPEG input accepted: %x", invalid[:4])
		}
	}
}
