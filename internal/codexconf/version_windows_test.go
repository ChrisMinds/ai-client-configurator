package codexconf

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseVersion(t *testing.T) {
	require.Equal(t, "0.180.0", ParseVersion("codex-cli 0.180.0\n"))
	require.Equal(t, "0.94.0-alpha.1", ParseVersion("codex-cli 0.94.0-alpha.1"))
	require.Equal(t, "", ParseVersion("not a version"))
}

func TestWireAPIForVersion(t *testing.T) {
	cases := map[string]string{
		"":                  WireAPIResponses,
		"codex-cli 0.180.0": WireAPIResponses,
		"0.95.0":            WireAPIResponses,
		"0.95.0-alpha.6":    WireAPIResponses,
		"0.96.0":            WireAPIResponses,
		"1.0.0":             WireAPIResponses,
		"0.94.0":            WireAPIChat,
		"codex-cli 0.94.0":  WireAPIChat,
		"0.93.0":            WireAPIChat,
		"0.80.0":            WireAPIChat,
		"0.95.0-alpha.5":    WireAPIChat,
	}
	for version, want := range cases {
		require.Equal(t, want, WireAPIForVersion(version), "version=%q", version)
	}
}

func TestProbeVersionRunsBatchShimWithSpaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir with spaces")
	require.NoError(t, os.MkdirAll(dir, 0700))
	shim := filepath.Join(dir, "codex.cmd")
	require.NoError(t, os.WriteFile(shim, []byte("@echo off\r\necho codex-cli 0.94.0\r\n"), 0600))

	require.Equal(t, "0.94.0", ProbeVersion(shim))
}
