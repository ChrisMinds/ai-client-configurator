package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	maxExeSize      = 200 << 20
	maxChecksumSize = 256 << 10
)

// Asset is a release attachment returned by the Gitee API.
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type release struct {
	TagName string  `json:"tag_name"`
	Name    string  `json:"name"`
	Body    string  `json:"body"`
	HTMLURL string  `json:"html_url"`
	Assets  []Asset `json:"assets"`
}

// Info describes the update check result shown in the UI.
type Info struct {
	Current       string `json:"current"`
	Latest        string `json:"latest"`
	HasUpdate     bool   `json:"has_update"`
	Notes         string `json:"notes,omitempty"`
	ReleaseURL    string `json:"release_url,omitempty"`
	ExeName       string `json:"exe_name,omitempty"`
	CanAutoUpdate bool   `json:"can_auto_update"`
	ExeURL        string `json:"-"`
	ChecksumURL   string `json:"-"`
}

// Version is a numeric V-prefixed version such as V0.9 or V1.2.3.
type Version struct {
	Raw   string
	Parts [4]int
}

// ParseVersion accepts V0.9, v0.9, 0.9 or up to four dot-separated numbers.
func ParseVersion(raw string) (Version, error) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(strings.TrimPrefix(trimmed, "V"), "v")
	if trimmed == "" {
		return Version{}, fmt.Errorf("无效版本号 %q", raw)
	}
	segs := strings.Split(trimmed, ".")
	if len(segs) > 4 {
		return Version{}, fmt.Errorf("无效版本号 %q", raw)
	}
	var parts [4]int
	for i, seg := range segs {
		if seg == "" {
			return Version{}, fmt.Errorf("无效版本号 %q", raw)
		}
		n, err := strconv.Atoi(seg)
		if err != nil || n < 0 {
			return Version{}, fmt.Errorf("无效版本号 %q", raw)
		}
		parts[i] = n
	}
	return Version{Raw: raw, Parts: parts}, nil
}

// CompareVersions returns -1, 0 or 1.
func CompareVersions(a, b Version) int {
	for i := range a.Parts {
		if a.Parts[i] < b.Parts[i] {
			return -1
		}
		if a.Parts[i] > b.Parts[i] {
			return 1
		}
	}
	return 0
}

// DisplayVersion normalizes a version string to the V-prefixed form.
func DisplayVersion(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "V") || strings.HasPrefix(trimmed, "v") {
		return "V" + trimmed[1:]
	}
	return "V" + trimmed
}

// Client talks to the Gitee releases API.
type Client struct {
	BaseURL      string
	Repo         string
	HTTP         *http.Client
	DownloadHTTP *http.Client
}

// NewClient returns a client for the configured public Gitee repository.
func NewClient() *Client {
	return &Client{
		BaseURL: GiteeBase,
		Repo:    RepoPath,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
		DownloadHTTP: &http.Client{
			Timeout: 10 * time.Minute,
		},
	}
}

func (c *Client) baseURL() string {
	if strings.TrimSpace(c.BaseURL) != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return GiteeBase
}

func (c *Client) isPlaceholderRepo() bool {
	repo := strings.TrimSpace(c.Repo)
	return repo == "" || strings.Contains(repo, "your-gitee-owner")
}

var (
	errGiteeRateLimited     = errors.New("Gitee 拒绝访问或已限流，请稍后重试")
	errGiteeTooManyRequests = errors.New("Gitee 请求过于频繁，请稍后重试")
)

// webRelease is the JSON payload served by a Gitee release tag page when
// Accept: application/json is requested.
type webRelease struct {
	Release struct {
		Tag struct {
			Name string `json:"name"`
		} `json:"tag"`
		Release struct {
			Title        string `json:"title"`
			Description  string `json:"description"`
			IsPrerelease bool   `json:"is_prerelease"`
			AttachFiles  []struct {
				Name           string `json:"name"`
				DownloadURL    string `json:"download_url"`
				CliDownloadURL string `json:"cli_download_url"`
			} `json:"attach_files"`
		} `json:"release"`
	} `json:"release"`
}

