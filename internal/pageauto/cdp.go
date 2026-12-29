package pageauto

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type cdpTarget struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func cdpHTTP(port int, path string) ([]byte, error) {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CDP HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func listTargets(port int) ([]cdpTarget, error) {
	data, err := cdpHTTP(port, "/json/list")
	if err != nil {
		return nil, err
	}
	var targets []cdpTarget
	if err := json.Unmarshal(data, &targets); err != nil {
		return nil, err
	}
	return targets, nil
}

type cdpConn struct {
	conn *websocket.Conn
	mu   sync.Mutex
	seq  int64
}

func dialCDP(wsURL string) (*cdpConn, error) {
	if _, err := url.Parse(wsURL); err != nil {
		return nil, err
	}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		return nil, err
	}
	return &cdpConn{conn: conn}, nil
}

func (c *cdpConn) close() {
	_ = c.conn.Close()
}

type cdpResponse struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *cdpConn) call(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	id := c.seq
	payload := map[string]any{"id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		_ = c.conn.SetReadDeadline(deadline)
		_, msg, err := c.conn.ReadMessage()
		if err != nil {
			return nil, err
		}
		var resp cdpResponse
		if err := json.Unmarshal(msg, &resp); err != nil {
			continue
		}
		if resp.ID != id {
			continue
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("CDP %s 失败：%s", method, resp.Error.Message)
		}
		return resp.Result, nil
	}
}

// evaluate runs a JavaScript expression in the page and returns its value as
// JSON. Errors never include the expression itself so secrets stay out of logs.
func (c *cdpConn) evaluate(expr string) (json.RawMessage, error) {
	result, err := c.call("Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return nil, err
	}
	var eval struct {
		Result struct {
			Type        string          `json:"type"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(result, &eval); err != nil {
		return nil, err
	}
	if eval.ExceptionDetails != nil {
		text := strings.TrimSpace(eval.ExceptionDetails.Text)
		if eval.ExceptionDetails.Exception != nil {
			text = strings.TrimSpace(eval.ExceptionDetails.Exception.Description)
		}
		if text == "" {
			text = "页面脚本异常"
		}
		return nil, errors.New(text)
	}
	return eval.Result.Value, nil
}

func (c *cdpConn) pressCtrlComma() error {
	base := map[string]any{
		"modifiers":             2,
		"key":                   ",",
		"code":                  "Comma",
		"windowsVirtualKeyCode": 188,
		"nativeVirtualKeyCode":  188,
	}
	raw := map[string]any{"type": "rawKeyDown"}
	down := map[string]any{"type": "keyDown", "text": ","}
	up := map[string]any{"type": "keyUp"}
	for k, v := range base {
		raw[k] = v
		down[k] = v
		up[k] = v
	}
	for _, params := range []map[string]any{raw, down, up} {
		if _, err := c.call("Input.dispatchKeyEvent", params); err != nil {
			return err
		}
	}
	return nil
}

func browserClose(port int) error {
	data, err := cdpHTTP(port, "/json/version")
	if err != nil {
		return err
	}
	var info struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(data, &info); err != nil || info.WebSocketDebuggerURL == "" {
		return errors.New("浏览器调试端点不可用")
	}
	conn, err := dialCDP(info.WebSocketDebuggerURL)
	if err != nil {
		return err
	}
	defer conn.close()
	_, err = conn.call("Browser.close", nil)
	return err
}
