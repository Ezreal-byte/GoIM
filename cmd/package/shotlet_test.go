package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"goim/internal/shotlet"
)

func TestShotletBundleStagesThePackagedLayout(t *testing.T) {
	if shotlet.HelperPath(filepath.Join(t.TempDir(), "GoIM")) == "" {
		t.Skip("Shotlet is unsupported on this platform")
	}
	bundle := filepath.Join(t.TempDir(), "shotlet-bundle")
	builtHelper := shotlet.HelperPath(shotletBundleExecutable(bundle))
	builtPayload := shotletPayload(builtHelper)
	files := map[string]string{
		builtHelper: "helper",
		filepath.Join(builtPayload, "resources", "theme.json"):         "resource",
		filepath.Join(bundle, "licenses", "shotlet", "Apache-2.0.txt"): "license",
	}
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(builtHelper, 0o755); err != nil {
		t.Fatal(err)
	}

	staging := t.TempDir()
	executable := filepath.Join(staging, "GoIM")
	if runtime.GOOS == "darwin" {
		executable = filepath.Join(staging, "GoIM.app", "Contents", "MacOS", "GoIM")
	}
	helper := shotlet.HelperPath(executable)
	licenses := filepath.Join(staging, "licenses", "shotlet")
	if err := copyShotletBundle(bundle, executable, helper, licenses); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		helper: "helper",
		filepath.Join(shotletPayload(helper), "resources", "theme.json"): "resource",
		filepath.Join(licenses, "Apache-2.0.txt"):                        "license",
	} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != content {
			t.Fatalf("%s = %q, %v; want %q", path, data, err, content)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(helper)
		if err != nil || info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("staged helper must stay executable: %v %v", info.Mode(), err)
		}
	}
}
