package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"pocketd/internal/orch"
)

const (
	maxPageBytes = 512 << 10
	maxPageTitle = 200
)

// htmlRender keeps a page for the desktop's chat, written under c.Pages named by its content, or an HTML file already on disk.
func htmlRender(_ context.Context, c *Call) (any, error) {
	var p struct {
		HTML  string `json:"html"`
		Path  string `json:"path"`
		Title string `json:"title"`
	}
	if err := c.args(&p); err != nil {
		return nil, err
	}
	p.Title = strings.TrimSpace(p.Title)
	switch {
	case p.Title == "" || utf8.RuneCountInString(p.Title) > maxPageTitle:
		return nil, fail(orch.CodeInvalid, "Give the page a title of 1 to 200 characters")
	case (p.HTML == "") == (p.Path == ""):
		return nil, fail(orch.CodeInvalid, "Give either html or path")
	case len(p.HTML) > maxPageBytes:
		return nil, fail(orch.CodeInvalid, "The page is over 512 KB")
	}
	path, err := c.page(p.HTML, p.Path)
	if err != nil {
		return nil, err
	}
	return map[string]string{"path": path, "title": p.Title}, nil
}

func (c *Call) page(html, path string) (string, error) {
	if path != "" {
		if !filepath.IsAbs(path) {
			path = filepath.Join(c.Caller.Cwd, path)
		}
		ext := strings.ToLower(filepath.Ext(path))
		if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() || (ext != ".html" && ext != ".htm") {
			return "", fail(orch.CodeInvalid, "path must name an existing .html file")
		}
		return path, nil
	}
	if c.Pages == "" {
		return "", fail(orch.CodeUnavailable, "Pages can't be kept here")
	}
	sum := sha256.Sum256([]byte(html))
	path = filepath.Join(c.Pages, hex.EncodeToString(sum[:8])+".html")
	if err := os.MkdirAll(c.Pages, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(html), 0o644); err != nil {
		return "", err
	}
	return path, nil
}
