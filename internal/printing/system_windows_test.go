//go:build windows

package printing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

func TestWindowsPrintScriptRejectsInteractiveFilePort(t *testing.T) {
	if !strings.Contains(windowsPrintHelper, "PORTPROMPT|FILE") {
		t.Fatal("windows_print.ps1 missing interactive file-port preflight guard")
	}
	if !strings.Contains(windowsPrintHelper, "StandardPrintController") {
		t.Fatal("windows_print.ps1 missing StandardPrintController")
	}
}
