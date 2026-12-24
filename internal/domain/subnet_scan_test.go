package domain

import (
	"fmt"
	"testing"
)

func TestParseSubnetScanFormatsAndValidation(t *testing.T) {
	r, err := ParseSubnetScanLine("172.16.10.1 - 172.16.10.254")
	if err != nil || r.Start != "172.16.10.1" || r.End != "172.16.10.254" || r.Count() != 254 {
		t.Fatalf("range parse = %+v, %v", r, err)
	}

	cidr, err := ParseSubnetScanLine("192.168.2.0/24")
	if err != nil || cidr.Start != "192.168.2.1" || cidr.End != "192.168.2.254" || cidr.Count() != 254 {
		t.Fatalf("cidr parse = %+v, %v", cidr, err)
	}

	single, err := ParseSubnetScanLine("10.0.5.88")
	if err != nil || single.Start != "10.0.5.88" || single.End != "10.0.5.88" || single.Count() != 1 || single.Label() != "10.0.5.88" {
		t.Fatalf("single parse = %+v, %v", single, err)
	}

	// Reject public, reversed, oversized, and invalid ranges.
	for _, bad := range []string{
		"8.8.8.1 - 8.8.8.10",
		"192.168.255.200 - 192.169.0.50",
		"169.254.1.1 - 169.254.1.10",
		"1.1.1.0/24",
		"172.16.10.20 - 172.16.10.10",
		"10.0.0.0/16",
		"192.168.1.1 - 192.168.10.254",
		"not-an-ip",
	} {
		if _, err := ParseSubnetScanLine(bad); err == nil {
			t.Fatalf("ParseSubnetScanLine(%q) unexpectedly succeeded", bad)
		}
	}
}

func TestSubnetScanConfigNormalizeDedupeAndExpand(t *testing.T) {
	ranges, err := ParseSubnetScanText("# FeiQ export\n172.16.10.1 - 172.16.10.3\n172.16.10.2 - 172.16.10.4\n172.16.10.1 - 172.16.10.3\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(ranges) != 2 {
		t.Fatalf("len(ranges) = %d, want 2", len(ranges))
	}
	cfg, err := (SubnetScanConfig{
		Enabled: true,
		Ranges:  ranges,
	}).Normalized()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BatchSize != DefaultSubnetScanBatchSize || cfg.IntervalSeconds != DefaultSubnetScanIntervalSeconds {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	ips := cfg.ExpandIPs()
	if len(ips) != 4 || ips[0].String() != "172.16.10.1" || ips[3].String() != "172.16.10.4" {
		t.Fatalf("expanded IPs = %v", ips)
	}

	// Total cap (4096) enforced across multiple /24s.
	var tooMany []SubnetScanRange
	for i := 0; i < 17; i++ {
		r, err := ParseSubnetScanLine(fmt.Sprintf("10.10.%d.0/24", i))
		if err != nil {
			t.Fatal(err)
		}
		tooMany = append(tooMany, r)
	}
	if _, err := (SubnetScanConfig{Enabled: true, Ranges: tooMany}).Normalized(); err == nil {
		t.Fatal("expected total IP cap error for 17 /24 subnets")
	}
}
