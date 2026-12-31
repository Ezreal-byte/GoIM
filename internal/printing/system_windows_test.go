//go:build windows

package printing

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"goim/internal/domain"
)

func TestWindowsSubmitHandlesCompletedReceipt(t *testing.T) {
	orig := runPowerShellEnv
	t.Cleanup(func() { runPowerShellEnv = orig })

	runPowerShellEnv = func(_ context.Context, env []string) ([]byte, error) {
		for _, kv := range env {
			if kv == "GOIM_PRINT_MODE=submit" {
				return []byte("completed\n"), nil
			}
		}
		return nil, nil
	}

	doc := filepath.Join(t.TempDir(), "sample.pdf")
	if err := os.WriteFile(doc, []byte("%PDF-1.4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	receipt, err := (System{}).Submit(context.Background(), "Office Printer", doc, domain.PrintOptions{
		Paper: "A4", Copies: 1, Orientation: domain.PrintOrientationPortrait,
		Color: domain.PrintColorMonochrome, Duplex: domain.PrintDuplexSimplex,
	})
	if err != nil {
		t.Fatalf("Submit error = %v", err)
	}
	if !receipt.Completed || receipt.Printer != "Office Printer" {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}
}

func TestWindowsPrintScriptRunsViaRunPowerShellEnvWithoutDuplicateBOM(t *testing.T) {
	if bytes.HasPrefix([]byte(windowsPrintHelper), []byte{0xef, 0xbb, 0xbf}) {
		t.Fatal("windows_print.ps1 source should not carry a UTF-8 BOM because system_windows.go prepends a single BOM")
	}
	// Exercise the real production runPowerShellEnv path end-to-end (temp file write,
	// single BOM framing, powershell.exe -InputFormat None -File invocation, and full
	// script parse) without triggering slow WMI/CIM printer-driver enumeration in CI.
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	out, err := runPowerShellEnv(ctx, append(os.Environ(),
		"GOIM_PRINT_MODE=status",
		"GOIM_PRINT_PRINTER=ignored",
		"GOIM_PRINT_JOB=not-a-number",
	))
	if err != nil {
		t.Fatalf("runPowerShellEnv failed: %v", err)
	}
	got := strings.TrimSpace(string(out))
	if got != "unknown" {
		t.Fatalf("unexpected runPowerShellEnv output (possible BOM or parse error): %q", got)
	}
}

