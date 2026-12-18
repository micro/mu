package account

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"mu/internal/app"
	"mu/internal/auth"
)

const maxAccountExportBytes = 512 << 20

// ExportFile is one portable file contributed by an account-owned store.
// Sources are assembled by internal/server, where the product packages meet;
// services do not import Account to participate.
type ExportFile struct {
	Path string
	Data []byte
	// Write streams content that should not be materialized as one large byte
	// slice. Set either Data or Write, never both.
	Write func(io.Writer) error
}

// ExportSource emits files owned by exactly one authenticated account. Emitting
// one file at a time keeps a large workspace from being held in memory twice
// while its ZIP archive is built.
type ExportSource func(accountID string, emit func(ExportFile) error) error

type exportManifest struct {
	Schema   int                   `json:"schema"`
	Account  string                `json:"account"`
	Created  time.Time             `json:"created"`
	Entries  []exportManifestEntry `json:"entries"`
	Excluded []string              `json:"excluded"`
}

type exportManifestEntry struct {
	Path   string `json:"path"`
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
}

// ExportJSON makes a JSON export source without each store having to know the
// archive format.
func ExportJSON(name string, read func(string) (any, error)) ExportSource {
	return func(owner string, emit func(ExportFile) error) error {
		value, err := read(owner)
		if err != nil {
			return err
		}
		return emit(ExportJSONFile(name, value))
	}
}

// ExportJSONFile streams a JSON value into an export rather than allocating a
// second, fully serialized copy of an in-memory store.
func ExportJSONFile(name string, value any) ExportFile {
	return ExportFile{Path: name, Write: func(w io.Writer) error {
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	}}
}

// ExportHandler serves a complete, account-scoped workspace export. It is a
// POST because this sensitive bulk read should require an intentional action
// and the same CSRF proof as account mutations.
func ExportHandler(sources ...ExportSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, acc, err := auth.RequireSession(r)
		if err != nil {
			app.RedirectToLogin(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			app.Error(w, r, http.StatusMethodNotAllowed, "Use the Download export button from Account.")
			return
		}
		if !auth.StrictCSRF(r) {
			app.Forbidden(w, r, "Invalid form token")
			return
		}

		archive, err := os.CreateTemp("", "mu-account-export-*.zip")
		if err != nil {
			app.Log("account", "export for %s failed: %v", acc.ID, err)
			app.Error(w, r, http.StatusInternalServerError, "Your export could not be completed. Nothing was changed.")
			return
		}
		name := archive.Name()
		defer func() {
			_ = archive.Close()
			_ = os.Remove(name)
		}()
		if err = writeAccountExport(archive, acc, sources); err != nil {
			app.Log("account", "export for %s failed: %v", acc.ID, err)
			app.Error(w, r, http.StatusInternalServerError, "Your export could not be completed. Nothing was changed.")
			return
		}
		info, err := archive.Stat()
		if err == nil {
			_, err = archive.Seek(0, io.SeekStart)
		}
		if err != nil {
			app.Log("account", "export for %s failed: %v", acc.ID, err)
			app.Error(w, r, http.StatusInternalServerError, "Your export could not be completed. Nothing was changed.")
			return
		}

		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="mu-`+acc.ID+`-`+time.Now().UTC().Format("2006-01-02")+`.zip"`)
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, archive)
	}
}

func writeAccountExport(out io.Writer, acc *auth.Account, sources []ExportSource) error {
	profile := struct {
		ID              string               `json:"id"`
		Name            string               `json:"name"`
		Avatar          string               `json:"avatar,omitempty"`
		Created         time.Time            `json:"created"`
		Language        string               `json:"language,omitempty"`
		Feed            auth.FeedPreferences `json:"feed,omitzero"`
		Place           string               `json:"place,omitempty"`
		Latitude        float64              `json:"latitude,omitempty"`
		Longitude       float64              `json:"longitude,omitempty"`
		Timezone        string               `json:"timezone,omitempty"`
		Pinned          []string             `json:"pinned,omitempty"`
		Email           string               `json:"email,omitempty"`
		EmailVerified   bool                 `json:"email_verified,omitempty"`
		VerifiedAt      time.Time            `json:"email_verified_at,omitempty"`
		VerifiedAliases []string             `json:"verified_aliases,omitempty"`
	}{
		ID: acc.ID, Name: acc.Name, Avatar: acc.Avatar, Created: acc.Created,
		Language: acc.Language, Feed: acc.Feed, Place: acc.Place, Latitude: acc.Lat,
		Longitude: acc.Lon, Timezone: acc.Zone, Pinned: append([]string(nil), acc.Pinned...),
		Email: acc.Email, EmailVerified: acc.EmailVerified, VerifiedAt: acc.EmailVerifiedAt,
		VerifiedAliases: append([]string(nil), acc.Addresses...),
	}
	profileJSON, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return err
	}
	manifest := exportManifest{
		Schema: 1, Account: acc.ID, Created: time.Now().UTC(),
		Excluded: []string{
			"password hashes, sessions, passkeys, live verification codes, API and OAuth credentials, and SSH keys",
			"payment methods, provider credentials, server settings, and external account tokens",
			"wallet private keys (use the separate Wallet export when needed)",
			"data held only by connected providers and shared group-owned records",
			"shared caches, search indexes, thumbnails, and other rebuildable runtime data",
		},
	}
	zw := zip.NewWriter(out)
	seen := map[string]bool{}
	total := int64(0)
	emit := func(file ExportFile) error {
		name := path.Clean(strings.TrimSpace(file.Path))
		if name == "." || strings.HasPrefix(name, "/") || strings.Contains(name, `\`) || name == ".." || strings.HasPrefix(name, "../") || seen[name] || name == "manifest.json" {
			return fmt.Errorf("account export: invalid or duplicate path %q", file.Path)
		}
		if file.Write != nil && file.Data != nil {
			return fmt.Errorf("account export: file %q has two content sources", file.Path)
		}
		entry, err := zw.Create(name)
		if err != nil {
			return err
		}
		hash := sha256.New()
		writer := &exportBudgetWriter{writer: io.MultiWriter(entry, hash), remaining: int64(maxAccountExportBytes) - total}
		if file.Write != nil {
			err = file.Write(writer)
		} else {
			_, err = writer.Write(file.Data)
		}
		if err != nil {
			return err
		}
		total += writer.written
		manifest.Entries = append(manifest.Entries, exportManifestEntry{Path: name, Size: int(writer.written), SHA256: hex.EncodeToString(hash.Sum(nil))})
		seen[name] = true
		return nil
	}
	if err := emit(ExportFile{Path: "account/profile.json", Data: append(profileJSON, '\n')}); err != nil {
		_ = zw.Close()
		return err
	}
	for _, source := range sources {
		if err := source(acc.ID, emit); err != nil {
			_ = zw.Close()
			return err
		}
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = zw.Close()
		return err
	}
	entry, err := zw.Create("manifest.json")
	if err == nil {
		_, err = entry.Write(append(manifestJSON, '\n'))
	}
	if closeErr := zw.Close(); err == nil {
		err = closeErr
	}
	return err
}

type exportBudgetWriter struct {
	writer    io.Writer
	remaining int64
	written   int64
}

func (w *exportBudgetWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.remaining-w.written {
		return 0, fmt.Errorf("account export exceeds %d bytes", maxAccountExportBytes)
	}
	n, err := w.writer.Write(data)
	w.written += int64(n)
	return n, err
}
