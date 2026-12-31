package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseAndCompareVersions(t *testing.T) {
	v08, err := ParseVersion("0.8")
	require.NoError(t, err)
	v09, err := ParseVersion("V0.9")
	require.NoError(t, err)
	require.Equal(t, -1, CompareVersions(v08, v09))
	require.Equal(t, 1, CompareVersions(v09, v08))
	require.Equal(t, 0, CompareVersions(v09, v09))

	v10, err := ParseVersion("v1.0")
	require.NoError(t, err)
	require.Equal(t, 1, CompareVersions(v10, v09))
	require.Equal(t, "V0.9", DisplayVersion("0.9"))
	require.Equal(t, "V1.0", DisplayVersion("v1.0"))

	_, err = ParseVersion("")
	require.Error(t, err)
	_, err = ParseVersion("Vx.y")
	require.Error(t, err)
}

func TestCheckFindsNewerRelease(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v5/repos/owner/repo/releases/latest", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"tag_name":"V0.9",
			"name":"V0.9",
			"body":"- 自动更新\n- 修复问题",
			"html_url":"https://gitee.com/owner/repo/releases/tag/V0.9",
			"assets":[
				{"name":"AI-Client-Configurator-V0.9.exe","browser_download_url":"https://gitee.com/owner/repo/releases/download/V0.9/AI-Client-Configurator-V0.9.exe"},
				{"name":"SHA256SUMS.txt","browser_download_url":"https://gitee.com/owner/repo/releases/download/V0.9/SHA256SUMS.txt"}
			]
		}`))
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, Repo: "owner/repo", HTTP: server.Client()}
	info, err := client.Check(context.Background(), "0.8")
	require.NoError(t, err)
	require.Equal(t, "V0.8", info.Current)
	require.Equal(t, "V0.9", info.Latest)
	require.True(t, info.HasUpdate)
	require.True(t, info.CanAutoUpdate)
	require.Equal(t, "AI-Client-Configurator-V0.9.exe", info.ExeName)
	require.Contains(t, info.Notes, "自动更新")
}

func TestCheckFallsBackToWebWhenAPIRateLimited(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v5/repos/owner/repo/releases/latest":
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte("403 Forbidden (Rate Limit Exceeded)"))
		case "/owner/repo/releases/latest":
			http.Redirect(w, r, server.URL+"/owner/repo/releases/tag/V0.9", http.StatusFound)
		case "/owner/repo/releases/tag/V0.9":
			require.Equal(t, "application/json", r.Header.Get("Accept"))
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{
				"release":{
					"tag":{"name":"V0.9"},
					"release":{
						"title":"V0.9",
						"description":"- 网页回退更新说明",
						"is_prerelease":false,
						"attach_files":[
							{"name":"AI-Client-Configurator-latest.exe","cli_download_url":"https://gitee.com/owner/repo/releases/download/V0.9/AI-Client-Configurator-latest.exe"},
							{"name":"AI-Client-Configurator-V0.9.exe","cli_download_url":"https://gitee.com/owner/repo/releases/download/V0.9/AI-Client-Configurator-V0.9.exe"},
							{"name":"SHA256SUMS.txt","cli_download_url":"https://gitee.com/owner/repo/releases/download/V0.9/SHA256SUMS.txt"}
						]
					}
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, Repo: "owner/repo", HTTP: server.Client()}
	info, err := client.Check(context.Background(), "0.8")
	require.NoError(t, err)
	require.Equal(t, "V0.8", info.Current)
	require.Equal(t, "V0.9", info.Latest)
	require.True(t, info.HasUpdate)
	require.True(t, info.CanAutoUpdate)
	require.Equal(t, "AI-Client-Configurator-V0.9.exe", info.ExeName)
	require.Equal(t, "https://gitee.com/owner/repo/releases/download/V0.9/AI-Client-Configurator-V0.9.exe", info.ExeURL)
	require.Equal(t, "https://gitee.com/owner/repo/releases/download/V0.9/SHA256SUMS.txt", info.ChecksumURL)
	require.Contains(t, info.Notes, "网页回退")
	require.Equal(t, server.URL+"/owner/repo/releases/tag/V0.9", info.ReleaseURL)
}

func TestCheckKeepsRateLimitErrorWhenWebFallbackFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v5/repos/owner/repo/releases/latest":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, Repo: "owner/repo", HTTP: server.Client()}
	_, err := client.Check(context.Background(), "0.8")
	require.ErrorContains(t, err, "请求过于频繁")
}

func TestCheckSameVersionHasNoUpdate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"V0.8","body":"","assets":[]}`))
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, Repo: "owner/repo", HTTP: server.Client()}
	info, err := client.Check(context.Background(), "0.8")
	require.NoError(t, err)
	require.False(t, info.HasUpdate)
	require.False(t, info.CanAutoUpdate)
}

func TestCheckRejectsPlaceholderRepo(t *testing.T) {
	client := &Client{BaseURL: GiteeBase, Repo: "your-gitee-owner/ai-client-configurator", HTTP: http.DefaultClient}
	_, err := client.Check(context.Background(), "0.8")
	require.ErrorContains(t, err, "尚未配置 Gitee 更新仓库")
}

func TestCheckHandlesNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, Repo: "owner/repo", HTTP: server.Client()}
	_, err := client.Check(context.Background(), "0.8")
	require.ErrorContains(t, err, "还没有发布")
}