func TestWindowsPrintScriptHelpersAndEventResolution(t *testing.T) {
	// Capture the exact GOIM_PRINT_DOC_PREFIX and GOIM_PRINT_SINCE produced by System.Status
	// for a real 32-hex GoIM print job ID, then verify New-PrintDocumentName,
	// Resolve-PrintServiceEventRecord, native GDI+ TXT rendering (UTF-8 & GB18030,
	// multi-page pagination, page-range filtering, landscape orientation), and
	// missing-WinRT PDF runtime detection in one real PowerShell 5.1 run.
	orig := runPowerShellEnv
	t.Cleanup(func() { runPowerShellEnv = orig })

	const jobIDHex = "0123456789abcdef0123456789abcdef"
	var capturedPrefix, capturedSince string
	runPowerShellEnv = func(_ context.Context, env []string) ([]byte, error) {
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "GOIM_PRINT_DOC_PREFIX="); ok {
				capturedPrefix = v
			}
			if v, ok := strings.CutPrefix(kv, "GOIM_PRINT_SINCE="); ok {
				capturedSince = v
			}
		}
		return []byte("queued\n"), nil
	}
	if _, err := (System{}).Status(context.Background(), Receipt{
		Printer: "HP Laser",
		JobID:   "42",
		JobRef:  jobIDHex,
		Since:   time.Now(),
	}); err != nil {
		t.Fatalf("System.Status failed: %v", err)
	}
	if capturedPrefix != "GoIM "+jobIDHex+" " || capturedSince == "" {
		t.Fatalf("unexpected Status env: prefix=%q since=%q", capturedPrefix, capturedSince)
	}

	dir := t.TempDir()
	body, _, ok := strings.Cut(windowsPrintHelper, "switch ([string]$env:GOIM_PRINT_MODE)")
	if !ok {
		t.Fatal("missing mode switch in windows_print.ps1")
	}
	probe := body + `
$realSource = 'C:\Users\Alice\AppData\Local\GoIM\print-jobs\` + jobIDHex + `.pdf'
$sensitiveSource = 'C:\Users\Alice\Documents\薪资表-secret-budget.pdf'
$docReal = New-PrintDocumentName $realSource
$docSensitive = New-PrintDocumentName $sensitiveSource
$prefix = '` + capturedPrefix + `'
$xml307 = [xml]"<Event><UserData><DocumentPrinted><Param1>42</Param1><Param2>$docReal</Param2><Param3>alice</Param3><Param4>PC</Param4><Param5>HP Laser</Param5></DocumentPrinted></UserData></Event>"
$xml308 = [xml]"<Event><UserData><DocumentPaused><Param1>42</Param1><Param2>$docReal</Param2><Param3>alice</Param3><Param4>PC</Param4><Param5>HP Laser</Param5></DocumentPaused></UserData></Event>"
$xml310 = [xml]"<Event><UserData><DocumentDeleted><Param1>42</Param1><Param2>$docReal</Param2><Param3>alice</Param3><Param4>HP Laser</Param4></DocumentDeleted></UserData></Event>"
$xml372 = [xml]"<Event><UserData><PrintDocumentFailed><Param1>$docReal</Param1><Param2>alice</Param2><Param3>HP Laser</Param3><Param4>NT EMF</Param4><Param5>12345</Param5></PrintDocumentFailed></UserData></Event>"
$xml372WrongPrinter = [xml]"<Event><UserData><PrintDocumentFailed><Param1>$docReal</Param1><Param2>alice</Param2><Param3>Other Printer</Param3></PrintDocumentFailed></UserData></Event>"
$xml310WrongJob = [xml]'<Event><UserData><DocumentDeleted><Param1>99</Param1><Param2>Other</Param2><Param3>alice</Param3><Param4>HP Laser</Param4></DocumentDeleted></UserData></Event>'

$utf8Path = Join-Path $PSScriptRoot 'sample-utf8.txt'
$gbkPath = Join-Path $PSScriptRoot 'sample-gbk.txt'
$longLines = 1..120 | ForEach-Object { "第 $_ 行：GoIM 局域网无 Edge 原生纯文本打印测试 — ABCDEFGHIJKLMNOPQRSTUVWXYZ 0123456789" }
[System.IO.File]::WriteAllText($utf8Path, ($longLines -join "` + "`r`n" + `"), (New-Object System.Text.UTF8Encoding($false)))
$gbBytes = [System.Text.Encoding]::GetEncoding(54936).GetBytes("中文GBK编码内容第一行` + "`r`n" + `第二行测试")
[System.IO.File]::WriteAllBytes($gbkPath, $gbBytes)

$outDirAll = Join-Path $PSScriptRoot 'out-all'
$outDirRange = Join-Path $PSScriptRoot 'out-range'
$outDirGbk = Join-Path $PSScriptRoot 'out-gbk'
[System.IO.Directory]::CreateDirectory($outDirAll) | Out-Null
[System.IO.Directory]::CreateDirectory($outDirRange) | Out-Null
[System.IO.Directory]::CreateDirectory($outDirGbk) | Out-Null

$allPages = @(Save-TextPages $utf8Path $outDirAll 'A4' $false '')
$rangePages = @(Save-TextPages $utf8Path $outDirRange 'A4' $true '2')
$gbkText = Read-TextDocument $gbkPath
$gbkPages = @(Save-TextPages $gbkPath $outDirGbk 'Letter' $false '1')

$imgLandscape = [System.Drawing.Image]::FromFile($rangePages[0])
$landscapeW = $imgLandscape.Width
$landscapeH = $imgLandscape.Height
$imgLandscape.Dispose()

