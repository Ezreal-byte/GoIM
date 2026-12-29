package core

import (
	"slices"
	"testing"

	"goim/internal/domain"
)

func TestTitlebarActionOrderPersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	n := testNodeAt(t, "titlebar-order", dir)
	custom := []string{
		domain.TitlebarActionSettings,
		domain.TitlebarActionTheme,
		domain.TitlebarActionConnect,
		"unknown-key",
		domain.TitlebarActionTheme, // duplicate
	}
	if err := n.execute(domain.Command{Kind: domain.SetSetting, Setting: "titlebar_action_order", IDs: custom}); err != nil {
		t.Fatalf("set titlebar_action_order failed: %v", err)
	}
	if got := n.Snapshot().Notice; got != "" {
		t.Fatalf("titlebar_action_order should not pop a saved toast notice, got %q", got)
	}
	if err := n.execute(domain.Command{Kind: domain.SetSetting, Setting: "titlebar_action_order", Value: " settings , theme , connect "}); err != nil {
		t.Fatalf("set titlebar_action_order via CSV failed: %v", err)
	}
	want := []string{
		domain.TitlebarActionSettings,
		domain.TitlebarActionTheme,
		domain.TitlebarActionConnect,
		domain.TitlebarActionCreate,
		domain.TitlebarActionLock,
		domain.TitlebarActionPin,
		domain.TitlebarActionGitHub,
	}
	if got := n.Snapshot().Settings.TitlebarActionOrder; !slices.Equal(got, want) {
		t.Fatalf("live order = %v, want %v", got, want)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := testNodeAt(t, "titlebar-order", dir)
	if got := reopened.Snapshot().Settings.TitlebarActionOrder; !slices.Equal(got, want) {
		t.Fatalf("reopened order = %v, want %v", got, want)
	}
}
