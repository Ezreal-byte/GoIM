//go:build windows

package printing

import (
	"bytes"
	"context"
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

func TestWindowsPrintScriptHasNoDuplicateBOMAndRunsLiveList(t *testing.T) {
	if bytes.HasPrefix([]byte(windowsPrintHelper), []byte{0xef, 0xbb, 0xbf}) {
		t.Fatal("windows_print.ps1 source should not carry a UTF-8 BOM because system_windows.go prepends a single BOM")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	printers, err := (System{}).List(ctx)
	if err != nil {
		t.Fatalf("live Windows System.List failed: %v", err)
	}
	for _, p := range printers {
		if strings.TrimSpace(p.Name) == "" {
			t.Fatalf("empty printer name returned: %+v", p)
		}
	}
}

func TestWindowsPrintScriptFormatArgumentQuotesSpacesAndSpecialChars(t *testing.T) {
	dir := t.TempDir()
	// Extract the script up to the mode switch so we can call Format-WindowsCommandArgument
	// directly in Windows PowerShell 5.1 without triggering a real print job.
	body, _, ok := strings.Cut(windowsPrintHelper, "switch ([string]$env:GOIM_PRINT_MODE)")
	if !ok {
		t.Fatal("missing mode switch in windows_print.ps1")
	}
	probe := body + `
$samples = @(
    '--headless',
    '--user-data-dir=C:\Users\John Smith\AppData\Local\Temp\GoIM Print\edge-profile',
    '--print-to-pdf=C:\Users\John Smith\AppData\Local\Temp\打印 预览\out.pdf',
    'value "quoted" end\',
    ''
)
$samples | ForEach-Object { Format-WindowsCommandArgument $_ } | ConvertTo-Json -Compress
`
	scriptPath := filepath.Join(dir, "probe.ps1")
	helper := append([]byte{0xef, 0xbb, 0xbf}, []byte(probe)...)
	if err := os.WriteFile(scriptPath, helper, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe",
		"-NoLogo", "-NoProfile", "-NonInteractive", "-InputFormat", "None",
		"-ExecutionPolicy", "Bypass", "-File", scriptPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("powershell probe failed: %v\n%s", err, string(out))
	}
	got := strings.TrimSpace(string(out))
	if strings.Contains(got, "is not recognized") {
		t.Fatalf("unexpected PowerShell parse error: %s", got)
	}
	for _, want := range []string{
		`"--headless"`,
		`"\"--user-data-dir=C:\\Users\\John Smith\\AppData\\Local\\Temp\\GoIM Print\\edge-profile\""`,
		`"\"--print-to-pdf=C:\\Users\\John Smith\\AppData\\Local\\Temp\\打印 预览\\out.pdf\""`,
		`"\"value \\\"quoted\\\" end\\\\\""`,
		`"\"\""`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("formatted argument output missing %s\nfull output: %s", want, got)
		}
	}
}

func TestWindowsPrintScriptResolvesPrintServiceEvents(t *testing.T) {
	// Capture the exact GOIM_PRINT_DOC_PREFIX and GOIM_PRINT_SINCE produced by System.Status
	// for a real 32-hex GoIM print job ID, then verify New-PrintDocumentName + Event 372
	// match end-to-end while arbitrary user filenames are never leaked into DocumentName.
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
$xml308 = [xml]"<Event><UserData><DocumentPaused><Param1>42</Param1><Param2>$docReal</Param2><Param3>alice</Param3><Param4>HP Laser</Param4></DocumentPaused></UserData></Event>"
$xml310 = [xml]"<Event><UserData><DocumentDeleted><Param1>42</Param1><Param2>$docReal</Param2><Param3>alice</Param3><Param4>HP Laser</Param4></DocumentDeleted></UserData></Event>"
$xml372 = [xml]"<Event><UserData><PrintDocumentFailed><Param1>$docReal</Param1><Param2>alice</Param2><Param3>HP Laser</Param3><Param4>NT EMF</Param4><Param5>12345</Param5></PrintDocumentFailed></UserData></Event>"
$xml372WrongPrinter = [xml]"<Event><UserData><PrintDocumentFailed><Param1>$docReal</Param1><Param2>alice</Param2><Param3>Other Printer</Param3></PrintDocumentFailed></UserData></Event>"
$xml310WrongJob = [xml]'<Event><UserData><DocumentDeleted><Param1>99</Param1><Param2>Other</Param2><Param3>alice</Param3><Param4>HP Laser</Param4></DocumentDeleted></UserData></Event>'
$results = [ordered]@{
    sensitiveLeaked = ($docSensitive -like '*secret*' -or $docSensitive -like '*薪资*')
    e307 = Resolve-PrintServiceEventRecord 307 $xml307 'HP Laser' 42 $prefix
    e308 = Resolve-PrintServiceEventRecord 308 $xml308 'HP Laser' 42 $prefix
    e310 = Resolve-PrintServiceEventRecord 310 $xml310 'HP Laser' 42 $prefix
    e372 = Resolve-PrintServiceEventRecord 372 $xml372 'HP Laser' 42 $prefix
    e372WrongPrinter = Resolve-PrintServiceEventRecord 372 $xml372WrongPrinter 'HP Laser' 42 $prefix
    e310WrongJob = Resolve-PrintServiceEventRecord 310 $xml310WrongJob 'HP Laser' 42 $prefix
}
$results | ConvertTo-Json -Compress
`
	scriptPath := filepath.Join(dir, "events.ps1")
	helper := append([]byte{0xef, 0xbb, 0xbf}, []byte(probe)...)
	if err := os.WriteFile(scriptPath, helper, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe",
		"-NoLogo", "-NoProfile", "-NonInteractive", "-InputFormat", "None",
		"-ExecutionPolicy", "Bypass", "-File", scriptPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("powershell event probe failed: %v\n%s", err, string(out))
	}
	got := strings.TrimSpace(string(out))
	want := `{"sensitiveLeaked":false,"e307":"completed","e308":null,"e310":"failed","e372":"failed","e372WrongPrinter":null,"e310WrongJob":null}`
	if got != want {
		t.Fatalf("event resolution mismatch:\ngot:  %s\nwant: %s", got, want)
	}
}

func TestWindowsPrintScriptGuardsAndHelpers(t *testing.T) {
	for _, snippet := range []string{
		"PORTPROMPT|FILE",
		"StandardPrintController",
		"Format-WindowsCommandArgument",
		"System.Diagnostics.ProcessStartInfo",
		"taskkill.exe /T /F /PID",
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
}
