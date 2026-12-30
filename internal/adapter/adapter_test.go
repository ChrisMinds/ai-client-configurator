package adapter

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseEndpointNormalizesForms(t *testing.T) {
	cases := []struct {
		in     string
		origin string
		base   string
	}{
		{"https://gw.example.com", "https://gw.example.com", "https://gw.example.com/v1"},
		{"https://gw.example.com/", "https://gw.example.com", "https://gw.example.com/v1"},
		{"https://gw.example.com/v1", "https://gw.example.com", "https://gw.example.com/v1"},
		{"https://gw.example.com/v1/", "https://gw.example.com", "https://gw.example.com/v1"},
		{"https://gw.example.com/openai/v1", "https://gw.example.com/openai", "https://gw.example.com/openai/v1"},
		{"http://127.0.0.1:8080", "http://127.0.0.1:8080", "http://127.0.0.1:8080/v1"},
	}
	for _, c := range cases {
		ep, err := ParseEndpoint(c.in)
		require.NoError(t, err, c.in)
		require.Equal(t, c.origin, ep.Origin, c.in)
		require.Equal(t, c.base, ep.BaseV1, c.in)
	}
}

func TestParseEndpointRejectsBadInput(t *testing.T) {
	for _, in := range []string{"", "   ", "gw.example.com", "ftp://gw.example.com", "https:///v1", "https://gw.example.com/v1?x=1"} {
		_, err := ParseEndpoint(in)
		require.Error(t, err, in)
	}
}

func TestEndpointMatchesURL(t *testing.T) {
	ep, err := ParseEndpoint("https://gw.example.com/openai/v1")
	require.NoError(t, err)

	require.True(t, ep.MatchesURL("https://gw.example.com/openai/v1"))
	require.True(t, ep.MatchesURL("https://gw.example.com/openai"))
	require.True(t, ep.MatchesURL("https://GW.example.com/openai/v1/"))

	require.False(t, ep.MatchesURL("https://gw.example.com/v1"))
	require.False(t, ep.MatchesURL("https://gw.example.com/other/v1"))
	require.False(t, ep.MatchesURL(""))
	require.False(t, Endpoint{}.MatchesURL("https://gw.example.com/v1"))
}
func TestCompareClientVersion(t *testing.T) {
	cases := []struct {
		detected string
		verified string
		want     VersionMatch
	}{
		{"5.12.1.0", "5.12.1", VersionVerified},
		{"v0.6.8", "0.6.8", VersionVerified},
		{"0.180.0", "0.180.0", VersionVerified},
		{"0.180.0", "0.95.0", VersionDifferent},
		{"0.95.0-alpha.6", "0.95.0", VersionDifferent},
		{"2.1.358", "2.1.358", VersionVerified},
		{"2.1.359", "2.1.358", VersionDifferent},
		{"", "1.0.0", VersionUnknown},
		{"1.0.0", "", VersionUnknown},
	}
	for _, c := range cases {
		require.Equal(t, c.want, CompareClientVersion(c.detected, c.verified), "%q vs %q", c.detected, c.verified)
	}
}

func TestMatchClientVersionMatchesAnyVerifiedRelease(t *testing.T) {
	verified := []string{"5.11.3", "5.12.1", "5.13.2"}
	require.Equal(t, VersionVerified, MatchClientVersion("5.12.1", verified))
	require.Equal(t, VersionVerified, MatchClientVersion("v5.12.1.0", verified))
	require.Equal(t, VersionVerified, MatchClientVersion("5.13.2", verified))
	require.Equal(t, VersionDifferent, MatchClientVersion("5.12.10", verified))
	require.Equal(t, VersionUnknown, MatchClientVersion("", verified))
	require.Equal(t, VersionUnknown, MatchClientVersion("5.13.2", nil))
}

func TestNormalizeAndCompareModelIdentity(t *testing.T) {
	require.Equal(t, "gpt6.3astra", NormalizeModelKey(" GPT 6.3 Astra "))
	require.True(t, SameModelIdentity("GPT 6.3 Astra", "gpt-6.3-astra"))
	require.True(t, SameModelIdentity("gpt_6.3_astra", "gpt-6.3-astra"))
	require.False(t, SameModelIdentity("", ""))
	require.False(t, SameModelIdentity("gpt-6.3-astra", "gpt-6.3-astra-2"))
}
