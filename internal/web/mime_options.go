package web

import "strings"

type MIMEOption struct {
	Value string
	Label string
}

var mimeOptions = []MIMEOption{
	{Value: "image/jpeg", Label: "JPEG image"},
	{Value: "image/png", Label: "PNG image"},
	{Value: "image/gif", Label: "GIF image"},
	{Value: "image/webp", Label: "WebP image"},
	{Value: "image/avif", Label: "AVIF image"},
	{Value: "image/svg+xml", Label: "SVG image"},
	{Value: "video/mp4", Label: "MP4 video"},
	{Value: "video/webm", Label: "WebM video"},
}

var knownMIMEs = func() map[string]bool {
	m := make(map[string]bool, len(mimeOptions))
	for _, opt := range mimeOptions {
		m[strings.ToLower(strings.TrimSpace(opt.Value))] = true
	}
	return m
}()

func splitMIMEs(csv string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, part := range strings.Split(csv, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == "" || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	return out
}

func hasMIME(csv, mime string) bool {
	mime = strings.ToLower(strings.TrimSpace(mime))
	if mime == "" {
		return false
	}
	for _, part := range splitMIMEs(csv) {
		if part == mime {
			return true
		}
	}
	return false
}

func parseMIMESelections(values []string, other string) string {
	seen := map[string]bool{}
	out := []string{}
	add := func(v string) {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" || seen[v] || len(v) > 120 || !strings.Contains(v, "/") {
			return
		}
		seen[v] = true
		out = append(out, v)
	}
	for _, v := range values {
		add(v)
	}
	for _, v := range strings.FieldsFunc(other, func(r rune) bool {
		switch r {
		case ',', ';', '\n', '\r', '\t', ' ':
			return true
		default:
			return false
		}
	}) {
		add(v)
	}
	return strings.Join(out, ",")
}

func otherMIMEs(csv string) string {
	out := []string{}
	for _, v := range splitMIMEs(csv) {
		if !knownMIMEs[v] {
			out = append(out, v)
		}
	}
	return strings.Join(out, ", ")
}

func selectedMIMECount(csv string) int {
	return len(splitMIMEs(csv))
}
