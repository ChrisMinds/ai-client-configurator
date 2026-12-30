package adapter

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Endpoint is the OpenAI-compatible gateway the configurator writes into
// client configs. Claude Code expects the bare origin (it appends
// /v1/messages itself); the OpenAI-compatible clients expect the /v1 root.
type Endpoint struct {
	Origin string // scheme://host[/prefix], no /v1 suffix
	BaseV1 string // scheme://host[/prefix]/v1
	Host   string // host[:port], used as a fallback match hint
}

func (e Endpoint) Valid() bool {
	return e.BaseV1 != ""
}

// ParseEndpoint accepts either the /v1 gateway root or the bare origin and
// normalizes both to a single endpoint.
func ParseEndpoint(raw string) (Endpoint, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Endpoint{}, errors.New("Base URL 不能为空")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return Endpoint{}, errors.New("Base URL 无效：需要 http(s)://host[/path] 形式")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return Endpoint{}, errors.New("Base URL 不能包含查询参数或片段")
	}
	path := strings.TrimRight(parsed.Path, "/")
	if strings.EqualFold(path, "/v1") {
		path = ""
	} else if len(path) > 3 && strings.EqualFold(path[len(path)-3:], "/v1") {
		path = path[:len(path)-3]
	}
	origin := parsed.Scheme + "://" + parsed.Host + path
	return Endpoint{Origin: origin, BaseV1: origin + "/v1", Host: parsed.Host}, nil
}

// MatchesURL reports whether a URL in an existing client config points at this
// same endpoint, in either the bare-origin or /v1 form.
func (e Endpoint) MatchesURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if !e.Valid() || raw == "" {
		return false
	}
	if other, err := ParseEndpoint(raw); err == nil {
		return strings.EqualFold(other.Origin, e.Origin)
	}
	return strings.Contains(strings.ToLower(raw), strings.ToLower(e.Host))
}

// NormalizeModelKey canonicalizes a model identifier for duplicate detection:
// case-insensitive and ignoring whitespace, hyphens and underscores, so a
// manually added "GPT 6.3 Astra" matches the gateway ID "gpt-6.3-astra".
func NormalizeModelKey(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		switch r {
		case ' ', '\t', '\r', '\n', '-', '_':
			continue
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}

// SameModelIdentity reports whether two model identifiers refer to the same
// model once separators and letter case are normalized.
func SameModelIdentity(a, b string) bool {
	ka, kb := NormalizeModelKey(a), NormalizeModelKey(b)
	return ka != "" && ka == kb
}

// VersionMatch classifies a detected client version against the baseline
// version an adapter has been verified against.
type VersionMatch string

const (
	VersionVerified  VersionMatch = "verified"
	VersionDifferent VersionMatch = "different"
	VersionUnknown   VersionMatch = "unknown"
)

var versionCorePattern = regexp.MustCompile(`^[vV]?\s*(\d+(?:\.\d+)*)((?:-[0-9A-Za-z.\-]+)?)`)

// CompareClientVersion reports whether detected matches verified. Leading v,
// trailing zero segments and whitespace are ignored; pre-release suffixes are
// compared as-is. Missing values yield VersionUnknown.
func CompareClientVersion(detected, verified string) VersionMatch {
	detected = strings.TrimSpace(detected)
	verified = strings.TrimSpace(verified)
	if detected == "" || verified == "" {
		return VersionUnknown
	}
	if versionsEqual(detected, verified) {
		return VersionVerified
	}
	return VersionDifferent
}

// MatchClientVersion reports whether detected matches any version that has been
// verified for the client. Clients keep every adapted release in the list so
// older installations stay verified after a newer version is adapted.
func MatchClientVersion(detected string, verified []string) VersionMatch {
	detected = strings.TrimSpace(detected)
	if detected == "" {
		return VersionUnknown
	}
	hasVerified := false
	for _, item := range verified {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		hasVerified = true
		if versionsEqual(detected, item) {
			return VersionVerified
		}
	}
	if !hasVerified {
		return VersionUnknown
	}
	return VersionDifferent
}

func versionsEqual(a, b string) bool {
	if d, ok := normalizeVersionCore(a); ok {
		if v, ok := normalizeVersionCore(b); ok {
			return d == v
		}
	}
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func normalizeVersionCore(raw string) (string, bool) {
	m := versionCorePattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return "", false
	}
	parts := strings.Split(m[1], ".")
	for len(parts) > 1 && parts[len(parts)-1] == "0" {
		parts = parts[:len(parts)-1]
	}
	for i, part := range parts {
		if n, err := strconv.Atoi(part); err == nil {
			parts[i] = strconv.Itoa(n)
		}
	}
	return strings.Join(parts, ".") + strings.ToLower(m[2]), true
}

// InstallStatus is the shared install/config status vocabulary used by the
// client registry and every per-client config adapter.
type InstallStatus string

const (
	StatusNotInstalled     InstallStatus = "not_installed"
	StatusNoConfig         InstallStatus = "no_config"
	StatusConfigPending    InstallStatus = "config_pending"
	StatusConfigUnreadable InstallStatus = "config_unreadable"
	StatusNotSupportedHere InstallStatus = "not_supported_here"
)

// InspectResult reports the config status of one client's config file without
// extracting any credential field.
type InspectResult struct {
	Status InstallStatus
	Reason string
}

// Spec is the common payload each file adapter writes for one client. Every
// client formats the endpoint differently (some need /v1, some need the bare
// origin), so adapters pick the form they need from Endpoint.
type Spec struct {
	ModelID     string
	DisplayName string
	APIKey      string
	Endpoint    Endpoint
	// ClientVersion is the detected executable version, when available.
	ClientVersion string
	// MaxTokens optionally caps model output when the client supports it;
	// zero means leave the client's output limit unchanged.
	MaxTokens int
}

// winEnvVar matches Windows-style %VAR% references. os.ExpandEnv only handles
// $VAR / ${VAR}, while the client registry uses %VAR% forms.
var winEnvVar = regexp.MustCompile(`%([^%]+)%`)

// ExpandPath expands %VAR% environment references and returns an absolute path.
func ExpandPath(path string) string {
	if path == "" {
		return path
	}
	path = winEnvVar.ReplaceAllStringFunc(path, func(m string) string {
		if v, ok := os.LookupEnv(m[1 : len(m)-1]); ok && v != "" {
			return v
		}
		return m
	})
	if expanded, err := filepath.Abs(os.ExpandEnv(path)); err == nil {
		return expanded
	}
	if expanded, err := filepath.Abs(path); err == nil {
		return expanded
	}
	return path
}
