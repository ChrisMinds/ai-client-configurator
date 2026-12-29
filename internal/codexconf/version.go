package codexconf

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	WireAPIResponses = "responses"
	WireAPIChat      = "chat"
)

var versionPattern = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.\-]+))?(?:\+[0-9A-Za-z.\-]+)?\b`)

// ParseVersion extracts the first semantic version from `codex --version`
// output such as "codex-cli 0.180.0".
func ParseVersion(output string) string {
	match := versionPattern.FindString(output)
	if match == "" {
		return ""
	}
	return match
}

// WireAPIForVersion picks the provider wire protocol Codex CLI accepts.
// Codex 0.95.0 and newer removed chat/completions support (PR #10157 merged
// 2026-02-03); 0.94.0 and older still expect wire_api = "chat". Unknown
// versions default to the current responses protocol.
func WireAPIForVersion(version string) string {
	m := versionPattern.FindStringSubmatch(version)
	if m == nil {
		return WireAPIResponses
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	patch, _ := strconv.Atoi(m[3])
	pre := m[4]

	if major > 0 || minor > 95 || (minor == 95 && patch > 0) {
		return WireAPIResponses
	}
	if minor < 95 {
		return WireAPIChat
	}
	// 0.95.0: removal landed in 0.95.0-alpha.6; stable 0.95.0 and later
	// pre-releases require responses.
	if pre == "" {
		return WireAPIResponses
	}
	if strings.HasPrefix(pre, "alpha.") {
		n, err := strconv.Atoi(strings.TrimPrefix(pre, "alpha."))
		if err == nil && n < 6 {
			return WireAPIChat
		}
	}
	return WireAPIResponses
}
