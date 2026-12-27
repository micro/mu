package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"mu/internal/result"
)

const appsHelp = `Build a self-contained HTML app in your own editor.

  mu apps init SLUG                   Create SLUG/index.html
  mu apps dev [FILE]                  Preview on loopback, refresh to see edits
  mu apps deploy --new SLUG [FILE]    Create a private app
  mu apps deploy --update SLUG [FILE] Replace an owned app's live HTML

FILE defaults to index.html. Use a built, self-contained file up to 256 KiB.
Preview has no Micro services. Deploy uses mu login or MU_URL and MU_TOKEN.
Use the assigned slug for updates. Existing visibility and pricing are preserved.
`

var appSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$`)

// Leave other two-word commands (apps list, apps read, etc.) on the tool path.
func appCommand(args []string) bool {
	if len(args) == 0 {
		return true
	}
	switch args[0] {
	case "init", "dev", "deploy", "help", "-h", "--help":
		return true
	}
	return false
}

func runApps(args []string, rc *ResolvedConfig) int {
	if len(args) == 0 || args[0] == "help" || args[len(args)-1] == "-h" || args[len(args)-1] == "--help" {
		fmt.Print(appsHelp)
		return 0
	}
	if err := appProject(args, NewClient(rc), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func appProject(args []string, c *Client, out io.Writer) error {
	file := "index.html"
	switch {
	case args[0] == "init" && len(args) == 2:
		slug := args[1]
		if !appSlug.MatchString(slug) {
			return errors.New("use 3–50 lowercase letters, numbers or internal hyphens")
		}
		if err := os.Mkdir(slug, 0755); err != nil {
			return err
		}
		name := strings.ReplaceAll(slug, "-", " ")
		page := `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + name + `</title>
<style>body{font:1rem/1.5 system-ui;max-width:40rem;margin:2rem auto;padding:0 1rem}h1{text-transform:capitalize}</style>
</head>
<body><h1>` + name + `</h1><p>Edit index.html and refresh the preview.</p></body>
</html>
`
		if err := os.WriteFile(filepath.Join(slug, file), []byte(page), 0644); err != nil {
			return err
		}
		fmt.Fprintf(out, "Created %s/index.html\ncd %s && mu apps dev\n", slug, slug)
		return nil
	case args[0] == "dev" && len(args) <= 2:
		if len(args) == 2 {
			file = args[1]
		}
		if _, err := readArtifact(file); err != nil {
			return err
		}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Preview http://%s/ (local HTML only, Ctrl+C to stop)\n", ln.Addr())
		server := http.Server{Handler: previewApp(file, ln.Addr().String()), ReadHeaderTimeout: 5 * time.Second}
		return server.Serve(ln)
	case args[0] == "deploy" && (len(args) == 3 || len(args) == 4) && (args[1] == "--new" || args[1] == "--update"):
		if len(args) == 4 {
			file = args[3]
		}
		return deployApp(c, out, args[1] == "--new", args[2], file)
	default:
		return errors.New(appsHelp)
	}
}

func readArtifact(file string) (string, error) {
	const limit = 256 << 10
	switch strings.ToLower(filepath.Ext(file)) {
	case ".html", ".htm":
	default:
		return "", errors.New("select a .html or .htm file")
	}
	info, err := os.Lstat(file)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("expected a regular HTML file")
	}
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return "", err
	}
	if len(data) > limit || !utf8.Valid(data) || strings.TrimSpace(string(data)) == "" {
		return "", errors.New("expected nonempty UTF-8 HTML up to 256 KiB")
	}
	return string(data), nil
}

// Never expose the source directory, credentials or a deployment endpoint.
func previewApp(file, host string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.NotFound(w, r)
			return
		}
		page, err := readArtifact(file)
		if err != nil {
			http.Error(w, "Cannot read app HTML", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-forms; form-action 'none'; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; font-src data:")
		io.WriteString(w, page)
	})
	return mux
}

func appOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return false
	}
	local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	return u.Scheme == "https" || (u.Scheme == "http" && local)
}

func deployApp(c *Client, out io.Writer, create bool, slug, file string) error {
	if !appSlug.MatchString(slug) {
		return errors.New("use 3–50 lowercase letters, numbers or internal hyphens")
	}
	if !appOrigin(c.URL) {
		return errors.New("use an HTTPS server origin or local development server")
	}
	if c.Token == "" {
		return errors.New("run mu login or set MU_TOKEN before deploying")
	}
	page, err := readArtifact(file)
	if err != nil {
		return err
	}
	payload := map[string]any{"slug": slug, "html": page}
	path := "/api/v1/apps/edit"
	if create {
		path = "/api/v1/apps/create"
		payload["name"] = strings.ReplaceAll(slug, "-", " ")
		payload["private"] = true
	}
	data, err := c.productRequest(productCommand{method: http.MethodPost, path: path}, payload)
	if err != nil {
		return err
	}
	var reply struct {
		Data   struct{ Item result.Item }
		Result string
		Error  json.RawMessage
	}
	if err := json.Unmarshal(data, &reply); err != nil || reply.Error != nil || reply.Result == "" {
		return errors.New("deployment not confirmed, check the app in Micro before retrying")
	}
	// Creation can suffix a taken slug. Never guess the target of a later edit.
	if create {
		if reply.Data.Item.Kind != "app" || !appSlug.MatchString(reply.Data.Item.ID) {
			return errors.New("no assigned slug returned, check Studio before retrying")
		}
		slug = reply.Data.Item.ID
	}
	fmt.Fprintf(out, "%s/apps/%s\n", c.URL, slug)
	return nil
}
