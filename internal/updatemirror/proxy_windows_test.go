//go:build windows

package updatemirror

import (
	"net/url"
	"testing"
)

func TestManualWindowsProxyParsing(t *testing.T) {
	u, _ := url.Parse("https://github.com/Ezreal-byte/GoIM/releases/download/v0.3.4/goim-update.json")

	// Single address (Clash / V2Ray default format)
	if p := manualWindowsProxy(u, "127.0.0.1:7890", "localhost;127.*;<local>"); p == nil || p.String() != "http://127.0.0.1:7890" {
		t.Fatalf("single address proxy = %v, want http://127.0.0.1:7890", p)
	}
	// Per-scheme mapping
	if p := manualWindowsProxy(u, "http=127.0.0.1:7890;https=127.0.0.1:7891", "<local>"); p == nil || p.String() != "http://127.0.0.1:7891" {
		t.Fatalf("per-scheme proxy = %v, want http://127.0.0.1:7891", p)
	}
	// Socks-only mapping fallback
	if p := manualWindowsProxy(u, "socks=127.0.0.1:7892", "<local>"); p == nil || p.String() != "socks5://127.0.0.1:7892" {
		t.Fatalf("socks fallback proxy = %v, want socks5://127.0.0.1:7892", p)
	}
	// Bypass match
	if p := manualWindowsProxy(u, "127.0.0.1:7890", "*.local;github.com"); p != nil {
		t.Fatalf("bypassed host returned proxy %v", p)
	}
}
