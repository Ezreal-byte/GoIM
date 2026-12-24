package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"goim/internal/shotlet"
)

// shotletBundleExecutable is where GoIM sits relative to a standalone Shotlet
// bundle directory, so the helper keeps its packaged layout inside that bundle.
func shotletBundleExecutable(dir string) string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(dir, "GoIM.exe")
	case "darwin":
		return filepath.Join(dir, "MacOS", "GoIM")
	default:
		return filepath.Join(dir, "GoIM")
	}
}

// shotletPayload is the directory holding the helper and its resources: the
// helper application bundle on macOS, the helper directory elsewhere.
func shotletPayload(helper string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Clean(filepath.Join(helper, "..", "..", ".."))
	}
	return filepath.Dir(helper)
}

func stageShotlet(staging, goExecutable string) error {
	helper := shotlet.HelperPath(goExecutable)
	if helper == "" {
		return nil
	}
	helper, err := filepath.Abs(helper)
	if err != nil {
		return err
	}
	licenses, err := filepath.Abs(filepath.Join(staging, "licenses", "shotlet"))
	if err != nil {
		return err
	}
	if bundle := os.Getenv("GOIM_SHOTLET_BUNDLE"); bundle != "" {
		if err := copyShotletBundle(bundle, goExecutable, helper, licenses); err != nil {
			return fmt.Errorf("stage the Shotlet helper from GOIM_SHOTLET_BUNDLE: %w", err)
		}
		if runtime.GOOS == "darwin" {
			if err := run("codesign", "--verify", "--strict", shotletPayload(helper)); err != nil {
				return err
			}
		}
	} else if err := run("cmake", "-DGOIM_SHOTLET_ARCH="+runtime.GOARCH,
		"-DGOIM_SHOTLET_HELPER="+filepath.ToSlash(helper),
		"-DGOIM_SHOTLET_LICENSES="+filepath.ToSlash(licenses),
		"-P", "packaging/shotlet.cmake"); err != nil {
		return fmt.Errorf("build Shotlet capture helper with CMake and the native C++ toolchain: %w", err)
	}
	if err := verifyArchitecture(helper); err != nil {
		return err
	}
	if targetArch() == runtime.GOARCH {
		if err := shotlet.SelfTest(helper); err != nil {
			return fmt.Errorf("verify staged Shotlet capture helper: %w", err)
		}
	}
	fmt.Println("Verified Shotlet capture helper:", helper)
	return nil
}

// copyShotletBundle stages a helper built earlier with --stage-shotlet.
func copyShotletBundle(bundle, goExecutable, helper, licenses string) error {
	executableDir, err := filepath.Abs(filepath.Dir(goExecutable))
	if err != nil {
		return err
	}
	payload := shotletPayload(helper)
	relative, err := filepath.Rel(executableDir, payload)
	if err != nil {
		return err
	}
	source := filepath.Join(filepath.Dir(shotletBundleExecutable(bundle)), relative)
	if err := copyTree(source, payload); err != nil {
		return err
	}
	return copyTree(filepath.Join(bundle, "licenses", "shotlet"), licenses)
}

// copyTree copies regular files and keeps their permission bits.
func copyTree(source, dest string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", source)
	}
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("non-regular entry: %s", path)
		}
		return copyRegularFile(path, target, info.Mode().Perm()&^0o022)
	})
}

func copyRegularFile(source, dest string, mode fs.FileMode) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	return os.Chmod(dest, mode)
}