$missingWinRtDetected = Test-MissingWinRtPdfRuntime (New-Object System.Exception('所请求的 Windows 运行时类型“Windows.Data.Pdf.PdfDocument”未注册。'))
$regdbErr = New-Object System.Runtime.InteropServices.COMException('Class not registered', -2147221164)
$hresultDetected = Test-MissingWinRtPdfRuntime $regdbErr
$otherErrDetected = Test-MissingWinRtPdfRuntime (New-Object System.Exception('Invalid PDF password'))
$runtimeErrNotInit = Test-MissingWinRtPdfRuntime (New-Object System.Exception('Windows.Data.Pdf corrupt stream')) $false

# Verify UTF-32 LE BOM decoding and dense A3 text surrogate boundary safety.
$utf32Path = Join-Path $PSScriptRoot 'sample-utf32.txt'
$utf32Bytes = [byte[]]@(0xFF, 0xFE, 0x00, 0x00) + [System.Text.Encoding]::UTF32.GetBytes('UTF32中文')
[System.IO.File]::WriteAllBytes($utf32Path, $utf32Bytes)
$utf32Text = Read-TextDocument $utf32Path

$blankPath = Join-Path $PSScriptRoot 'blank.txt'
[System.IO.File]::WriteAllText($blankPath, "   ` + "`r`n`r`n" + `   ", (New-Object System.Text.UTF8Encoding($false)))
$blankRejected = $false
try {
    [void](Save-TextPages $blankPath $outDirGbk 'A4' $false '')
} catch {
    $blankRejected = $true
}

