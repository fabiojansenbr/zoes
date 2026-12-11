package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func renderPage(t *testing.T, pages, args string) (map[string]any, bool) {
	t.Helper()
	f := newFixture(t)
	k := NewToolkit(f.host)
	k.Pages = pages
	res, _ := k.Call(context.Background(), Grant{Terminal: "t-parent", Agent: "claude"}, "html_render", []byte(args))
	var sc map[string]any
	b, _ := json.Marshal(res["structuredContent"])
	json.Unmarshal(b, &sc)
	return sc, res["isError"] == true
}

func TestHtmlRenderKeepsAPageWrittenFromHtmlNamedByItsContent(t *testing.T) {
	pages := t.TempDir()
	sc, failed := renderPage(t, pages, `{"title":" Sales ","html":"<h1>Q3</h1>"}`)
	if failed {
		t.Fatalf("failed: %v", sc)
	}
	path, _ := sc["path"].(string)
	if filepath.Dir(path) != pages || !strings.HasSuffix(path, ".html") || sc["title"] != "Sales" {
		t.Fatalf("result = %v", sc)
	}
	if b, _ := os.ReadFile(path); string(b) != "<h1>Q3</h1>" {
		t.Fatalf("page holds %q", b)
	}
	again, _ := renderPage(t, pages, `{"title":"Sales again","html":"<h1>Q3</h1>"}`)
	if again["path"] != path {
		t.Fatalf("the same page was kept twice: %v and %v", path, again["path"])
	}
}

func TestHtmlRenderShowsAnHtmlFileTheAgentWroteUnderItsFolderOrAnywhere(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "chart.HTML")
	os.WriteFile(file, []byte("<p>"), 0o644)
	sc, failed := renderPage(t, "", `{"title":"Chart","path":"`+file+`"}`)
	if failed || sc["path"] != file {
		t.Fatalf("result = %v", sc)
	}
}

func TestHtmlRenderRefusesAPageItCantShow(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.md")
	os.WriteFile(notes, []byte("#"), 0o644)
	for _, args := range []string{
		`{"html":"<p>"}`,
		`{"title":"` + strings.Repeat("x", 201) + `","html":"<p>"}`,
		`{"title":"Both","html":"<p>","path":"` + notes + `"}`,
		`{"title":"Neither"}`,
		`{"title":"Not html","path":"` + notes + `"}`,
		`{"title":"Missing","path":"` + filepath.Join(dir, "gone.html") + `"}`,
		`{"title":"Folder","path":"` + dir + `"}`,
		`{"title":"Big","html":"` + strings.Repeat("x", maxPageBytes+1) + `"}`,
	} {
		if sc, failed := renderPage(t, dir, args); !failed || errorCode(sc) == "" {
			t.Errorf("%.60s: %v", args, sc)
		}
	}
	if _, failed := renderPage(t, "", `{"title":"No room","html":"<p>"}`); !failed {
		t.Error("a page was written with nowhere to keep it")
	}
	if _, failed := renderPage(t, dir, `{"title":"`+strings.Repeat("ồ", 200)+`","html":"<p>"}`); failed {
		t.Error("a 200-character title was refused")
	}
}
