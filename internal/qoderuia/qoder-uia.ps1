param(
  [Parameter(Mandatory = $true)][string]$LogDir,
  [Parameter(Mandatory = $true)][string]$ModelID,
  [Parameter(Mandatory = $true)][string]$BaseURL,
  [switch]$Commit
)

# Qoder (international edition) UI automation for adding a custom OpenAI-compatible model.
# API key is read from stdin once and never written to logs, screenshots or tree dumps.
# Only the process named "Qoder" living under Programs\Qoder (not Qoder CN) is touched.

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
Add-Type -AssemblyName UIAutomationClient
Add-Type -AssemblyName UIAutomationTypes
Add-Type -AssemblyName System.Windows.Forms
Add-Type -AssemblyName System.Drawing
Add-Type @"
using System;
using System.Runtime.InteropServices;
public class Win32QoderUIA {
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int Left; public int Top; public int Right; public int Bottom; }
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint dwFlags, uint dx, uint dy, int dwData, UIntPtr dwExtraInfo);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hWnd);
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr hWnd, out RECT rect);
  [DllImport("user32.dll")] public static extern void keybd_event(byte vk, byte scan, uint dwFlags, UIntPtr dwExtraInfo);
  [DllImport("user32.dll")] public static extern bool BringWindowToTop(IntPtr hWnd);
  [DllImport("user32.dll")] public static extern bool AttachThreadInput(uint idAttach, uint idAttachTo, bool fAttach);
  [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr hWnd, IntPtr pid);
  [DllImport("kernel32.dll")] public static extern uint GetCurrentThreadId();
  [DllImport("user32.dll")] public static extern void SwitchToThisWindow(IntPtr hWnd, bool fAltTab);
}
"@

# Ctrl+, is the settings shortcut in Qoder 0.6.x. SendKeys does not reach the
# Electron renderer reliably, so the chord is injected through keybd_event.
$script:VK_CONTROL = 0x11
$script:VK_COMMA = 0xBC
$script:KEYEVENTF_KEYUP = 0x0002
$script:MOUSEEVENTF_WHEEL = 0x0800

New-Item -ItemType Directory -Force -Path $LogDir | Out-Null

$script:logPath = Join-Path $LogDir 'run.log'
$script:key = ''
$script:root = $null
$script:hwnd = [IntPtr]::Zero
$script:step = 'init'

function Log([string]$message) {
  $line = (Get-Date).ToString('yyyy-MM-dd HH:mm:ss.fff') + ' ' + $message
  [System.IO.File]::AppendAllText($script:logPath, $line + "`r`n", (New-Object System.Text.UTF8Encoding($false)))
}

function Redact([string]$text) {
  if ($null -eq $text) { return '' }
  if ($script:key -ne '') { return $text.Replace($script:key, '***') }
  return $text
}

function Get-IntlWindow {
  $procs = @(Get-Process -Name 'Qoder' -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne [IntPtr]::Zero })
  $procs = @($procs | Where-Object { $_.Path -notlike '*Qoder CN*' -and $_.Path -like '*\Programs\Qoder\*' })
  if ($procs.Count -ne 1) { throw "未找到唯一的 Qoder 国际版主窗口（匹配数 $($procs.Count)）" }
  return $procs[0]
}

function Activate-Target {
  [Win32QoderUIA]::ShowWindow($script:hwnd, 9) | Out-Null
  for ($i = 0; $i -lt 12; $i++) {
    [Win32QoderUIA]::SetForegroundWindow($script:hwnd) | Out-Null
    [Win32QoderUIA]::BringWindowToTop($script:hwnd) | Out-Null
    Start-Sleep -Milliseconds 250
    if ([Win32QoderUIA]::GetForegroundWindow() -eq $script:hwnd) { return $true }
  }
  # Some window managers refuse the foreground switch while the input thread
  # owns the focus. Borrowing the foreground thread's input queue makes the
  # request stick.
  $fg = [Win32QoderUIA]::GetForegroundWindow()
  if ($fg -ne [IntPtr]::Zero) {
    $fgThread = [Win32QoderUIA]::GetWindowThreadProcessId($fg, [IntPtr]::Zero)
    $selfThread = [Win32QoderUIA]::GetCurrentThreadId()
    [Win32QoderUIA]::AttachThreadInput($selfThread, $fgThread, $true) | Out-Null
    [Win32QoderUIA]::SetForegroundWindow($script:hwnd) | Out-Null
    [Win32QoderUIA]::BringWindowToTop($script:hwnd) | Out-Null
    [Win32QoderUIA]::AttachThreadInput($selfThread, $fgThread, $false) | Out-Null
    Start-Sleep -Milliseconds 400
    if ([Win32QoderUIA]::GetForegroundWindow() -eq $script:hwnd) { return $true }
  }
  # Last resort: bypasses the foreground lock SetForegroundWindow is subject to.
  [Win32QoderUIA]::SwitchToThisWindow($script:hwnd, $true) | Out-Null
  Start-Sleep -Milliseconds 500
  return ([Win32QoderUIA]::GetForegroundWindow() -eq $script:hwnd)
}