$results = [ordered]@{
    sensitiveLeaked = ($docSensitive -like '*secret*' -or $docSensitive -like '*薪资*')
    e307 = Resolve-PrintServiceEventRecord 307 $xml307 'HP Laser' 42 $prefix
    e308 = Resolve-PrintServiceEventRecord 308 $xml308 'HP Laser' 42 $prefix
    e310 = Resolve-PrintServiceEventRecord 310 $xml310 'HP Laser' 42 $prefix
    e372 = Resolve-PrintServiceEventRecord 372 $xml372 'HP Laser' 42 $prefix
    e372WrongPrinter = Resolve-PrintServiceEventRecord 372 $xml372WrongPrinter 'HP Laser' 42 $prefix
    e310WrongJob = Resolve-PrintServiceEventRecord 310 $xml310WrongJob 'HP Laser' 42 $prefix
    allPageCount = $allPages.Count
    rangePageCount = $rangePages.Count
    landscapeWidth = $landscapeW
    landscapeHeight = $landscapeH
    gbkText = $gbkText
    gbkPageCount = $gbkPages.Count
    utf32Text = $utf32Text
    blankRejected = $blankRejected
    missingWinRtDetected = $missingWinRtDetected
    hresultDetected = $hresultDetected
    otherErrDetected = $otherErrDetected
    runtimeErrNotInit = $runtimeErrNotInit
}
$results | ConvertTo-Json -Compress
`
	scriptPath := filepath.Join(dir, "probe.ps1")
	helper := append([]byte{0xef, 0xbb, 0xbf}, []byte(probe)...)
	if err := os.WriteFile(scriptPath, helper, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe",
		"-NoLogo", "-NoProfile", "-NonInteractive", "-InputFormat", "None",
		"-ExecutionPolicy", "Bypass", "-File", scriptPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("powershell probe failed: %v\n%s", err, string(out))
	}
	raw := strings.TrimSpace(string(out))
	if strings.Contains(raw, "is not recognized") {
		t.Fatalf("unexpected PowerShell parse error: %s", raw)
	}
	var parsed struct {
		SensitiveLeaked      bool    `json:"sensitiveLeaked"`
		E307                 *string `json:"e307"`
		E308                 *string `json:"e308"`
		E310                 *string `json:"e310"`
		E372                 *string `json:"e372"`
		E372WrongPrinter     *string `json:"e372WrongPrinter"`
		E310WrongJob         *string `json:"e310WrongJob"`
		AllPageCount         int     `json:"allPageCount"`
		RangePageCount       int     `json:"rangePageCount"`
		LandscapeWidth       int     `json:"landscapeWidth"`
		LandscapeHeight      int     `json:"landscapeHeight"`
		GBKText              string  `json:"gbkText"`
		GBKPageCount         int     `json:"gbkPageCount"`
		UTF32Text            string  `json:"utf32Text"`
		BlankRejected        bool    `json:"blankRejected"`
		MissingWinRtDetected bool    `json:"missingWinRtDetected"`
		HResultDetected      bool    `json:"hresultDetected"`
		OtherErrDetected     bool    `json:"otherErrDetected"`
		RuntimeErrNotInit    bool    `json:"runtimeErrNotInit"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("probe output is not valid JSON: %v\nraw: %s", err, raw)
	}
	if parsed.AllPageCount < 2 {
		t.Fatalf("allPageCount = %d, want >= 2 for 120-line text", parsed.AllPageCount)
	}
	if parsed.RangePageCount != 1 {
		t.Fatalf("rangePageCount = %d, want 1", parsed.RangePageCount)
	}
	if parsed.LandscapeWidth <= parsed.LandscapeHeight {
		t.Fatalf("expected landscape dimensions (W > H), got %dx%d", parsed.LandscapeWidth, parsed.LandscapeHeight)
	}
	if parsed.GBKText != "中文GBK编码内容第一行\n第二行测试" {
		t.Fatalf("gbkText = %q, want Chinese GB18030 decoded text", parsed.GBKText)
	}
	if parsed.GBKPageCount != 1 {
		t.Fatalf("gbkPageCount = %d, want 1", parsed.GBKPageCount)
	}
	if parsed.UTF32Text != "UTF32中文" {
		t.Fatalf("utf32Text = %q, want UTF32中文", parsed.UTF32Text)
	}
	if !parsed.BlankRejected {
		t.Fatal("whitespace-only TXT should be rejected")
	}
	if !parsed.MissingWinRtDetected || !parsed.HResultDetected || parsed.OtherErrDetected || parsed.RuntimeErrNotInit {
		t.Fatalf("WinRT missing detection unexpected: missing=%v hresult=%v other=%v runtimeErr=%v",
			parsed.MissingWinRtDetected, parsed.HResultDetected, parsed.OtherErrDetected, parsed.RuntimeErrNotInit)
	}
	if parsed.SensitiveLeaked {
		t.Fatal("New-PrintDocumentName leaked sensitive user filename")
	}
	if parsed.E307 == nil || *parsed.E307 != "completed" {
		t.Fatalf("e307 = %v, want completed", parsed.E307)
	}
	if parsed.E308 != nil {
		t.Fatalf("e308 = %q, want nil (paused is non-terminal)", *parsed.E308)
	}
	if parsed.E310 == nil || *parsed.E310 != "failed" {
		t.Fatalf("e310 = %v, want failed", parsed.E310)
	}
	if parsed.E372 == nil || *parsed.E372 != "failed" {
		t.Fatalf("e372 = %v, want failed", parsed.E372)
	}
	if parsed.E372WrongPrinter != nil {
		t.Fatalf("e372WrongPrinter = %q, want nil", *parsed.E372WrongPrinter)
	}
	if parsed.E310WrongJob != nil {
		t.Fatalf("e310WrongJob = %q, want nil", *parsed.E310WrongJob)
	}
}

func TestWindowsPrintScriptGuardsAndHelpers(t *testing.T) {
	for _, snippet := range []string{
		"PORTPROMPT|FILE",
		"StandardPrintController",
		"Save-TextPages",
		"Read-TextDocument",
		"Test-MissingWinRtPdfRuntime",
		"Throw-WinRtPdfUnavailable",
		"New-PrintDocumentName",
		"Resolve-PrintServiceEventRecord",
		"Microsoft-Windows-PrintService/Admin",
		"Microsoft-Windows-PrintService/Operational",
		"UserData/*[Param1='$jobID']",
		"Get-PrintServiceEventOutcome",
		"Remove-TempDirectoryWithRetry",
	} {
		if !strings.Contains(windowsPrintHelper, snippet) {
			t.Fatalf("windows_print.ps1 missing expected guard/helper %q", snippet)
		}
	}
	if strings.Contains(windowsPrintHelper, "msedge.exe") {
		t.Fatal("windows_print.ps1 should no longer depend on Microsoft Edge for printing")
	}
}
