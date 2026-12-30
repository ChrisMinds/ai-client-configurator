package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-client-configurator/internal/adapter"
	"ai-client-configurator/internal/jsonx"
)

// Client talks to one OpenAI-compatible gateway whose endpoint the user
// supplies at runtime. There is no built-in default endpoint.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func NewClient(baseURL string) (*Client, error) {
	endpoint, err := adapter.ParseEndpoint(baseURL)
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(endpoint.BaseV1)
	if err != nil {
		return nil, fmt.Errorf("Base URL 无效：%w", err)
	}
	allowedHost := parsed.Host
	return &Client{
		BaseURL: endpoint.BaseV1,
		HTTP: &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects")
				}
				next, err := url.Parse(req.URL.String())
				if err != nil {
					return errors.New("invalid redirect URL")
				}
				if !strings.EqualFold(next.Host, allowedHost) {
					return errors.New("cross-host redirect blocked")
				}
				return nil
			},
		},
	}, nil
}

// NormalizeKey trims the key, strips an accidental `Bearer ` prefix and adds
// the `sk-` prefix only for bare tokens. Keys that already carry a prefix or
// separator (sk-, ak-, gsk_, ...) are left untouched so non-sk gateways work.
func NormalizeKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	if strings.EqualFold(key, "bearer") {
		return ""
	}
	if len(key) > 7 && strings.EqualFold(key[:7], "bearer ") {
		key = strings.TrimSpace(key[7:])
	}
	if key == "" {
		return ""
	}
	if strings.HasPrefix(key, "sk-") || hasExplicitKeyPrefix(key) {
		return key
	}
	return "sk-" + key
}

func hasExplicitKeyPrefix(key string) bool {
	for i, r := range key {
		if r == '-' || r == '_' || r == '.' {
			return i > 0
		}
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			return false
		}
		if i >= 16 {
			return false
		}
	}
	return false
}

func MaskKey(key string) string {
	key = NormalizeKey(key)
	if len(key) < 16 {
		return "sk-****"
	}
	return key[:5] + "****" + key[len(key)-4:]
}

type Model struct {
	ID string `json:"id"`
}

type ListModelsResult struct {
	Models []string
}

type apiResponse struct {
	// Success is a pointer so standard OpenAI responses (which omit the field)
	// are not mistaken for a failed business envelope.
	Success *bool           `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func parseModelIDs(raw json.RawMessage) ([]string, error) {
	var models []Model
	if err := jsonx.Unmarshal(raw, &models); err == nil {
		out := make([]string, 0, len(models))
		for _, m := range models {
			if strings.TrimSpace(m.ID) != "" {
				out = append(out, m.ID)
			}
		}
		return out, nil
	}
	// Some gateways return plain string arrays; support that shape too.
	var ids []string
	if err := jsonx.Unmarshal(raw, &ids); err != nil {
		return nil, errors.New("模型列表数据格式不正确")
	}
	return ids, nil
}

// ListModels fetches the model IDs visible to this key. It accepts both the
// custom gateway envelope `{"success":true,"data":[...]}` and the standard
// OpenAI-compatible shape `{"object":"list","data":[{"id":...}]}` used by
// standard gateways.
func (c *Client) ListModels(ctx context.Context, apiKey string) (ListModelsResult, error) {
	body, err := c.get(ctx, "/models", apiKey)
	if err != nil {
		return ListModelsResult{}, err
	}
	var resp apiResponse
	if err := jsonx.Unmarshal(body, &resp); err != nil {
		return ListModelsResult{}, errors.New("模型列表响应格式不正确")
	}
	if resp.Success != nil && !*resp.Success {
		return ListModelsResult{}, businessError(resp.Message)
	}
	if len(resp.Data) == 0 {
		return ListModelsResult{}, errors.New("模型列表响应格式不正确")
	}
	models, err := parseModelIDs(resp.Data)
	if err != nil {
		return ListModelsResult{}, err
	}
	return ListModelsResult{Models: models}, nil
}

// ChatTest performs a very small non-streaming call intended for optional
// pre-write validation. It caps output and retries with max_completion_tokens
// when a newer reasoning model rejects the legacy max_tokens field.
func (c *Client) ChatTest(ctx context.Context, apiKey, model string) error {
	err := c.chatTest(ctx, apiKey, model, "max_tokens")
	var status *StatusError
	if errors.As(err, &status) && status.Code == http.StatusBadRequest {
		return c.chatTest(ctx, apiKey, model, "max_completion_tokens")
	}
	return err
}

func (c *Client) chatTest(ctx context.Context, apiKey, model, tokenField string) error {
	payload := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "user", "content": "只回复 OK"},
		},
		tokenField: 64,
		"stream":   false,
	}
	raw, err := jsonx.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = c.post(ctx, "/chat/completions", apiKey, raw)
	return err
}

func (c *Client) get(ctx context.Context, path, apiKey string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+NormalizeKey(apiKey))
	return c.do(req)
}

func (c *Client) post(ctx context.Context, path, apiKey string, payload []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, strings.NewReader(string(payload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+NormalizeKey(apiKey))
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

// StatusError carries the HTTP status returned by the gateway so callers can
// react to specific codes (e.g. retrying a rejected parameter shape).
type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("请求失败，HTTP %d", e.Code)
}

func (c *Client) do(req *http.Request) ([]byte, error) {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, errors.New("网络请求超时或已取消，请稍后重试")
		}
		return nil, fmt.Errorf("无法连接上游服务：%v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("读取响应失败")
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return body, nil
	case http.StatusUnauthorized:
		return nil, errors.New("API Key 无效或已失效")
	case http.StatusForbidden:
		return nil, errors.New("没有访问该模型或接口的权限")
	case http.StatusTooManyRequests:
		return nil, errors.New("请求过于频繁或余额不足")
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return nil, errors.New("上游服务暂时不可用")
	case http.StatusBadRequest:
		return nil, &StatusError{Code: resp.StatusCode, Message: "请求参数不被接受（HTTP 400）"}
	default:
		return nil, &StatusError{Code: resp.StatusCode}
	}
}

func businessError(message string) error {
	// Do not forward provider/upstream details to the UI. The desktop app only
	// needs a generic business failure signal.
	_ = message
	return errors.New("上游服务返回业务失败，请稍后重试")
}