function Assert-Foreground {
  if ([Win32QoderUIA]::GetForegroundWindow() -ne $script:hwnd) {
    if (-not (Activate-Target)) {
      throw 'Qoder 国际版窗口未能置于前台，拒绝发送键盘输入（防止误操作其他窗口）'
    }
  }
}

function Save-Shot([string]$name) {
  try {
    $rect = New-Object Win32QoderUIA+RECT
    if (-not [Win32QoderUIA]::GetWindowRect($script:hwnd, [ref]$rect)) { return }
    # Clip against the display the window actually sits on. Clipping to the
    # primary display silently produced a negative size on secondary monitors.
    $screen = [System.Windows.Forms.Screen]::PrimaryScreen
    foreach ($s in [System.Windows.Forms.Screen]::AllScreens) {
      if ($rect.Left -ge $s.Bounds.Left -and $rect.Left -lt ($s.Bounds.Left + $s.Bounds.Width)) {
        $screen = $s
        break
      }
    }
    $bounds = $screen.Bounds
    $left = [Math]::Max($bounds.Left, $rect.Left)
    $top = [Math]::Max($bounds.Top, $rect.Top)
    $right = [Math]::Min(($bounds.Left + $bounds.Width), $rect.Right)
    $bottom = [Math]::Min(($bounds.Top + $bounds.Height), $rect.Bottom)
    $w = $right - $left
    $h = $bottom - $top
    if ($w -le 0 -or $h -le 0) {
      Log ('截图跳过：窗口 rect=' + $rect.Left + ',' + $rect.Top + ',' + $rect.Right + ',' + $rect.Bottom + ' 与屏幕不重叠')
      return
    }
    $bmp = New-Object System.Drawing.Bitmap($w, $h)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    try { $g.CopyFromScreen($left, $top, 0, 0, $bmp.Size) } finally { $g.Dispose() }
    $path = Join-Path $LogDir ($name + '.png')
    $bmp.Save($path, [System.Drawing.Imaging.ImageFormat]::Png)
    $bmp.Dispose()
    Log "截图 $path"
  } catch {
    Log ('截图失败 ' + (Redact $_.Exception.Message))
  }
}

function Dump-Tree([string]$name) {
  try {
    $path = Join-Path $LogDir ('tree-' + $name + '.txt')
    $lines = New-Object System.Collections.Generic.List[string]
    $script:dumpCount = 0
    $walker = [System.Windows.Automation.TreeWalker]::RawViewWalker
    function Add-Node($el, [int]$depth) {
      if ($script:dumpCount -ge 1500 -or $depth -gt 24) { return }
      $script:dumpCount++
      $pad = '  ' * $depth
      try {
        $c = $el.Current
        $ct = $c.ControlType.ProgrammaticName -replace 'ControlType\.', ''
        $br = ''
        try { $r = $c.BoundingRectangle; $br = (' rect={0},{1},{2},{3}' -f [int]$r.Left, [int]$r.Top, [int]$r.Width, [int]$r.Height) } catch {}
        $lines.Add(('{0}{1} name="{2}" id="{3}" enabled={4} offscreen={5}{6}' -f $pad, $ct, $c.Name, $c.AutomationId, $c.IsEnabled, $c.IsOffscreen, $br))
      } catch { return }
      try {
        $child = $walker.GetFirstChild($el)
        while ($child -ne $null) { Add-Node $child ($depth + 1); $child = $walker.GetNextSibling($child) }
      } catch {}
    }
    Add-Node $script:root 0
    [System.IO.File]::WriteAllLines($path, $lines, (New-Object System.Text.UTF8Encoding($false)))
    Log "控件树 $path ($($script:dumpCount) 节点)"
  } catch {
    Log ('控件树导出失败 ' + (Redact $_.Exception.Message))
  }
}

function Find-ById([string]$id) {
  $cond = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::AutomationIdProperty, $id)
  return $script:root.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $cond)
}

function Find-Exact([string]$name, $within = $null) {
  if ($null -eq $within) { $within = $script:root }
  $cond = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, $name)
  return $within.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $cond)
}

function Find-AllExact([string]$name, $within = $null, [int]$limit = 40) {
  if ($null -eq $within) { $within = $script:root }
  $cond = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, $name)
  $all = $within.FindAll([System.Windows.Automation.TreeScope]::Descendants, $cond)
  $out = @()
  for ($i = 0; $i -lt $all.Count -and $i -lt $limit; $i++) { $out += $all.Item($i) }
  return $out
}

function Find-WindowByName([string]$name) {
  $condName = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, $name)
  $condType = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::Window)
  $cond = New-Object System.Windows.Automation.AndCondition($condName, $condType)
  return $script:root.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $cond)
}

function Find-EditByName([string]$name) {
  $condName = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, $name)
  $condType = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::Edit)
  $cond = New-Object System.Windows.Automation.AndCondition($condName, $condType)
  return $script:root.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $cond)
}

