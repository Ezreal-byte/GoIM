package ipmsg

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestAnswerWindowGrowsWithOnlinePeersAndIsCapped(t *testing.T) {
	for _, test := range []struct {
		online int
		want   time.Duration
	}{{0, 2 * time.Second}, {99, 2 * time.Second}, {250, 4 * time.Second}, {5000, 8 * time.Second}} {
		if got := answerWindow(test.online); got != test.want {
			t.Fatalf("answerWindow(%d) = %v, want %v", test.online, got, test.want)
		}
	}
}

func TestHostFieldKeepsCharactersWhole(t *testing.T) {
	long := strings.Repeat("a", 63) + "研发部电脑"
	got := hostField(long)
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != maxHostField || !strings.HasSuffix(got, "研") {
		t.Fatalf("hostField cut %q to %q", long, got)
	}
	if got := hostField("  office:pc  "); got != "office；pc" {
		t.Fatalf("short host changed: %q", got)
	}
	if got := hostField(""); got != "unknown" {
		t.Fatalf("empty host: %q", got)
	}
}
