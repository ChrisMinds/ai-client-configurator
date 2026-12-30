package upstream

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeKey(t *testing.T) {
	require.Equal(t, "sk-abc", NormalizeKey("abc"))
	require.Equal(t, "sk-abc", NormalizeKey("sk-abc"))
	require.Equal(t, "", NormalizeKey("   "))
}

func TestNewClientRejectsEmptyOrInvalidBaseURL(t *testing.T) {
	_, err := NewClient("")
	require.Error(t, err)
	_, err = NewClient("not a url")
	require.Error(t, err)
	_, err = NewClient("ftp://example.com")
	require.Error(t, err)
}

func TestNewClientNormalizesBaseURL(t *testing.T) {
	client, err := NewClient("https://gateway.example.com")
	require.NoError(t, err)
	require.Equal(t, "https://gateway.example.com/v1", client.BaseURL)

	client, err = NewClient("https://gateway.example.com/v1/")
	require.NoError(t, err)
	require.Equal(t, "https://gateway.example.com/v1", client.BaseURL)
}

func TestListModelsSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/models", r.URL.Path)
		require.Equal(t, "Bearer sk-test", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"success":true,"object":"list","data":[{"id":"gpt-test"}]}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL)
	require.NoError(t, err)
	result, err := client.ListModels(context.Background(), "test")
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-test"}, result.Models)
}

func TestListModelsBusinessFailureIsSanitized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success":false,"message":"内部模型名泄漏，raw-body-secret"}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL)
	require.NoError(t, err)
	_, err = client.ListModels(context.Background(), "test")
	require.Error(t, err)
	require.Contains(t, err.Error(), "上游服务返回")
	require.NotContains(t, err.Error(), "raw-body-secret")
}

func TestListModelsUnauthorizedIsSanitized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":{"message":"token raw secret"}}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL)
	require.NoError(t, err)
	_, err = client.ListModels(context.Background(), "test")
	require.Error(t, err)
	require.Contains(t, err.Error(), "API Key 无效")
	require.NotContains(t, err.Error(), "raw secret")
}
func TestListModelsStandardOpenAIResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/models", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"object":"list","data":[{"id":"gpt-4o","object":"model"},{"id":"deepseek-v3","object":"model"}]}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL + "/v1")
	require.NoError(t, err)
	result, err := client.ListModels(context.Background(), "sk-test")
	require.NoError(t, err)
	require.Equal(t, []string{"gpt-4o", "deepseek-v3"}, result.Models)
}

func TestListModelsPlainStringArray(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":["model-a","model-b"]}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL)
	require.NoError(t, err)
	result, err := client.ListModels(context.Background(), "test")
	require.NoError(t, err)
	require.Equal(t, []string{"model-a", "model-b"}, result.Models)
}

func TestListModelsRejectsMalformedPayload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"object":"list"}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL)
	require.NoError(t, err)
	_, err = client.ListModels(context.Background(), "test")
	require.Error(t, err)
}

func TestNormalizeKeyPreservesExplicitPrefixes(t *testing.T) {
	require.Equal(t, "sk-abc", NormalizeKey("abc"))
	require.Equal(t, "sk-abc", NormalizeKey("sk-abc"))
	require.Equal(t, "ak-abc-123", NormalizeKey("ak-abc-123"))
	require.Equal(t, "gsk_abcdef", NormalizeKey("gsk_abcdef"))
	require.Equal(t, "sk-xyz", NormalizeKey("Bearer sk-xyz"))
	require.Equal(t, "", NormalizeKey("   "))
	require.Equal(t, "", NormalizeKey("Bearer "))
}

func TestMaskKeyHidesShortKeys(t *testing.T) {
	require.Equal(t, "sk-****", MaskKey("abc"))
	require.Equal(t, "sk-****", MaskKey("sk-12345678"))
	require.Equal(t, "sk-ab****wxyz", MaskKey("sk-abcdefghijklwxyz"))
}

func TestChatTestRetriesWithMaxCompletionTokens(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		bodies = append(bodies, body)
		if strings.Contains(body, `"max_tokens"`) {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"max_tokens not supported"}}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL)
	require.NoError(t, err)
	require.NoError(t, client.ChatTest(context.Background(), "sk-test", "reasoning-model"))
	require.Len(t, bodies, 2)
	require.Contains(t, bodies[0], `"max_tokens"`)
	require.Contains(t, bodies[1], `"max_completion_tokens"`)
}