function Find-Buttons([string]$pattern) {
  $out = @()
  $condType = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::Button)
  $all = $script:root.FindAll([System.Windows.Automation.TreeScope]::Descendants, $condType)
  for ($i = 0; $i -lt $all.Count; $i++) {
    $b = $all.Item($i)
    try {
      if ($b.Current.Name -like $pattern -and -not $b.Current.IsOffscreen) { $out += $b }
    } catch {}
  }
  return $out
}

function Find-Button([string]$pattern) {
  $buttons = @(Find-Buttons $pattern)
  if ($buttons.Count -eq 0) { return $null }
  # Prefer enabled candidates when several match.
  foreach ($b in $buttons) { try { if ($b.Current.IsEnabled) { return $b } } catch {} }
  return $buttons[0]
}

function Find-MenuItem([string]$pattern) {
  $condType = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::MenuItem)
  $scopes = @($script:root)
  $desktop = [System.Windows.Automation.AutomationElement]::RootElement
  if ($desktop -ne $null) { $scopes += $desktop }
  foreach ($scope in $scopes) {
    $all = $scope.FindAll([System.Windows.Automation.TreeScope]::Descendants, $condType)
    for ($i = 0; $i -lt $all.Count; $i++) {
      $item = $all.Item($i)
      try {
        if ($item.Current.Name -like $pattern -and -not $item.Current.IsOffscreen) { return $item }
      } catch {}
    }
  }
  return $null
}

function Invoke-Element($el) {
  if ($null -eq $el) { throw '内部错误：对空元素执行操作' }
  try {
    $p = $el.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern)
    $p.Invoke()
    return 'invoke'
  } catch {}
  try {
    $r = $el.Current.BoundingRectangle
    if ($r.Width -le 0 -or $r.Height -le 0) { throw '元素没有可点击区域' }
    $x = [int]($r.Left + $r.Width / 2)
    $y = [int]($r.Top + $r.Height / 2)
    [Win32QoderUIA]::SetCursorPos($x, $y) | Out-Null
    [Win32QoderUIA]::mouse_event(0x02, 0, 0, 0, [UIntPtr]::Zero)
    Start-Sleep -Milliseconds 60
    [Win32QoderUIA]::mouse_event(0x04, 0, 0, 0, [UIntPtr]::Zero)
    return "click $x,$y"
  } catch {
    throw ('无法操作控件：' + (Redact $_.Exception.Message))
  }
}

function Click-Mouse($el) {
  if ($null -eq $el) { throw '内部错误：对空元素执行操作' }
  $r = $el.Current.BoundingRectangle
  if ($r.Width -le 0 -or $r.Height -le 0) { throw '元素没有可点击区域' }
  $x = [int]($r.Left + $r.Width / 2)
  $y = [int]($r.Top + $r.Height / 2)
  Assert-Foreground
  [Win32QoderUIA]::SetCursorPos($x, $y) | Out-Null
  Start-Sleep -Milliseconds 120
  [Win32QoderUIA]::mouse_event(0x02, 0, 0, 0, [UIntPtr]::Zero)
  Start-Sleep -Milliseconds 60
  [Win32QoderUIA]::mouse_event(0x04, 0, 0, 0, [UIntPtr]::Zero)
  return "click $x,$y"
}

function Set-Value($el, [string]$value) {
  if ($null -eq $el) { throw '内部错误：对空元素写入' }
  try {
    $vp = $el.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern)
    $vp.SetValue($value)
    return 'valuepattern'
  } catch {
    throw ('ValuePattern 写入失败：' + (Redact $_.Exception.Message))
  }
}

function Get-Value($el) {
  if ($null -eq $el) { return $null }
  try {
    $vp = $el.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern)
    return $vp.Current.Value
  } catch { return $null }
}

function Wait-Until([scriptblock]$condition, [int]$timeoutMs = 5000, [int]$intervalMs = 200) {
  $sw = [System.Diagnostics.Stopwatch]::StartNew()
  while ($sw.ElapsedMilliseconds -lt $timeoutMs) {
    try { $r = & $condition; if ($r) { return $r } } catch {}
    Start-Sleep -Milliseconds $intervalMs
  }
  return $null
}

function Get-DialogScope {
  $win = Find-WindowByName '配置模型能力'
  if ($null -ne $win) { return $win }
  return $script:root
}

function Get-ErrorText {
  $patterns = '(校验失败|校验未通过|验证失败|请求失败|连接失败|无法连接|fetch failed|unauthorized|invalid.*key|model not found|模型不存在)'
  $scope = Get-DialogScope
  $condType = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::Text)
  $all = $scope.FindAll([System.Windows.Automation.TreeScope]::Descendants, $condType)
  for ($i = 0; $i -lt $all.Count; $i++) {
    $t = $all.Item($i)
    try {
      if ($t.Current.IsOffscreen) { continue }
      if ($t.Current.Name -match $patterns) { return $t.Current.Name }
    } catch {}
  }
  # Some builds render the error as a Group; check visible Group names too.
  $condGroup = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::Group)
  $groups = $scope.FindAll([System.Windows.Automation.TreeScope]::Descendants, $condGroup)
  for ($i = 0; $i -lt $groups.Count; $i++) {
    $t = $groups.Item($i)
    try {
      if ($t.Current.IsOffscreen) { continue }
      if ($t.Current.Name -match '(校验失败|fetch failed|unauthorized)') { return $t.Current.Name }
    } catch {}
  }
  return $null
}

