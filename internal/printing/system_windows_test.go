//go:build windows

package printing

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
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
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", scriptPath)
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

func TestWindowsPrintScriptGuardsAndHelpers(t *testing.T) {
	for _, snippet := range []string{
		"PORTPROMPT|FILE",
		"StandardPrintController",
		"Format-WindowsCommandArgument",
		"System.Diagnostics.ProcessStartInfo",
		"taskkill.exe /T /F /PID",
		"Get-PrintServiceEventOutcome",
		"Remove-TempDirectoryWithRetry",
	} {
		if !strings.Contains(windowsPrintHelper, snippet) {
			t.Fatalf("windows_print.ps1 missing expected guard/helper %q", snippet)
		}
	}
}
