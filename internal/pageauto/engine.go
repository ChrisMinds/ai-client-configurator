package pageauto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Options configures one page-automation run.
type Options struct {
	ClientID string
	Version  string
	ExePath  string
	BaseURL  string
	APIKey   string
	ModelID  string
	Timeout  time.Duration
}

// Result reports the custom model entry written through the page.
type Result struct {
	DisplayName string
	RecipeName  string
}

const settingsSelector = ".icube-settings-sidebar-content"

// Configure launches the client with a loopback CDP port, runs the recipe for
// the exact installed version, verifies the model row and closes the client.
func Configure(ctx context.Context, opts Options) (Result, error) {
	plan, ok := PlanFor(opts.ClientID, opts.Version)
	if !ok {
		versions := SupportedVersions(opts.ClientID)
		return Result{}, fmt.Errorf("当前版本 %s 未登记页面自动化配方（已支持：%s）", versionLabel(opts.Version), strings.Join(versions, "、"))
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 2 * time.Minute
	}
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	vars := map[string]string{
		"base_url": baseURL,
		"model_id": strings.TrimSpace(opts.ModelID),
		"api_key":  strings.TrimSpace(opts.APIKey),
	}
	displayName := renderTemplate(plan.DisplayNameTemplate, vars)
	vars["display_name"] = displayName

	port, err := freePort()
	if err != nil {
		return Result{}, fmt.Errorf("找不到可用的调试端口：%v", err)
	}
	cmd, done, err := launchClient(opts.ExePath, port)
	if err != nil {
		return Result{}, fmt.Errorf("启动客户端失败：%v", err)
	}
	defer stopClient(port, cmd, done)

	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	conn, err := connectSettings(ctx, port)
	if err != nil {
		return Result{}, err
	}
	defer conn.close()

	r := &runner{cdp: conn, vars: vars, steps: plan.Steps}
	if err := r.runSteps(ctx, plan.Flow, 0); err != nil {
		return Result{}, err
	}
	return Result{DisplayName: displayName, RecipeName: plan.RecipeName}, nil
}