# Qoder 0.6.x renders the upstream error verbatim below the friendly
# message (HTTP status, provider error code, request id). That is upstream
# internals and must not end up in our logs.
function Is-UpstreamNoise([string]$text) {
  if ($null -eq $text) { return $true }
  if ($text -match '(request id|inference\.|new_api_error|"error"\s*:|HTTP\s*\d{3}\s*:)') { return $true }
  return $false
}

function Get-ErrorDetail {
  $main = Get-ErrorText
  if ($null -eq $main) { return $null }
  $extra = @()
  $scope = Get-DialogScope
  $condType = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::Text)
  $all = $scope.FindAll([System.Windows.Automation.TreeScope]::Descendants, $condType)
  for ($i = 0; $i -lt $all.Count; $i++) {
    $t = $all.Item($i)
    try {
      if ($t.Current.IsOffscreen) { continue }
      $n = $t.Current.Name
      if ($n -match '(API Key|HTTP \d{3}|Invalid token|fetch failed|Unauthorized)' -and $n -ne $main) {
        if (Is-UpstreamNoise $n) { continue }
        if ($extra -notcontains $n) { $extra += $n }
      }
    } catch {}
  }
  $detail = $main
  if ($extra.Count -gt 0) {
    $take = @($extra | Select-Object -First 2)
    $detail = $detail + ' | ' + ($take -join ' | ')
  }
  if ($detail.Length -gt 500) { $detail = $detail.Substring(0, 500) + '...' }
  return $detail
}

# The add-model dialog keeps the window title "配置模型能力" across the form
# and the validation-result state; the step fields disappear while validating,
# so they alone are not a reliable "dialog closed" signal.
function Test-DialogOpen {
  if ($null -ne (Find-Exact '放弃未保存的模型配置？')) { return $true }
  if ($null -ne (Find-Exact '模型已保存')) { return $true }
  if ($null -ne (Find-WindowByName '配置模型能力')) { return $true }
  if ($null -ne (Find-ById 'personal-model-provider')) { return $true }
  if ($null -ne (Find-ById 'personal-model-display-name-0')) { return $true }
  if ($null -ne (Find-Button '重新校验')) { return $true }
  if ($null -ne (Find-Button '返回编辑')) { return $true }
  return $false
}

function Find-ModelText {
  $condType = New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::ControlTypeProperty, [System.Windows.Automation.ControlType]::Text)
  $all = $script:root.FindAll([System.Windows.Automation.TreeScope]::Descendants, $condType)
  for ($i = 0; $i -lt $all.Count; $i++) {
    $t = $all.Item($i)
    try {
      if ($t.Current.IsOffscreen) { continue }
      if ($t.Current.Name.Trim() -ieq $ModelID) { return $t.Current.Name }
    } catch {}
  }
  return $null
}

function Close-Dialog {
  # Closing the model window is followed by a delayed "放弃未保存的模型配置？"
  # confirmation. Keep handling actions, then require a quiet period before
  # declaring the site clean, otherwise a late confirmation stays behind.
  for ($i = 0; $i -lt 6; $i++) {
    $discard = Find-Exact '放弃更改'
    if ($null -ne $discard) {
      try { Invoke-Element $discard | Out-Null; Log '已点击「放弃更改」' } catch { Log ('点击放弃更改失败 ' + (Redact $_.Exception.Message)) }
      Start-Sleep -Milliseconds 600
      continue
    }
    $savedWin = Find-WindowByName '模型已保存'
    if ($null -eq $savedWin) { $savedWin = Find-Exact '模型已保存' }
    if ($null -ne $savedWin) {
      $done = Find-Button '完成'
      if ($null -ne $done) {
        try { Click-Mouse $done | Out-Null; Log '已点击「完成」关闭保存成功对话框' } catch {
          try { Invoke-Element $done | Out-Null } catch { Log ('点击完成失败 ' + (Redact $_.Exception.Message)) }
        }
        Start-Sleep -Milliseconds 600
        continue
      }
    }
    if (-not (Test-DialogOpen)) {
      # Quiet period: catch a confirmation that renders a moment later.
      Start-Sleep -Milliseconds 900
      $lateDiscard = Find-Exact '放弃更改'
      if ($null -ne $lateDiscard) {
        try { Invoke-Element $lateDiscard | Out-Null; Log '已点击延迟出现的「放弃更改」' } catch { Log ('点击放弃更改失败 ' + (Redact $_.Exception.Message)) }
        Start-Sleep -Milliseconds 600
        continue
      }
      if (-not (Test-DialogOpen)) { return $true }
      continue
    }
    $closeWindow = Find-Exact '关闭模型窗口'
    if ($null -ne $closeWindow) {
      try { Invoke-Element $closeWindow | Out-Null; Log '已点击「关闭模型窗口」' } catch { Log ('点击关闭模型窗口失败 ' + (Redact $_.Exception.Message)) }
      Start-Sleep -Milliseconds 600
      continue
    }
    $provider = Find-ById 'personal-model-provider'
    if ($null -ne $provider) {
      $cancel = Find-Exact '取消'
      if ($null -ne $cancel) {
        try { Invoke-Element $cancel | Out-Null; Log '已点击「取消」' } catch { Log ('点击取消失败 ' + (Redact $_.Exception.Message)) }
        Start-Sleep -Milliseconds 600
        continue
      }
    } else {
      $back = Find-Button '返回'
      if ($null -ne $back) {
        try { Invoke-Element $back | Out-Null; Log '已点击「返回」' } catch {}
        Start-Sleep -Milliseconds 600
        continue
      }
    }
    try {
      Assert-Foreground
      [System.Windows.Forms.SendKeys]::SendWait('{ESC}')
      Log '发送 ESC 关闭弹窗'
      Start-Sleep -Milliseconds 600
    } catch {
      Log ('ESC 关闭失败 ' + (Redact $_.Exception.Message))
      break
    }
  }
  Start-Sleep -Milliseconds 600
  return (-not (Test-DialogOpen) -and $null -eq (Find-Exact '放弃更改'))
}