func TestDownloadAndVerify(t *testing.T) {
	payload := []byte("fake exe content")
	sum := sha256.Sum256(payload)
	checksum := hex.EncodeToString(sum[:])
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sums":
			w.Write([]byte(checksum + "  AI-Client-Configurator-V0.9.exe\n"))
		case "/exe":
			w.Write(payload)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, Repo: "owner/repo", HTTP: server.Client(), DownloadHTTP: server.Client()}
	info := Info{
		ExeName:     "AI-Client-Configurator-V0.9.exe",
		ExeURL:      server.URL + "/exe",
		ChecksumURL: server.URL + "/sums",
	}
	path, err := client.DownloadAndVerify(context.Background(), info, t.TempDir())
	require.NoError(t, err)
	require.Equal(t, "AI-Client-Configurator-V0.9.exe", filepath.Base(path))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, payload, data)
}

func TestDownloadRejectsChecksumMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sums":
			w.Write([]byte("0000000000000000000000000000000000000000000000000000000000000000  AI-Client-Configurator-V0.9.exe\n"))
		case "/exe":
			w.Write([]byte("tampered"))
		}
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, Repo: "owner/repo", HTTP: server.Client(), DownloadHTTP: server.Client()}
	info := Info{
		ExeName:     "AI-Client-Configurator-V0.9.exe",
		ExeURL:      server.URL + "/exe",
		ChecksumURL: server.URL + "/sums",
	}
	dir := t.TempDir()
	_, err := client.DownloadAndVerify(context.Background(), info, dir)
	require.ErrorContains(t, err, "SHA-256 不一致")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries, "failed download must not leave a usable exe behind")
}

func TestDownloadRejectsMissingChecksumEntry(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sums":
			w.Write([]byte("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa  other.exe\n"))
		case "/exe":
			w.Write([]byte("exe"))
		}
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, Repo: "owner/repo", HTTP: server.Client(), DownloadHTTP: server.Client()}
	info := Info{ExeName: "AI-Client-Configurator-V0.9.exe", ExeURL: server.URL + "/exe", ChecksumURL: server.URL + "/sums"}
	_, err := client.DownloadAndVerify(context.Background(), info, t.TempDir())
	require.ErrorContains(t, err, "没有找到")
}

func TestWriteApplyScript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apply-update.ps1")
	require.NoError(t, WriteApplyScript(path))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, []byte{0xEF, 0xBB, 0xBF}, data[:3], "PowerShell 5.1 needs a UTF-8 BOM")
	require.True(t, isASCIIOnly(data[3:]), "apply script must stay ASCII-only for ANSI code-page safety")
	text := string(data)
	require.Contains(t, text, "Copy-Item")
	require.Contains(t, text, "Start-Process")
	require.Contains(t, text, "apply-update.log")
}

func isASCIIOnly(data []byte) bool {
	for _, b := range data {
		if b >= 0x80 {
			return false
		}
	}
	return true
}

func TestApplyScriptParsesUnderWindowsPowerShell(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows PowerShell")
	}
	ps, err := exec.LookPath("powershell.exe")
	if err != nil {
		t.Skip("powershell.exe not available")
	}
	path := filepath.Join(t.TempDir(), "apply-update.ps1")
	require.NoError(t, WriteApplyScript(path))
	quoted := strings.ReplaceAll(path, "'", "''")
	cmd := exec.Command(ps, "-NoProfile", "-Command",
		`$e=$null; [void][System.Management.Automation.Language.Parser]::ParseFile('`+quoted+`',[ref]$null,[ref]$e); if($e){ $e | ForEach-Object { Write-Output $_.Message }; exit 1 }`)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "PowerShell failed to parse apply script: %s", string(out))
}

func TestTakeApplyFailureReadsAndRemovesMarker(t *testing.T) {
	dir := t.TempDir()
	path := ApplyResultPath(dir)
	require.NoError(t, os.WriteFile(path, append([]byte{0xEF, 0xBB, 0xBF}, []byte("REPLACE_FAILED|C:\\updates\\AI-Client-Configurator-V0.9.19.exe|locked\r\n")...), 0600))

	got := takeApplyFailureFrom(dir)
	require.Contains(t, got, "替换程序文件失败：locked")
	require.Contains(t, got, "更新包位置：C:\\updates\\AI-Client-Configurator-V0.9.19.exe")
	require.NoFileExists(t, path)
	require.Equal(t, "", takeApplyFailureFrom(dir))

	require.NoError(t, os.WriteFile(path, []byte("RELAUNCH_FAILED|C:\\updates\\new.exe|spawn failed"), 0600))
	got = takeApplyFailureFrom(dir)
	require.Contains(t, got, "未能自动重启：spawn failed")
	require.Contains(t, got, "请手动打开程序")

	require.NoError(t, os.WriteFile(path, []byte("旧格式失败信息"), 0600))
	require.Equal(t, "旧格式失败信息", takeApplyFailureFrom(dir))
}

func TestApplyScriptBacksUpOldExeAndReportsFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apply-update.ps1")
	require.NoError(t, WriteApplyScript(path))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	text := string(data)
	require.Contains(t, text, ".aicc-old")
	require.Contains(t, text, "$ResultPath")
	require.Contains(t, text, "Set-Content")
	require.Contains(t, text, "REPLACE_FAILED")
	require.Contains(t, text, "RELAUNCH_FAILED")
	require.Contains(t, text, "SCRIPT_FAILED")
}
