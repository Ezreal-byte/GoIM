package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestartRetainsOptionsAndResolvesDirectories(t *testing.T) {
	type options struct {
		data, downloads, name string
		noDiscovery           bool
	}
	parse := func(args []string) (*flag.FlagSet, options) {
		t.Helper()
		var o options
		f := flag.NewFlagSet("goim", flag.ContinueOnError)
		f.StringVar(&o.data, "data-dir", "", "")
		f.StringVar(&o.downloads, "download-dir", "", "")
		f.StringVar(&o.name, "name", "", "")
		f.BoolVar(&o.noDiscovery, "no-discovery", false, "")
		if err := f.Parse(args); err != nil {
			t.Fatal(err)
		}
		return f, o
	}
	original, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(original)
	f, _ := parse([]string{"--data-dir", "测试 数据", "--download-dir=received", "--name=GoIM & friends", "--no-discovery"})
	restart, err := restartArguments(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	_, got := parse(restart)
	want := options{
		data: filepath.Join(original, "测试 数据"), downloads: filepath.Join(original, "received"),
		name: "GoIM & friends", noDiscovery: true,
	}
	if got != want {
		t.Fatalf("relaunch options = %+v, want %+v", got, want)
	}
}

func TestApplySoftwareRenderingPrecedence(t *testing.T) {
	t.Run("flag forces software rendering over env", func(t *testing.T) {
		t.Setenv("VIVA_SOFTWARE_RENDERING", "0")
		applySoftwareRendering(true, false)
		if got := os.Getenv("VIVA_SOFTWARE_RENDERING"); got != "1" {
			t.Fatalf("VIVA_SOFTWARE_RENDERING = %q, want 1", got)
		}
	})

	t.Run("disabled setting enables software rendering when env unset", func(t *testing.T) {
		t.Setenv("VIVA_SOFTWARE_RENDERING", "")
		_ = os.Unsetenv("VIVA_SOFTWARE_RENDERING")
		applySoftwareRendering(false, true)
		if got := os.Getenv("VIVA_SOFTWARE_RENDERING"); got != "1" {
			t.Fatalf("VIVA_SOFTWARE_RENDERING = %q, want 1", got)
		}
	})

	t.Run("explicit env zero overrides persisted setting", func(t *testing.T) {
		t.Setenv("VIVA_SOFTWARE_RENDERING", "0")
		applySoftwareRendering(false, true)
		if got := os.Getenv("VIVA_SOFTWARE_RENDERING"); got != "0" {
			t.Fatalf("VIVA_SOFTWARE_RENDERING = %q, want 0", got)
		}
	})

	t.Run("default keeps env unset", func(t *testing.T) {
		t.Setenv("VIVA_SOFTWARE_RENDERING", "")
		_ = os.Unsetenv("VIVA_SOFTWARE_RENDERING")
		applySoftwareRendering(false, false)
		if _, set := os.LookupEnv("VIVA_SOFTWARE_RENDERING"); set {
			t.Fatal("VIVA_SOFTWARE_RENDERING unexpectedly set")
		}
	})
}

func TestDesktopEntryExposesSoftwareRenderingAction(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "internal", "brand", "assets", "goim.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"Actions=software-rendering;",
		"[Desktop Action software-rendering]",
		"Exec=GoIM --software-rendering",
		"Name[zh_CN]=使用软件渲染启动（兼容模式）",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("goim.desktop missing %q:\n%s", want, text)
		}
	}

	compat, err := os.ReadFile(filepath.Join("..", "..", "internal", "brand", "assets", "goim-software.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	compatText := string(compat)
	for _, want := range []string{
		"Name=GoIM (Compatibility Mode)",
		"Name[zh_CN]=GoIM（兼容模式）",
		"Exec=GoIM --software-rendering",
		"Icon=goim",
	} {
		if !strings.Contains(compatText, want) {
			t.Fatalf("goim-software.desktop missing %q:\n%s", want, compatText)
		}
	}
	if strings.Contains(compatText, "StartupWMClass=") {
		t.Fatalf("goim-software.desktop must not claim primary StartupWMClass:\n%s", compatText)
	}
}
