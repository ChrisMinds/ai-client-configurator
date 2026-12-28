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