// Check queries the latest Gitee release and compares it with current.
func (c *Client) Check(ctx context.Context, current string) (Info, error) {
	if c.isPlaceholderRepo() {
		return Info{}, errors.New("尚未配置 Gitee 更新仓库")
	}
	ownerRepo := strings.Split(strings.Trim(c.Repo, "/"), "/")
	if len(ownerRepo) != 2 || ownerRepo[0] == "" || ownerRepo[1] == "" {
		return Info{}, errors.New("更新仓库地址格式应为 owner/repo")
	}
	cur, err := ParseVersion(current)
	if err != nil {
		return Info{}, err
	}
	info, err := c.checkAPI(ctx, ownerRepo, cur)
	if err == nil {
		return info, nil
	}
	if errors.Is(err, errGiteeRateLimited) || errors.Is(err, errGiteeTooManyRequests) {
		if fallback, fbErr := c.checkWeb(ctx, ownerRepo, cur); fbErr == nil {
			return fallback, nil
		}
	}
	return Info{}, err
}

func (c *Client) checkAPI(ctx context.Context, ownerRepo []string, cur Version) (Info, error) {
	endpoint := c.baseURL() + "/api/v5/repos/" + url.PathEscape(ownerRepo[0]) + "/" + url.PathEscape(ownerRepo[1]) + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Info{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "AI-Client-Configurator/"+strings.TrimPrefix(DisplayVersion(cur.Raw), "V"))
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return Info{}, errors.New("无法连接 Gitee，请检查网络")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return Info{}, errors.New("Gitee 仓库中还没有发布任何版本")
	case http.StatusUnauthorized, http.StatusForbidden:
		return Info{}, errGiteeRateLimited
	case http.StatusTooManyRequests:
		return Info{}, errGiteeTooManyRequests
	default:
		return Info{}, fmt.Errorf("检查更新失败，HTTP %d", resp.StatusCode)
	}
	var rel release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return Info{}, errors.New("Gitee 返回的发行版数据格式不正确")
	}
	return c.infoFromRelease(rel, cur)
}

// checkWeb resolves the latest release through the Gitee web pages instead of
// the OpenAPI, which rejects anonymous requests with 403 once rate limited.
func (c *Client) checkWeb(ctx context.Context, ownerRepo []string, cur Version) (Info, error) {
	repoPath := url.PathEscape(ownerRepo[0]) + "/" + url.PathEscape(ownerRepo[1])
	base, err := url.Parse(c.baseURL() + "/")
	if err != nil {
		return Info{}, errors.New("更新源地址无效")
	}
	userAgent := "AI-Client-Configurator/" + strings.TrimPrefix(DisplayVersion(cur.Raw), "V")

	latestReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/"+repoPath+"/releases/latest", nil)
	if err != nil {
		return Info{}, err
	}
	latestReq.Header.Set("User-Agent", userAgent)
	noRedirect := *c.httpClient()
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	latestResp, err := noRedirect.Do(latestReq)
	if err != nil {
		return Info{}, errors.New("无法连接 Gitee，请检查网络")
	}
	defer latestResp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(latestResp.Body, 4096))
	if latestResp.StatusCode == http.StatusNotFound {
		return Info{}, errors.New("Gitee 仓库中还没有发布任何版本")
	}
	if latestResp.StatusCode < 300 || latestResp.StatusCode >= 400 {
		return Info{}, fmt.Errorf("检查更新失败，HTTP %d", latestResp.StatusCode)
	}
	location := strings.TrimSpace(latestResp.Header.Get("Location"))
	if location == "" {
		return Info{}, errors.New("Gitee 返回的发行版数据格式不正确")
	}
	ref, err := url.Parse(location)
	if err != nil {
		return Info{}, errors.New("Gitee 返回的发行版数据格式不正确")
	}
	tagURL := base.ResolveReference(ref)
	if !strings.EqualFold(tagURL.Hostname(), base.Hostname()) ||
		(strings.EqualFold(base.Scheme, "https") && !strings.EqualFold(tagURL.Scheme, "https")) {
		return Info{}, errors.New("更新包下载地址不在受信任的 Gitee 域名下")
	}

	tagReq, err := http.NewRequestWithContext(ctx, http.MethodGet, tagURL.String(), nil)
	if err != nil {
		return Info{}, err
	}
	tagReq.Header.Set("Accept", "application/json")
	tagReq.Header.Set("User-Agent", userAgent)
	tagResp, err := c.httpClient().Do(tagReq)
	if err != nil {
		return Info{}, errors.New("无法连接 Gitee，请检查网络")
	}
	defer tagResp.Body.Close()
	if tagResp.StatusCode != http.StatusOK {
		return Info{}, fmt.Errorf("检查更新失败，HTTP %d", tagResp.StatusCode)
	}
	var page webRelease
	if err := json.NewDecoder(io.LimitReader(tagResp.Body, 1<<20)).Decode(&page); err != nil {
		return Info{}, errors.New("Gitee 返回的发行版数据格式不正确")
	}
	tagName := strings.TrimSpace(page.Release.Tag.Name)
	if tagName == "" {
		tagName = strings.TrimSpace(page.Release.Release.Title)
	}
	if tagName == "" {
		return Info{}, errors.New("Gitee 发行版缺少版本标签")
	}
	rel := release{
		TagName: tagName,
		Name:    page.Release.Release.Title,
		Body:    page.Release.Release.Description,
		HTMLURL: c.baseURL() + "/" + repoPath + "/releases/tag/" + url.PathEscape(DisplayVersion(tagName)),
	}
	for _, f := range page.Release.Release.AttachFiles {
		downloadURL := strings.TrimSpace(f.CliDownloadURL)
		if downloadURL == "" && strings.TrimSpace(f.DownloadURL) != "" {
			if assetRef, err := url.Parse(strings.TrimSpace(f.DownloadURL)); err == nil {
				downloadURL = base.ResolveReference(assetRef).String()
			}
		}
		rel.Assets = append(rel.Assets, Asset{Name: strings.TrimSpace(f.Name), BrowserDownloadURL: downloadURL})
	}
	return c.infoFromRelease(rel, cur)
}