function Send-CtrlComma {
  [Win32QoderUIA]::keybd_event($script:VK_CONTROL, 0, 0, [UIntPtr]::Zero)
  Start-Sleep -Milliseconds 80
  [Win32QoderUIA]::keybd_event($script:VK_COMMA, 0, 0, [UIntPtr]::Zero)
  Start-Sleep -Milliseconds 60
  [Win32QoderUIA]::keybd_event($script:VK_COMMA, 0, $script:KEYEVENTF_KEYUP, [UIntPtr]::Zero)
  Start-Sleep -Milliseconds 60
  [Win32QoderUIA]::keybd_event($script:VK_CONTROL, 0, $script:KEYEVENTF_KEYUP, [UIntPtr]::Zero)
}

# Qoder 0.6.x opens Settings with Ctrl+, instead of the 0.6.1 "File" menu.
function Ensure-SettingsPage {
  if ($null -ne (Find-Button '添加模型*')) { return $true }
  if ($null -ne (Find-Exact '搜索设置...')) { return $true }

  Log '发送 Ctrl+, 打开设置页'
  Assert-Foreground
  Send-CtrlComma
  $opened = Wait-Until {
    if ($null -ne (Find-Exact '搜索设置...')) { return $true }
    if ($null -ne (Find-Button '添加模型*')) { return $true }
    return $null
  } 8000
  if ($null -eq $opened) {
    Dump-Tree 'settings-not-opened'
    throw 'Ctrl+, 未打开设置页'
  }
  Log '设置页已打开'
  Start-Sleep -Milliseconds 600
  Dump-Tree 'settings'
  return $true
}

function Ensure-ModelsPage {
  if ($null -ne (Find-Button '添加模型*')) { return $true }
  if (-not (Ensure-SettingsPage)) { return $false }

  # The settings navigation renders a moment after the page opens, so the
  # first click on 「模型」 can land on a button that is not wired up yet.
  # Retry until the models page actually shows its 「添加模型」 button.
  for ($attempt = 1; $attempt -le 4; $attempt++) {
    $modelNav = Find-Button '模型'
    if ($null -eq $modelNav) {
      $cands = @(Find-AllExact '模型')
      foreach ($c in $cands) {
        try {
          $r = $c.Current.BoundingRectangle
          $ct = $c.Current.ControlType.ProgrammaticName
          if ($r.Width -gt 20 -and $r.Height -gt 20 -and $ct -match '(Button|Group|ListItem)') { $modelNav = $c; break }
        } catch {}
      }
    }
    if ($null -eq $modelNav) { throw '设置页面中未找到「模型」导航' }
    Log ('点击「模型」导航（第 ' + $attempt + ' 次）')
    Click-Mouse $modelNav | Out-Null
    $onModels = Wait-Until { Find-Button '添加模型*' } 4000
    if ($null -ne $onModels) {
      Start-Sleep -Milliseconds 600
      Dump-Tree 'models'
      return $true
    }
    Log '「模型」页面未打开，重试'
  }
  Dump-Tree 'models-page-missing'
  throw '未进入「模型」页面（找不到「添加模型」按钮）'
}

# Qoder substitutes the vendor brand in the UI layer, so the text UIA reports
# for the selected provider differs from what the interface displays. Compare
# on the stable part of the name instead of the branded one.
function Test-ProviderIsOICompatible([string]$value) {
  if ([string]::IsNullOrWhiteSpace($value)) { return $false }
  if (-not $value.Contains('Compatible')) { return $false }
  if ($value.Contains('Anthropic')) { return $false }
  return $true
}

