package web

import (
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"
)

//go:embed templates/*.tmpl static/*
var Assets embed.FS

type Renderer struct {
	templates *template.Template
}

func NewRenderer() (*Renderer, error) {
	funcs := template.FuncMap{
		"t":                    t,
		"langTag":              normalizeLang,
		"countryLabel":         countryLabel,
		"hasCode":              hasCode,
		"otherCodes":           otherCodes,
		"selectedCountryCount": selectedCountryCount,
		"hasMIME":              hasMIME,
		"otherMIMEs":           otherMIMEs,
		"selectedMIMECount":    selectedMIMECount,
		"geoPolicyLabel":       geoPolicyLabel,
		"geoSummary":           geoSummary,
		"sensitiveSummary":     sensitiveSummary,
		"sensitiveReasonLabel": sensitiveReasonLabel,
		"consentMessage":       consentMessage,
		"divf": func(n int64, d int64) int64 {
			if d == 0 {
				return 0
			}
			return n / d
		},
		"safeHTML":   func(s string) template.HTML { return template.HTML(s) },
		"fmtBytes":   formatBytes,
		"maskToken":  maskToken,
		"maskSecret": maskToken,
		"joinCSV": func(s string) string {
			parts := []string{}
			for _, p := range strings.Split(s, ",") {
				p = strings.TrimSpace(p)
				if p != "" {
					parts = append(parts, p)
				}
			}
			return strings.Join(parts, ", ")
		},
		"fmtTime": func(v any) string {
			switch t := v.(type) {
			case time.Time:
				if t.IsZero() {
					return "-"
				}
				return t.Local().Format("2006-01-02 15:04")
			case *time.Time:
				if t == nil || t.IsZero() {
					return "-"
				}
				return t.Local().Format("2006-01-02 15:04")
			default:
				return "-"
			}
		},
		"yesNo": func(v bool) string {
			if v {
				return "是"
			}
			return "否"
		},
	}
	t, err := template.New("base").Funcs(funcs).ParseFS(Assets, "templates/*.tmpl")
	if err != nil {
		return nil, err
	}
	return &Renderer{templates: t}, nil
}

func (r *Renderer) HTML(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := r.templates.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, "template render error: "+err.Error(), http.StatusInternalServerError)
	}
}

func formatBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	v := float64(n)
	for _, u := range units {
		v /= 1024
		if v < 1024 {
			return fmt.Sprintf("%.1f %s", v, u)
		}
	}
	return fmt.Sprintf("%.1f PB", v/1024)
}

func maskToken(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if len(v) <= 8 {
		return "********"
	}
	return v[:4] + strings.Repeat("*", len(v)-8) + v[len(v)-4:]
}