func (c *Client) infoFromRelease(rel release, cur Version) (Info, error) {
	if strings.TrimSpace(rel.TagName) == "" {
		return Info{}, errors.New("Gitee 发行版缺少版本标签")
	}
	latest, err := ParseVersion(rel.TagName)
	if err != nil {
		return Info{}, err
	}
	out := Info{
		Current:    DisplayVersion(cur.Raw),
		Latest:     DisplayVersion(rel.TagName),
		HasUpdate:  CompareVersions(latest, cur) > 0,
		Notes:      strings.TrimSpace(rel.Body),
		ReleaseURL: strings.TrimSpace(rel.HTMLURL),
	}
	if out.ReleaseURL == "" {
		out.ReleaseURL = c.baseURL() + "/" + strings.Trim(c.Repo, "/") + "/releases"
	}
	for _, asset := range rel.Assets {
		name := strings.TrimSpace(asset.Name)
		if name == "" || strings.TrimSpace(asset.BrowserDownloadURL) == "" {
			continue
		}
		if strings.EqualFold(name, ChecksumAssetName) {
			out.ChecksumURL = asset.BrowserDownloadURL
			continue
		}
		if !strings.HasSuffix(strings.ToLower(name), ".exe") {
			continue
		}
		if out.ExeURL == "" || containsTag(name, rel.TagName) {
			out.ExeName = name
			out.ExeURL = asset.BrowserDownloadURL
		}
	}
	out.CanAutoUpdate = out.ExeURL != "" && out.ChecksumURL != ""
	return out, nil
}

func containsTag(name, tag string) bool {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return false
	}
	return strings.Contains(strings.ToLower(name), strings.ToLower(tag))
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (c *Client) downloadClient() *http.Client {
	if c.DownloadHTTP != nil {
		return c.DownloadHTTP
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

func (c *Client) validateAssetURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("更新包下载地址无效")
	}
	base, err := url.Parse(c.baseURL())
	if err != nil {
		return errors.New("更新源地址无效")
	}
	if strings.EqualFold(base.Scheme, "https") {
		if !strings.EqualFold(u.Scheme, "https") {
			return errors.New("更新包下载地址必须使用 HTTPS")
		}
		host := strings.ToLower(u.Hostname())
		baseHost := strings.ToLower(base.Hostname())
		if host != baseHost && !strings.HasSuffix(host, "."+baseHost) {
			return errors.New("更新包下载地址不在受信任的 Gitee 域名下")
		}
	}
	return nil
}

