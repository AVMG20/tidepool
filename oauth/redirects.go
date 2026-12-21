package oauth

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// RedirectSettings are where OAuth sign-ins may send end users back to.
type RedirectSettings struct {
	RedirectURLs   []string `json:"redirect_urls"`
	AllowLocalhost bool     `json:"allow_localhost"`
}

// Redirects returns the project's redirect settings.
func Redirects(ctx context.Context, project *models.Project) (RedirectSettings, error) {
	s, err := model.Query[models.ProjectAuthSettings]().WhereEq("project_id", project.ID).First(ctx)
	if db.IsNotFound(err) {
		return RedirectSettings{RedirectURLs: []string{}}, nil
	}
	if err != nil {
		return RedirectSettings{}, err
	}
	urls := s.RedirectURLs.V
	if urls == nil {
		urls = []string{}
	}
	return RedirectSettings{RedirectURLs: urls, AllowLocalhost: s.AllowLocalhost}, nil
}

// SetRedirects replaces the project's redirect settings.
func SetRedirects(ctx context.Context, project *models.Project, in RedirectSettings) (RedirectSettings, error) {
	urls := []string{}
	for _, raw := range in.RedirectURLs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if err := checkRedirectEntry(raw); err != nil {
			return RedirectSettings{}, err
		}
		urls = append(urls, raw)
	}
	if len(urls) > 50 {
		return RedirectSettings{}, invalid("at most 50 redirect URLs")
	}
	_, _, err := model.UpdateOrCreate[models.ProjectAuthSettings](ctx,
		db.Values{"project_id": project.ID},
		db.Values{"redirect_urls": db.NewJSON(urls), "allow_localhost": in.AllowLocalhost},
	)
	if err != nil {
		return RedirectSettings{}, err
	}
	return RedirectSettings{RedirectURLs: urls, AllowLocalhost: in.AllowLocalhost}, nil
}

var schemePattern = regexp.MustCompile(`^[a-z][a-z0-9+.-]*$`)

var unsafeSchemes = map[string]bool{"javascript": true, "data": true, "vbscript": true, "file": true, "blob": true, "about": true}

func checkRedirectEntry(raw string) error {
	u, err := url.Parse(raw)
	bad := err != nil || len(raw) > 2048 || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(raw, "\\ \t\r\n*")
	if !bad {
		scheme := strings.ToLower(u.Scheme)
		switch {
		case scheme == "http" || scheme == "https":
			bad = u.Host == ""
		default:
			bad = !schemePattern.MatchString(scheme) || unsafeSchemes[scheme] || u.Opaque != ""
		}
	}
	if bad {
		return invalid(fmt.Sprintf("%q is not a valid redirect URL: use an absolute URL like https://app.example.com/auth/callback (or a mobile app scheme like myapp://callback) without a query or fragment", raw))
	}
	return nil
}

// allowed reports whether an end user may be sent back to raw. It matches
// an entry with the same scheme and host (and port) and a path at or below
// the entry's path; with AllowLocalhost, any http(s) URL on localhost too.
func (s RedirectSettings) allowed(raw string) bool {
	if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, "\\ \t\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	web := scheme == "http" || scheme == "https"
	if web && u.Host == "" {
		return false
	}
	if s.AllowLocalhost && web && isLoopback(u.Hostname()) {
		return true
	}
	for _, entry := range s.RedirectURLs {
		e, err := url.Parse(entry)
		if err != nil || !strings.EqualFold(e.Scheme, scheme) || !strings.EqualFold(e.Host, u.Host) {
			continue
		}
		base := strings.TrimSuffix(e.Path, "/")
		if base == "" || u.Path == e.Path || u.Path == base || strings.HasPrefix(u.Path, base+"/") {
			if !strings.Contains(u.Path, "/../") && !strings.HasSuffix(u.Path, "/..") {
				return true
			}
		}
	}
	return false
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