# The provider list is a grouped, scrollable radix popup. Two Chromium quirks
# shape the lookup:
#   - UIA reports the raw vendor name while the UI renders a brand
#     substitution, so matching the rendered text never matches. The raw
#     name also contains brackets, which turn "-like"/"-match" into
#     character classes.
#   - The popup supports neither ScrollPattern nor a working
#     ScrollIntoView, so only the mouse wheel moves it.
# So: locate the entry by a Contains match over a raw tree walk, wheel the
# list until the entry is on screen, then click it for real.
function Find-ListItemContaining([string]$needle, [string]$exclude) {
  $script:found = $null
  $script:walked = 0
  $walker = [System.Windows.Automation.TreeWalker]::RawViewWalker
  function Walk($el, [int]$depth) {
    if ($script:walked -ge 6000 -or $depth -gt 32) { return }
    $script:walked++
    try {
      $c = $el.Current
      if ($null -eq $script:found -and
          $c.ControlType.ProgrammaticName -match 'ListItem' -and
          $c.Name -and $c.Name.Contains($needle) -and
          ($null -eq $exclude -or -not $c.Name.Contains($exclude))) {
        $script:found = $el
      }
    } catch {}
    try {
      $child = $walker.GetFirstChild($el)
      while ($null -ne $child) { Walk $child ($depth + 1); $child = $walker.GetNextSibling($child) }
    } catch {}
  }
  Walk $script:root 0
  return $script:found
}

function Scroll-ListIntoView($item) {
  $condList = New-Object System.Windows.Automation.PropertyCondition(
    [System.Windows.Automation.AutomationElement]::ControlTypeProperty,
    [System.Windows.Automation.ControlType]::List)
  $listEl = $script:root.FindFirst([System.Windows.Automation.TreeScope]::Descendants, $condList)
  if ($null -eq $listEl) { return $false }
  $lr = $listEl.Current.BoundingRectangle
  $cx = [int]($lr.Left + $lr.Width / 2)
  $cy = [int]($lr.Top + $lr.Height / 2)
  [Win32QoderUIA]::SetCursorPos($cx, $cy) | Out-Null
  Start-Sleep -Milliseconds 300
  for ($i = 0; $i -lt 12; $i++) {
    try {
      if (-not $item.Current.IsOffscreen) { return $true }
    } catch { return $false }
    [Win32QoderUIA]::mouse_event($script:MOUSEEVENTF_WHEEL, 0, 0, -120, [UIntPtr]::Zero)
    Start-Sleep -Milliseconds 350
  }
  try { return (-not $item.Current.IsOffscreen) } catch { return $false }
}

function Select-ProviderOICompatible {
  $provider = Find-ById 'personal-model-provider'
  if ($null -eq $provider) { throw '未找到供应商下拉框' }

  $current = Get-Value $provider
  if (Test-ProviderIsOICompatible $current) {
    Log '供应商已是 [OI] Compatible'
    return $true
  }

  Log '展开供应商列表'
  $ec = $provider.GetCurrentPattern([System.Windows.Automation.ExpandCollapsePattern]::Pattern)
  $ec.Expand()
  Start-Sleep -Milliseconds 900

  $item = Wait-Until { Find-ListItemContaining 'Compatible' 'Anthropic' } 6000
  if ($null -eq $item) {
    Dump-Tree 'provider-list'
    try { $ec.Collapse() } catch {}
    throw '供应商列表中未找到 [OI] Compatible'
  }

  if (-not (Scroll-ListIntoView $item)) {
    Dump-Tree 'provider-scroll-failed'
    try { $ec.Collapse() } catch {}
    throw '无法滚动供应商列表到目标条目'
  }
  Log '目标条目已滚动到可见区域'

  Log '点击供应商条目'
  Click-Mouse $item | Out-Null
  Start-Sleep -Milliseconds 900

  $value = Get-Value (Find-ById 'personal-model-provider')
  Log ('供应商当前值=' + $value)
  if (-not (Test-ProviderIsOICompatible $value)) {
    throw ('供应商选择结果不是 [OI] Compatible，实际为 ' + $value)
  }
  return $true
}

# The upstream gateway speaks the Chat Completions API; leaving the combo on another
# protocol would make Qoder call the wrong endpoint shape.
function Ensure-ChatCompletionsAPI {
  $combo = Find-ById 'personal-model-openai-api-type'
  if ($null -eq $combo) { return $true }
  $current = Get-Value $combo
  if ($current -eq 'Chat Completions API') { return $true }

  Log '展开 API 类型列表'
  $ec = $combo.GetCurrentPattern([System.Windows.Automation.ExpandCollapsePattern]::Pattern)
  $ec.Expand()
  Start-Sleep -Milliseconds 600
  $item = Wait-Until { Find-Exact 'Chat Completions API' } 5000
  if ($null -eq $item) {
    try { $ec.Collapse() } catch {}
    Dump-Tree 'api-type-list'
    throw 'API 类型列表中未找到 Chat Completions API'
  }
  try {
    $sp = $item.GetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern)
    $sp.Select()
  } catch {
    Invoke-Element $item | Out-Null
  }
  Start-Sleep -Milliseconds 600
  $value = Get-Value (Find-ById 'personal-model-openai-api-type')
  Log ('API 类型当前值=' + $value)
  if ($value -ne 'Chat Completions API') {
    throw ('API 类型不是 Chat Completions API，实际为 ' + $value)
  }
  return $true
}