func (c *Client) fetchChecksum(ctx context.Context, rawURL, exeName string) (string, error) {
	if err := c.validateAssetURL(rawURL); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "AI-Client-Configurator")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", errors.New("下载校验文件失败，请检查网络")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载校验文件失败，HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumSize+1))
	if err != nil {
		return "", errors.New("读取校验文件失败")
	}
	if len(data) > maxChecksumSize {
		return "", errors.New("校验文件过大")
	}
	want := strings.ToLower(filepath.Base(exeName))
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(fields[0])
		name := strings.ToLower(filepath.Base(strings.TrimPrefix(fields[1], "*")))
		if name != want {
			continue
		}
		if len(hash) != 64 {
			return "", errors.New("校验文件中的 SHA-256 格式不正确")
		}
		if _, err := hex.DecodeString(hash); err != nil {
			return "", errors.New("校验文件中的 SHA-256 格式不正确")
		}
		return hash, nil
	}
	return "", fmt.Errorf("校验文件中没有找到 %s 的 SHA-256", exeName)
}

// DownloadAndVerify downloads the release executable into destDir and verifies
// its SHA-256 against the release's SHA256SUMS.txt. It returns the final path.
func (c *Client) DownloadAndVerify(ctx context.Context, info Info, destDir string) (string, error) {
	if info.ExeURL == "" || info.ChecksumURL == "" || info.ExeName == "" {
		return "", errors.New("该发行版缺少 exe 或 SHA256SUMS.txt，无法自动更新")
	}
	expected, err := c.fetchChecksum(ctx, info.ChecksumURL, info.ExeName)
	if err != nil {
		return "", err
	}
	if err := c.validateAssetURL(info.ExeURL); err != nil {
		return "", err
	}
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.ExeURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "AI-Client-Configurator")
	resp, err := c.downloadClient().Do(req)
	if err != nil {
		return "", errors.New("下载更新包失败，请检查网络")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载更新包失败，HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp(destDir, "download-*.part")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()
	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(resp.Body, maxExeSize+1))
	if err != nil {
		return "", errors.New("下载更新包中途失败")
	}
	if written > maxExeSize {
		return "", errors.New("更新包大小超出限制")
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	got := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(got, expected) {
		return "", errors.New("更新包校验失败（SHA-256 不一致），已放弃更新")
	}
	final := filepath.Join(destDir, filepath.Base(info.ExeName))
	_ = os.Remove(final)
	if err := os.Rename(tmpPath, final); err != nil {
		return "", err
	}
	return final, nil
}

// applyScript must stay pure ASCII and be written with a UTF-8 BOM: Windows
// PowerShell 5.1 parses BOM-less .ps1 files with the system ANSI code page,
// where Chinese literals break the script at parse time.
const applyScript = `param([int]$WaitPid, [string]$Source, [string]$Target, [string]$ResultPath)
$ErrorActionPreference = 'Stop'
$logPath = [System.IO.Path]::Combine([System.IO.Path]::GetDirectoryName($ResultPath), 'apply-update.log')
function Write-Log([string]$message) {
    try { Add-Content -LiteralPath $logPath -Value ((Get-Date -Format 'yyyy-MM-dd HH:mm:ss') + ' ' + $message) -Encoding UTF8 } catch { }
}
function Fail([string]$code, [string]$message) {
    try { Set-Content -LiteralPath $ResultPath -Value ($code + '|' + $Source + '|' + $message) -Encoding UTF8 -ErrorAction Stop } catch { }
    Write-Log ('fail ' + $code + ': ' + $message)
}
try {
    try { Set-Content -LiteralPath $logPath -Value '' -Encoding UTF8 -ErrorAction SilentlyContinue } catch { }
    Write-Log ('start waitPid=' + $WaitPid + ' target=' + $Target + ' source=' + $Source)
    $deadline = (Get-Date).AddSeconds(60)
    while ((Get-Process -Id $WaitPid -ErrorAction SilentlyContinue) -and ((Get-Date) -lt $deadline)) {
        Start-Sleep -Milliseconds 300
    }
    Write-Log 'wait done'
    $old = $Target + '.aicc-old'
    if (Test-Path -LiteralPath $Target) {
        try { Copy-Item -LiteralPath $Target -Destination $old -Force -ErrorAction Stop } catch { Write-Log ('backup failed: ' + $_.Exception.Message) }
    }
    $done = $false
    $lastError = ''
    for ($i = 0; $i -lt 30 -and -not $done; $i++) {
        try {
            Copy-Item -LiteralPath $Source -Destination $Target -Force -ErrorAction Stop
            $done = $true
        } catch {
            $lastError = $_.Exception.Message
            Start-Sleep -Milliseconds 500
        }
    }
    if ($done) {
        Write-Log 'copy ok'
        Remove-Item -LiteralPath $ResultPath -Force -ErrorAction SilentlyContinue
        $launched = $false
        $launchError = ''
        for ($i = 0; $i -lt 5 -and -not $launched; $i++) {
            try {
                Start-Process -FilePath $Target -WorkingDirectory ([System.IO.Path]::GetDirectoryName($Target)) | Out-Null
                $launched = $true
            } catch {
                $launchError = $_.Exception.Message
                Start-Sleep -Milliseconds 500
            }
        }
        if ($launched) {
            Write-Log 'relaunch ok'
            Remove-Item -LiteralPath $Source -Force -ErrorAction SilentlyContinue
            Remove-Item -LiteralPath $PSCommandPath -Force -ErrorAction SilentlyContinue
        } else {
            Fail 'RELAUNCH_FAILED' $launchError
        }
    } else {
        if (-not (Test-Path -LiteralPath $Target) -and (Test-Path -LiteralPath $old)) {
            try { Copy-Item -LiteralPath $old -Destination $Target -Force -ErrorAction SilentlyContinue } catch { }
        }
        Fail 'REPLACE_FAILED' $lastError
    }
} catch {
    Fail 'SCRIPT_FAILED' $_.Exception.Message
}
`