func versionLabel(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "未知"
	}
	return "v" + strings.TrimPrefix(v, "v")
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func launchClient(exePath string, port int) (*exec.Cmd, <-chan error, error) {
	cmd := exec.Command(exePath,
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--remote-allow-origins=*",
	)
	if dir := filepath.Dir(exePath); dir != "" {
		cmd.Dir = dir
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return cmd, done, nil
}

func stopClient(port int, cmd *exec.Cmd, done <-chan error) {
	_ = browserClose(port)
	select {
	case <-done:
		return
	case <-time.After(5 * time.Second):
	}
	if cmd != nil && cmd.Process != nil {
		_ = exec.Command("taskkill", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F").Run()
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func pageTargets(port int) ([]cdpTarget, error) {
	targets, err := listTargets(port)
	if err != nil {
		return nil, err
	}
	var out []cdpTarget
	for _, t := range targets {
		if t.Type != "page" {
			continue
		}
		if strings.Contains(t.URL, "floatingButton") || t.WebSocketDebuggerURL == "" {
			continue
		}
		if !strings.Contains(t.URL, "workbench") && !strings.Contains(t.URL, "solo-lite") {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// connectSettings waits for the page target, opens the settings view with
// Ctrl+, when needed and returns a connection bound to the settings page.
func connectSettings(ctx context.Context, port int) (*cdpConn, error) {
	lastPress := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return nil, errors.New("等待客户端页面超时")
		default:
		}
		targets, err := pageTargets(port)
		if err == nil && len(targets) > 0 {
			for _, t := range targets {
				conn, err := dialCDP(t.WebSocketDebuggerURL)
				if err != nil {
					continue
				}
				ok, _ := conn.hasVisible(settingsSelector)
				if ok {
					return conn, nil
				}
				conn.close()
			}
			// The renderer may still be booting when the first target appears;
			// retry Ctrl+, periodically until the settings view opens.
			if time.Since(lastPress) >= 2*time.Second {
				for _, t := range targets {
					conn, err := dialCDP(t.WebSocketDebuggerURL)
					if err != nil {
						continue
					}
					_ = conn.pressCtrlComma()
					conn.close()
					break
				}
				lastPress = time.Now()
			}
		}
		time.Sleep(400 * time.Millisecond)
	}
}

type runner struct {
	cdp   *cdpConn
	vars  map[string]string
	steps map[string]Step
}

func (r *runner) runSteps(ctx context.Context, ids []string, depth int) error {
	if depth > 20 {
		return errors.New("配方步骤嵌套层级过深")
	}
	for _, id := range ids {
		select {
		case <-ctx.Done():
			return errors.New("页面自动化执行超时")
		default:
		}
		step, ok := r.steps[id]
		if !ok {
			return fmt.Errorf("配方缺少步骤 %q", id)
		}
		if err := r.execStep(ctx, id, step, depth); err != nil {
			return err
		}
		if step.DelayMS > 0 {
			time.Sleep(time.Duration(step.DelayMS) * time.Millisecond)
		}
	}
	return nil
}

func (r *runner) execStep(ctx context.Context, id string, step Step, depth int) error {
	switch step.Action {
	case "ensure-settings":
		return r.ensureSettings(ctx)
	case "branch":
		if step.Exists == nil {
			return fmt.Errorf("步骤 %s 缺少 exists 条件", id)
		}
		hit, err := r.existsVisible(step.Exists.Selector, renderTemplate(step.Exists.Text, r.vars), step.Exists.Exact)
		if err != nil {
			return fmt.Errorf("步骤 %s 检查条件失败：%v", id, err)
		}
		if hit {
			return r.runSteps(ctx, step.Then, depth+1)
		}
		return r.runSteps(ctx, step.Else, depth+1)
	case "click-text":
		return r.clickText(id, step)
	case "click":
		return r.clickSelector(id, step)
	case "click-in-row":
		return r.clickInRow(id, step)
	case "fill":
		return r.fill(id, step)
	case "wait":
		return r.waitStep(ctx, id, step)
	default:
		return fmt.Errorf("步骤 %s 使用了未知动作 %q", id, step.Action)
	}
}

func (r *runner) ensureSettings(ctx context.Context) error {
	ok, err := r.cdp.hasVisible(settingsSelector)
	if err != nil {
		return fmt.Errorf("检查设置页失败：%v", err)
	}
	if ok {
		return nil
	}
	if err := r.cdp.pressCtrlComma(); err != nil {
		return fmt.Errorf("打开设置页失败：%v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return errors.New("等待设置页超时")
		default:
		}
		if ok, _ := r.cdp.hasVisible(settingsSelector); ok {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("未能打开客户端设置页")
}

func (r *runner) existsVisible(selector, text string, exact bool) (bool, error) {
	if strings.TrimSpace(text) == "" {
		return r.cdp.hasVisible(selector)
	}
	expr := conditionJS(selector, text, exact)
	raw, err := r.cdp.evaluate(expr)
	if err != nil {
		return false, err
	}
	var ok bool
	if err := json.Unmarshal(raw, &ok); err != nil {
		return false, err
	}
	return ok, nil
}

func (r *runner) clickText(id string, step Step) error {
	selector := step.Selector
	if strings.TrimSpace(selector) == "" {
		return fmt.Errorf("步骤 %s 缺少 selector", id)
	}
	text := renderTemplate(step.Text, r.vars)
	notWithin := step.NotWithin
	expr := fmt.Sprintf(`(() => {
  const norm = s => (s || '').replace(/\s+/g, ' ').trim();
  const visible = el => { if (!el) return false; const rect = el.getBoundingClientRect(); return rect.width > 0 && rect.height > 0 && getComputedStyle(el).visibility !== 'hidden'; };
  const selector = %s, text = %s, exact = %t, notWithin = %s;
  const matches = Array.from(document.querySelectorAll(selector)).filter(el => {
    if (!visible(el)) return false;
    if (notWithin && el.closest(notWithin)) return false;
    const t = norm(el.innerText || el.textContent);
    return exact ? t === text : t.includes(text);
  });
  if (!matches.length) return { ok: false };
  const el = matches.find(m => m.children.length === 0) || matches[0];
  el.scrollIntoView({ block: 'center' });
  el.click();
  return { ok: true, count: matches.length };
})()`, jsString(selector), jsString(text), step.Exact, jsString(notWithin))
	ok, err := r.evalOK(expr)
	if err != nil {
		return fmt.Errorf("步骤 %s 点击「%s」失败：%v", id, text, err)
	}
	if !ok {
		return fmt.Errorf("步骤 %s 未找到可点击元素「%s」", id, text)
	}
	return nil
}

func (r *runner) clickSelector(id string, step Step) error {
	selector := step.Selector
	if strings.TrimSpace(selector) == "" {
		return fmt.Errorf("步骤 %s 缺少 selector", id)
	}
	expr := fmt.Sprintf(`(() => {
  const visible = el => { if (!el) return false; const rect = el.getBoundingClientRect(); return rect.width > 0 && rect.height > 0 && getComputedStyle(el).visibility !== 'hidden'; };
  const el = Array.from(document.querySelectorAll(%s)).find(visible);
  if (!el) return { ok: false, found: false };
  if (el.disabled) return { ok: false, found: true, disabled: true };
  el.scrollIntoView({ block: 'center' });
  el.click();
  return { ok: true, found: true };
})()`, jsString(selector))
	deadline := time.Now().Add(time.Duration(step.WaitEnabledMS) * time.Millisecond)
	for {
		raw, err := r.cdp.evaluate(expr)
		if err != nil {
			return fmt.Errorf("步骤 %s 点击元素失败：%v", id, err)
		}
		var res struct {
			OK       bool `json:"ok"`
			Found    bool `json:"found"`
			Disabled bool `json:"disabled"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return fmt.Errorf("步骤 %s 点击结果无法解析：%v", id, err)
		}
		if res.OK {
			return nil
		}
		if !res.Found {
			return fmt.Errorf("步骤 %s 未找到可点击元素（%s）", id, selector)
		}
		if res.Disabled && step.WaitEnabledMS > 0 && time.Now().Before(deadline) {
			time.Sleep(150 * time.Millisecond)
			continue
		}
		if res.Disabled {
			return fmt.Errorf("步骤 %s 目标按钮暂不可用（%s）", id, selector)
		}
		return fmt.Errorf("步骤 %s 点击元素失败（%s）", id, selector)
	}
}

func (r *runner) clickInRow(id string, step Step) error {
	text := renderTemplate(step.Text, r.vars)
	expr := fmt.Sprintf(`(() => {
  const norm = s => (s || '').replace(/\s+/g, ' ').trim();
  const visible = el => { if (!el) return false; const rect = el.getBoundingClientRect(); return rect.width > 0 && rect.height > 0 && getComputedStyle(el).visibility !== 'hidden'; };
  const textEl = Array.from(document.querySelectorAll(%s)).find(el => visible(el) && norm(el.innerText || el.textContent) === %s);
  if (!textEl) return { ok: false, reason: 'text' };
  const row = textEl.closest(%s);
  if (!row) return { ok: false, reason: 'row' };
  const target = row.querySelector(%s);
  if (!target) return { ok: false, reason: 'target' };
  target.scrollIntoView({ block: 'center' });
  target.click();
  return { ok: true };
})()`, jsString(step.TextSelector), jsString(text), jsString(step.RowSelector), jsString(step.TargetSelector))
	ok, err := r.evalOK(expr)
	if err != nil {
		return fmt.Errorf("步骤 %s 操作模型行失败：%v", id, err)
	}
	if !ok {
		return fmt.Errorf("步骤 %s 未找到模型行「%s」上的操作按钮", id, text)
	}
	return nil
}

func (r *runner) fill(id string, step Step) error {
	value := renderTemplate(step.Value, r.vars)
	expr := fmt.Sprintf(`(() => {
  const visible = el => { if (!el) return false; const rect = el.getBoundingClientRect(); return rect.width > 0 && rect.height > 0 && getComputedStyle(el).visibility !== 'hidden'; };
  const el = Array.from(document.querySelectorAll(%s)).find(visible);
  if (!el) return { ok: false };
  const proto = el.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
  const setter = Object.getOwnPropertyDescriptor(proto, 'value')?.set;
  if (setter) setter.call(el, %s); else el.value = %s;
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
  return { ok: true };
})()`, jsString(step.Selector), jsString(value), jsString(value))
	ok, err := r.evalOK(expr)
	if err != nil {
		return fmt.Errorf("步骤 %s 填写输入框失败：%v", id, err)
	}
	if !ok {
		return fmt.Errorf("步骤 %s 未找到输入框（%s）", id, step.Selector)
	}
	return nil
}

func (r *runner) waitStep(ctx context.Context, id string, step Step) error {
	timeout := step.TimeoutMS
	if timeout <= 0 {
		timeout = 10000
	}
	text := renderTemplate(step.Text, r.vars)
	deadline := time.Now().Add(time.Duration(timeout) * time.Millisecond)
	for {
		var ok bool
		var err error
		switch step.Until {
		case "exists":
			ok, err = r.cdp.hasVisible(step.Selector)
		case "gone":
			ok, err = r.cdp.isGone(step.Selector)
		case "text":
			expr := conditionJS(step.Selector, text, step.Exact)
			raw, evalErr := r.cdp.evaluate(expr)
			if evalErr != nil {
				err = evalErr
			} else if unmarshalErr := json.Unmarshal(raw, &ok); unmarshalErr != nil {
				err = unmarshalErr
			}
		default:
			return fmt.Errorf("步骤 %s 使用了未知等待条件 %q", id, step.Until)
		}
		if err == nil && ok {
			return nil
		}
		if time.Now().After(deadline) {
			detail := ""
			if step.Until == "gone" {
				if visibleText, _ := r.cdp.textOf(step.Selector, 240); visibleText != "" {
					detail = "：" + redactSecrets(visibleText)
				}
			}
			if err != nil {
				return fmt.Errorf("步骤 %s 等待超时：%v", id, err)
			}
			return fmt.Errorf("步骤 %s 等待超时（%s %s）%s", id, step.Until, step.Selector, detail)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("步骤 %s 等待被取消", id)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (r *runner) evalOK(expr string) (bool, error) {
	raw, err := r.cdp.evaluate(expr)
	if err != nil {
		return false, err
	}
	var res struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return false, err
	}
	return res.OK, nil
}

func conditionJS(selector, text string, exact bool) string {
	return fmt.Sprintf(`(() => {
  const norm = s => (s || '').replace(/\s+/g, ' ').trim();
  const visible = el => { if (!el) return false; const rect = el.getBoundingClientRect(); return rect.width > 0 && rect.height > 0 && getComputedStyle(el).visibility !== 'hidden'; };
  const selector = %s, text = %s, exact = %t;
  return Array.from(document.querySelectorAll(selector)).some(el => {
    if (!visible(el)) return false;
    const t = norm(el.innerText || el.textContent);
    return exact ? t === text : t.includes(text);
  });
})()`, jsString(selector), jsString(text), exact)
}

func (c *cdpConn) hasVisible(selector string) (bool, error) {
	expr := fmt.Sprintf(`(() => {
  const visible = el => { if (!el) return false; const rect = el.getBoundingClientRect(); return rect.width > 0 && rect.height > 0 && getComputedStyle(el).visibility !== 'hidden'; };
  return Array.from(document.querySelectorAll(%s)).some(visible);
})()`, jsString(selector))
	raw, err := c.evaluate(expr)
	if err != nil {
		return false, err
	}
	var ok bool
	if err := json.Unmarshal(raw, &ok); err != nil {
		return false, err
	}
	return ok, nil
}

func (c *cdpConn) isGone(selector string) (bool, error) {
	expr := fmt.Sprintf(`!document.querySelector(%s)`, jsString(selector))
	raw, err := c.evaluate(expr)
	if err != nil {
		return false, err
	}
	var ok bool
	if err := json.Unmarshal(raw, &ok); err != nil {
		return false, err
	}
	return ok, nil
}

func (c *cdpConn) textOf(selector string, limit int) (string, error) {
	expr := fmt.Sprintf(`(() => {
  const el = document.querySelector(%s);
  if (!el) return '';
  return (el.innerText || el.textContent || '').replace(/\s+/g, ' ').trim().slice(0, %d);
})()`, jsString(selector), limit)
	raw, err := c.evaluate(expr)
	if err != nil {
		return "", err
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return "", err
	}
	return text, nil
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func renderTemplate(text string, vars map[string]string) string {
	for k, v := range vars {
		text = strings.ReplaceAll(text, "{"+k+"}", v)
	}
	return text
}

var secretTokenPattern = regexp.MustCompile(`(?i)(?:sk|ak|key|token)[-_][A-Za-z0-9][A-Za-z0-9_-]{5,}`)

// redactSecrets removes key-looking tokens from page text before it is placed
// into an error message, keeping credentials out of logs and UI results.
func redactSecrets(text string) string {
	return secretTokenPattern.ReplaceAllStringFunc(text, func(match string) string {
		if idx := strings.IndexAny(match, "-_"); idx > 0 {
			return match[:idx] + "-****"
		}
		return "sk-****"
	})
}