# ---------------------------------------------------------------- main flow

$status = 'error'
$step = 'locate-window'
$detail = ''
$keepOpen = $false

try {
  $script:key = [Console]::In.ReadLine()
  if ($null -eq $script:key) { $script:key = '' }
  $script:key = $script:key.Trim([char]13, [char]10, [char]32)
  if ($script:key -eq '') { throw '未从 stdin 收到 API Key' }

  $proc = Get-IntlWindow
  $script:hwnd = $proc.MainWindowHandle
  Log ("目标窗口 pid={0} title='{1}' path={2}" -f $proc.Id, $proc.MainWindowTitle, $proc.Path)
  Log ("BaseURL=" + $BaseURL + " ModelID=" + $ModelID + " commit=" + [bool]$Commit)
  if ($proc.MainWindowTitle -like '*CN*') { throw '目标窗口标题疑似 Qoder CN，拒绝操作' }
  if (-not (Activate-Target)) { throw '无法将 Qoder 国际版窗口置前' }
  $script:root = [System.Windows.Automation.AutomationElement]::FromHandle($script:hwnd)
  Start-Sleep -Milliseconds 200
  Save-Shot '01-window'
  Dump-Tree 'start'

  $step = 'open-models'
  if (-not (Ensure-ModelsPage)) { throw '未能打开「模型」页面（找不到「添加模型」按钮）' }
  Save-Shot '02-models-page'

  $step = 'open-dialog'
  Assert-Foreground
  if (Test-DialogOpen) {
    Log '检测到残留对话框，先关闭'
    Close-Dialog | Out-Null
    Save-Shot '03-leftover-closed'
  }
  $addBtn = Find-Button '添加模型*'
  if ($null -eq $addBtn) { throw '未找到「添加模型」按钮' }
  # Real foreground mouse click first: InvokePattern on this WebView2 page is
  # unreliable (observed 2026-12-03: silent no-op while button visible+enabled),
  # while the plain click reproducibly opens the dialog.
  $r = $addBtn.Current.BoundingRectangle
  $mx = [int]($r.Left + $r.Width / 2)
  $my = [int]($r.Top + $r.Height / 2)
  Log ("鼠标点击「添加模型」坐标 $mx,$my")
  [Win32QoderUIA]::SetCursorPos($mx, $my) | Out-Null
  Start-Sleep -Milliseconds 120
  [Win32QoderUIA]::mouse_event(0x02, 0, 0, 0, [UIntPtr]::Zero)
  Start-Sleep -Milliseconds 60
  [Win32QoderUIA]::mouse_event(0x04, 0, 0, 0, [UIntPtr]::Zero)
  $provider = Wait-Until { Find-ById 'personal-model-provider' } 8000
  if ($null -eq $provider) {
    # Fallback: InvokePattern, in case the pointer click was intercepted.
    Log '鼠标点击 8 秒未打开对话框，改用 InvokePattern 重试'
    Save-Shot '03a-click-no-dialog'
    $addBtn = Find-Button '添加模型*'
    if ($null -eq $addBtn) { throw '「添加模型」按钮消失，对话框未出现' }
    Invoke-Element $addBtn | Out-Null
    $provider = Wait-Until { Find-ById 'personal-model-provider' } 6000
  }
  if ($null -eq $provider) { throw '添加模型对话框未出现' }
  Start-Sleep -Milliseconds 300
  Save-Shot '03-dialog-empty'

  $step = 'select-provider'
  Select-ProviderOICompatible | Out-Null
  Ensure-ChatCompletionsAPI | Out-Null

  $step = 'fill-fields'
  $endpoint = Wait-Until { Find-ById 'personal-model-endpoint' } 4000
  $keyField = Wait-Until { Find-ById 'personal-model-api-key' } 4000
  $modelEdit = Wait-Until { Find-EditByName 'Model ID' } 4000
  if ($null -eq $endpoint -or $null -eq $keyField -or $null -eq $modelEdit) {
    throw '对话框字段不完整（Endpoint / API Key / Model ID）'
  }
  Set-Value $endpoint $BaseURL | Out-Null
  Set-Value $modelEdit $ModelID | Out-Null
  Start-Sleep -Milliseconds 200
  Save-Shot '04-fields-before-key'
  Set-Value $keyField $script:key | Out-Null
  Start-Sleep -Milliseconds 400

  $nextBtn = Wait-Until {
    $b = Find-Button '下一步'
    if ($null -ne $b -and $b.Current.IsEnabled) { return $b }
    return $null
  } 6000
  if ($null -eq $nextBtn) { throw '「下一步」按钮未启用，字段可能未通过前端校验' }
  Log '点击「下一步」'
  Invoke-Element $nextBtn | Out-Null
  $displayEdit = Wait-Until { Find-ById 'personal-model-display-name-0' } 6000
  if ($null -eq $displayEdit) { throw '第二步「配置模型能力」未出现' }
  $modelEdit2 = Find-ById 'personal-model-id-0'
  if ($null -eq $modelEdit2) { throw '第二步缺少 Model ID 字段' }
  if ([string]::IsNullOrWhiteSpace((Get-Value $displayEdit))) { Set-Value $displayEdit $ModelID | Out-Null }
  if ([string]::IsNullOrWhiteSpace((Get-Value $modelEdit2))) { Set-Value $modelEdit2 $ModelID | Out-Null }
  Start-Sleep -Milliseconds 400
  Save-Shot '05-step2-filled'
  Dump-Tree 'step2'

  if (-not $Commit) {
    $status = 'filled'
    $step = 'step2'
    $detail = '表单已填写到第二步，未点击「校验并添加模型」（未启用 commit）'
    $keepOpen = $true
    Log $detail
  } else {
    $step = 'commit'
    $commitBtn = Wait-Until {
      $b = Find-Button '校验并添加模型*'
      if ($null -ne $b -and $b.Current.IsEnabled) { return $b }
      return $null
    } 6000
    if ($null -eq $commitBtn) { throw '「校验并添加模型」按钮不可用' }
    Log '点击「校验并添加模型」'
    Invoke-Element $commitBtn | Out-Null

    $step = 'verify'
    $deadline = (Get-Date).AddSeconds(90)
    $final = $null
    $closedAt = $null
    while ((Get-Date) -lt $deadline) {
      Start-Sleep -Milliseconds 400
      # A failed validation keeps the dialog open and renders "模型校验失败"
      # plus the upstream error; check that before anything else.
      $errText = Get-ErrorDetail
      if ($null -ne $errText) {
        $final = @{ status = 'validation_failed'; detail = ('Qoder 校验失败：' + $errText) }
        break
      }
      # On success Qoder shows a "模型已保存" confirmation window (radix)
      # listing "hy3 已添加" with a 完成 button. Recognize it explicitly and
      # dismiss it before checking the models page.
      $savedWin = Find-WindowByName '模型已保存'
      if ($null -eq $savedWin) { $savedWin = Find-Exact '模型已保存' }
      if ($null -ne $savedWin) {
        Save-Shot '06a-saved-dialog'
        Log '检测到「模型已保存」成功对话框，点击「完成」'
        $doneBtn = Find-Button '完成'
        if ($null -ne $doneBtn) {
          try { Click-Mouse $doneBtn | Out-Null } catch {
            try { Invoke-Element $doneBtn | Out-Null } catch { Log ('点击完成失败 ' + (Redact $_.Exception.Message)) }
          }
          Start-Sleep -Milliseconds 500
        }
        Wait-Until { if ($null -eq (Find-WindowByName '模型已保存')) { $true } else { $null } } 5000 200 | Out-Null
        $modelText = Wait-Until { Find-ModelText } 12000 500
        if ($null -ne $modelText) {
          $final = @{ status = 'saved'; detail = ('模型已保存，模型列表中出现：' + $modelText) }
        } else {
          $final = @{ status = 'error'; detail = "保存成功对话框已出现，但关闭后模型列表未找到 Model ID '$ModelID'" }
        }
        break
      }
      $dialogOpen = Test-DialogOpen
      if (-not $dialogOpen) {
        if ($null -eq $closedAt) { $closedAt = Get-Date }
        # Re-read the tree after the modal is gone: a genuine save shows the
        # model row on the models page (exact display name match).
        $modelText = Find-ModelText
        if ($null -ne $modelText) {
          $final = @{ status = 'saved'; detail = ('模型已保存，模型列表中出现：' + $modelText) }
          break
        }
        if (((Get-Date) - $closedAt).TotalSeconds -ge 15) {
          $final = @{ status = 'error'; detail = "校验对话框已关闭，但模型列表未找到 Model ID '$ModelID'" }
          break
        }
      } else {
        $closedAt = $null
      }
    }
    if ($null -eq $final) {
      $final = @{ status = 'error'; detail = '等待校验结果超时（90 秒），对话框仍打开' }
    }
    $status = $final.status
    $detail = $final.detail
    Save-Shot '06-verify-result'
    Dump-Tree 'verify'
    Log ('校验结果 ' + $status + '：' + $detail)
  }
} catch {
  $status = 'error'
  $detail = '步骤 ' + $script:step + ' 失败：' + (Redact $_.Exception.Message)
  Log ('ERROR ' + $detail)
  try { Dump-Tree 'error' } catch {}
  try { Save-Shot '09-error' } catch {}
}

# Cleanup: never leave the add-model dialog behind on failure paths.
if (-not $keepOpen) {
  try {
    if (Test-DialogOpen) {
      $closed = Close-Dialog
      Log ('清理弹窗结果：' + $closed)
      if (-not $closed) { Log '警告：弹窗可能仍未关闭' }
      Start-Sleep -Milliseconds 300
      Save-Shot '07-after-cleanup'
      Dump-Tree 'cleanup'
    }
  } catch {
    Log ('清理过程异常 ' + (Redact $_.Exception.Message))
  }
}

$result = [ordered]@{
  status   = $status
  step     = $script:step
  detail   = $detail
  model_id = $ModelID
  log_dir  = $LogDir
}
$result | ConvertTo-Json -Compress
exit 0
