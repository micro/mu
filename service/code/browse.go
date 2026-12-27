package code

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"path"
	"sort"
	"strings"

	"mu/internal/app"
)

func repoURL(repo, file string) string {
	v := url.Values{"repo": {repo}}
	if file != "" {
		v.Set("path", file)
	}
	return "/code?" + v.Encode()
}

func browse(ctx context.Context, token, lang, query string) string {
	var b strings.Builder
	b.WriteString(app.SearchBar("/code?view=search", "Search GitHub repositories", query, token))
	if query != "" {
		b.WriteString(`<div class="section-card-head"><h2>Search results</h2><a href="/code">Trending</a></div>`)
	} else {
		if lang != "all" {
			lang = "go"
		}
		b.WriteString(`<div class="section-card-head"><h2>Trending today</h2><a href="/code?view=git">Git workspace</a></div>` + app.ViewNavigation("Language", lang, []app.ViewLink{{Key: "go", Label: "Go", URL: "/code"}, {Key: "all", Label: "All", URL: "/code?language=all"}}, true))
	}
	var results SearchResponse
	if err := (Server{}).Search(ctx, &SearchRequest{Query: query, Language: lang}, &results); err != nil {
		return b.String() + app.Problem(err.Error())
	}
	if len(results.Repositories) == 0 {
		return b.String() + app.Empty("No public repositories found. Try a different search.")
	}
	b.WriteString(`<div class="collection-list">`)
	for _, repo := range results.Repositories {
		meta := fmt.Sprintf("%d stars", repo.Stars)
		if repo.Language != "" {
			meta = repo.Language + " · " + meta
		}
		b.WriteString(`<a class="list-row" href="` + html.EscapeString(repoURL(repo.Name, "")) + `"><div class="grow" style="min-width:0;overflow-wrap:anywhere"><strong class="record-title">` + html.EscapeString(repo.Name) + `</strong>`)
		if repo.Description != "" {
			b.WriteString(`<p>` + html.EscapeString(repo.Description) + `</p>`)
		}
		b.WriteString(`<span class="text-muted text-sm">` + html.EscapeString(meta) + `</span></div></a>`)
	}
	return b.String() + "</div>"
}

func repository(ctx context.Context, repo, file string) string {
	if !validRepo(repo) {
		return app.Problem("Use a GitHub owner/repository name.")
	}
	var b strings.Builder
	b.WriteString(`<div class="form-actions"><a href="/code">Code</a>` + app.TextLink("GitHub", "https://github.com/"+repo) + app.TextLink("Git workspace", "/code?view=git&repo="+url.QueryEscape(repo)) + `</div><h2 style="overflow-wrap:anywhere">` + html.EscapeString(repo) + `</h2>`)
	active := "readme"
	if file != "" {
		active = "files"
	}
	b.WriteString(app.ViewNavigation("Repository", active, []app.ViewLink{{Key: "readme", Label: "README", URL: repoURL(repo, "")}, {Key: "files", Label: "Files", URL: repoURL(repo, ".")}}, false))
	if file != "" && file != "." {
		b.WriteString(`<div style="overflow-wrap:anywhere">` + app.TextLink("Up one level", repoURL(repo, path.Dir(file))) + " · " + html.EscapeString(file) + `</div>`)
	}
	var out ReadResponse
	if err := (Server{}).Read(ctx, &ReadRequest{Repository: repo, Path: file}, &out); err != nil {
		return b.String() + app.Problem(err.Error())
	}
	switch {
	case file == "":
		b.WriteString(`<article style="min-width:0;overflow:auto;overflow-wrap:anywhere">` + string(app.RenderNoImages([]byte(out.Text))) + `</article>`)
	case out.File != "":
		b.WriteString(`<pre style="max-width:100%;overflow:auto" tabindex="0">` + html.EscapeString(out.Text) + `</pre>`)
	default:
		sort.SliceStable(out.Entries, func(i, j int) bool { return out.Entries[i].Type == "dir" && out.Entries[j].Type != "dir" })
		b.WriteString(`<div class="collection-list">`)
		for _, entry := range out.Entries {
			if entry.Name == "." || entry.Name == ".." || strings.Contains(entry.Name, "/") {
				continue
			}
			label := entry.Name
			if entry.Type == "dir" {
				label += "/"
			}
			b.WriteString(`<a class="list-row" style="overflow-wrap:anywhere" href="` + html.EscapeString(repoURL(repo, path.Join(file, entry.Name))) + `">` + html.EscapeString(label) + `</a>`)
		}
		b.WriteString("</div>")
	}
	if out.Truncated {
		b.WriteString(app.Note("Preview truncated. Open GitHub for the complete version."))
	}
	return b.String()
}