// DefaultUpdateDir returns the per-user cache directory holding downloaded
// update packages and the apply helper script.
func DefaultUpdateDir() string {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		cacheDir = os.TempDir()
	}
	return filepath.Join(cacheDir, "ai-client-configurator", "updates")
}

// ApplyResultPath is the marker file the apply script writes when replacing
// the executable fails, so the next launch can explain what happened.
func ApplyResultPath(dir string) string {
	return filepath.Join(dir, "apply-result.txt")
}

// ApplyLogPath is the script diagnostic log written next to the helper script.
func ApplyLogPath(dir string) string {
	return filepath.Join(dir, "apply-update.log")
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// TakeApplyFailure reads and removes the failure marker left by the last
// self-update attempt. An empty string means there was no failure recorded.
func TakeApplyFailure() string {
	return takeApplyFailureFrom(DefaultUpdateDir())
}

func takeApplyFailureFrom(dir string) string {
	path := ApplyResultPath(dir)
	data, err := os.ReadFile(path)
	_ = os.Remove(path)
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(data))
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.TrimSpace(text)
	return formatApplyFailure(text)
}

func formatApplyFailure(text string) string {
	if text == "" {
		return ""
	}
	parts := strings.SplitN(text, "|", 3)
	if len(parts) < 3 {
		return text
	}
	code := parts[0]
	source := strings.TrimSpace(parts[1])
	detail := strings.TrimSpace(parts[2])
	var message string
	switch code {
	case "REPLACE_FAILED":
		message = "替换程序文件失败：" + detail
	case "RELAUNCH_FAILED":
		message = "程序文件已更新，但未能自动重启：" + detail + "；请手动打开程序"
	case "SCRIPT_FAILED":
		message = "更新脚本执行失败：" + detail
	default:
		message = detail
	}
	if source != "" {
		message += "；更新包位置：" + source
	}
	return message
}

// WriteApplyScript writes the helper PowerShell script that waits for the
// current process to exit, replaces the executable and relaunches it. The
// UTF-8 BOM keeps Windows PowerShell 5.1 from reading the file as ANSI.
func WriteApplyScript(path string) error {
	data := make([]byte, 0, len(utf8BOM)+len(applyScript))
	data = append(data, utf8BOM...)
	data = append(data, applyScript...)
	return os.WriteFile(path, data, 0o600)
}

// LaunchApplyScript starts the helper hidden and detaches from it.
func LaunchApplyScript(scriptPath, resultPath string, waitPID int, source, target string) error {
	cmd := exec.Command(
		"powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-WindowStyle", "Hidden",
		"-File", scriptPath,
		"-WaitPid", strconv.Itoa(waitPID),
		"-Source", source,
		"-Target", target,
		"-ResultPath", resultPath,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动更新脚本失败：%v", err)
	}
	return cmd.Process.Release()
}
