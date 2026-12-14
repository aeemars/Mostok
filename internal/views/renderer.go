// Package views renders embedded html/template pages for Stock Sentinel.
package views

import (
	"bytes"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aeemars/stock-sentinel/web"
)

// Renderer parses embedded templates per page (layout + page) and renders HTML responses.
type Renderer struct {
	pages map[string]*template.Template
}

// NewRenderer loads base.html combined with each page template from web.Assets.
func NewRenderer() (*Renderer, error) {
	funcs := template.FuncMap{
		"splitFirstLine": func(s string) string {
			line, _, _ := strings.Cut(s, "\n")
			return line
		},
		"derefFloat": func(p *float64) float64 {
			if p == nil {
				return 0
			}
			return *p
		},
		"hasFloat": func(p *float64) bool {
			return p != nil
		},
		"derefStr": func(p *string) string {
			if p == nil {
				return ""
			}
			return *p
		},
	}

	entries, err := fs.ReadDir(web.Assets, "templates")
	if err != nil {
		return nil, err
	}

	pages := make(map[string]*template.Template)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == "base.html" || !strings.HasSuffix(name, ".html") {
			continue
		}
		t, err := template.New("base.html").Funcs(funcs).ParseFS(web.Assets, "templates/base.html", "templates/"+name)
		if err != nil {
			return nil, err
		}
		pages[name] = t
	}

	return &Renderer{pages: pages}, nil
}

// Render executes the named template into a buffer and writes the HTML response.
func (r *Renderer) Render(w http.ResponseWriter, _ *http.Request, name string, data map[string]any) {
	t, ok := r.pages[name]
	if !ok {
		http.Error(w, "Template not found: "+name, http.StatusInternalServerError)
		return
	}

	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "base.html", data); err != nil {
		slog.Error("template render failed", "template", name, "err", err)
		http.Error(w, "Template render error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = buf.WriteTo(w)
}
