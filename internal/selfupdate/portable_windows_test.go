//go:build windows

package selfupdate

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vivaui/viva/update"
)

func TestDetectWindowsInstallMatrix(t *testing.T) {
	has := func(files ...string) func(string) bool {
		set := make(map[string]bool, len(files))
		for _, f := range files {
			set[strings.ToLower(filepath.Clean(f))] = true
		}
		return func(path string) bool {
			return set[strings.ToLower(filepath.Clean(path))]
		}
	}
	yes := func(string) bool { return true }
	no := func(string) bool { return false }

	baseEnv := windowsInstallEnv{
		programFiles: []string{`C:\Program Files`, `C:\Program Files (x86)`},
		systemRoots:  []string{`C:\Windows`},
		scoopRoots:   []string{`C:\Users\alice\scoop`, `C:\ProgramData\scoop`},
		writable:     yes,
	}

	cases := []struct {
		name string
		exe  string
		env  func() windowsInstallEnv
		want Kind
	}{
		{
			name: "registered writable setup",
			exe:  `C:\Users\alice\AppData\Local\Programs\GoIM\GoIM.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.userUninstallDir = `C:\Users\alice\AppData\Local\Programs\GoIM`
				e.regularFile = has(`C:\Users\alice\AppData\Local\Programs\GoIM\Uninstall.exe`, `C:\Users\alice\AppData\Local\Programs\GoIM\goim-snip.exe`)
				e.windowsBuildInfo = yes
				return e
			},
			want: WindowsSetup,
		},
		{
			name: "registered read-only setup falls back to unknown",
			exe:  `C:\Users\alice\AppData\Local\Programs\GoIM\GoIM.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.userUninstallDir = `C:\Users\alice\AppData\Local\Programs\GoIM`
				e.regularFile = has(`C:\Users\alice\AppData\Local\Programs\GoIM\Uninstall.exe`)
				e.writable = no
				return e
			},
			want: Unknown,
		},
		{
			name: "moved setup folder with Uninstall.exe is not treated as portable",
			exe:  `D:\Moved\GoIM\GoIM.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.regularFile = has(`D:\Moved\GoIM\Uninstall.exe`, `D:\Moved\GoIM\goim-snip.exe`)
				e.windowsBuildInfo = yes
				return e
			},
			want: Unknown,
		},
		{
			name: "writable portable zip folder",
			exe:  `D:\Tools\GoIM\GoIM.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.regularFile = has(`D:\Tools\GoIM\goim-snip.exe`, `D:\Tools\GoIM\build-info.json`)
				e.windowsBuildInfo = has(`D:\Tools\GoIM\build-info.json`)
				return e
			},
			want: WindowsZIP,
		},
		{
			name: "read-only portable zip folder falls back to manual zip",
			exe:  `Z:\ReadOnlyShare\GoIM\GoIM.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.regularFile = has(`Z:\ReadOnlyShare\GoIM\goim-snip.exe`, `Z:\ReadOnlyShare\GoIM\build-info.json`)
				e.windowsBuildInfo = has(`Z:\ReadOnlyShare\GoIM\build-info.json`)
				e.writable = no
				return e
			},
			want: windowsZIPManual,
		},
		{
			name: "scoop root portable folder falls back to manual zip",
			exe:  `C:\Users\alice\scoop\apps\goim\current\GoIM.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.regularFile = has(`C:\Users\alice\scoop\apps\goim\current\goim-snip.exe`, `C:\Users\alice\scoop\apps\goim\current\build-info.json`)
				e.windowsBuildInfo = has(`C:\Users\alice\scoop\apps\goim\current\build-info.json`)
				return e
			},
			want: windowsZIPManual,
		},
		{
			name: "folder with scoop manifest.json falls back to manual zip",
			exe:  `D:\Apps\GoIM\GoIM.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.regularFile = has(`D:\Apps\GoIM\goim-snip.exe`, `D:\Apps\GoIM\build-info.json`, `D:\Apps\GoIM\manifest.json`)
				e.windowsBuildInfo = has(`D:\Apps\GoIM\build-info.json`)
				return e
			},
			want: windowsZIPManual,
		},
		{
			name: "subfolder under Program Files is MSI/system",
			exe:  `C:\Program Files\Custom\GoIM\GoIM.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.regularFile = has(`C:\Program Files\Custom\GoIM\goim-snip.exe`, `C:\Program Files\Custom\GoIM\build-info.json`)
				e.windowsBuildInfo = has(`C:\Program Files\Custom\GoIM\build-info.json`)
				return e
			},
			want: WindowsMSI,
		},
		{
			name: "subfolder under Windows system root is unknown",
			exe:  `C:\Windows\Temp\GoIM\GoIM.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.regularFile = has(`C:\Windows\Temp\GoIM\goim-snip.exe`, `C:\Windows\Temp\GoIM\build-info.json`)
				e.windowsBuildInfo = has(`C:\Windows\Temp\GoIM\build-info.json`)
				return e
			},
			want: Unknown,
		},
		{
			name: "non-windows build-info.json is rejected",
			exe:  `D:\Tools\GoIM\GoIM.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.regularFile = has(`D:\Tools\GoIM\goim-snip.exe`, `D:\Tools\GoIM\build-info.json`)
				e.windowsBuildInfo = no
				return e
			},
			want: Unknown,
		},
		{
			name: "renamed executable is rejected",
			exe:  `D:\Tools\GoIM\GoIM-dev.exe`,
			env: func() windowsInstallEnv {
				e := baseEnv
				e.regularFile = has(`D:\Tools\GoIM\goim-snip.exe`, `D:\Tools\GoIM\build-info.json`)
				e.windowsBuildInfo = has(`D:\Tools\GoIM\build-info.json`)
				return e
			},
			want: Unknown,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := detectWindowsInstall(tc.exe, tc.env()); got != tc.want {
				t.Fatalf("detectWindowsInstall(%q) = %v, want %v", tc.exe, got, tc.want)
			}
		})
	}
}

func makeMinimalPE(machine uint16) []byte {
	// Minimal valid PE/COFF header accepted by debug/pe.Open.
	buf := make([]byte, 0x80+4+20)
	buf[0] = 'M'
	buf[1] = 'Z'
	binary.LittleEndian.PutUint32(buf[0x3c:], 0x80)
	copy(buf[0x80:], []byte{'P', 'E', 0, 0})
	binary.LittleEndian.PutUint16(buf[0x80+4:], machine)
	return buf
}

func writeTestZIP(t *testing.T, entries []struct {
	name string
	data []byte
	mode os.FileMode
}) (string, int64, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "portable.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, entry := range entries {
		hdr := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		if entry.mode != 0 {
			hdr.SetMode(entry.mode)
		}
		w, err := z.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if len(entry.data) > 0 {
			if _, err := w.Write(entry.data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return path, int64(len(raw)), hex.EncodeToString(sum[:])
}

func TestVerifyAndExtractPortableZIP(t *testing.T) {
	arch := runtime.GOARCH
	machine, err := expectedPEMachine(arch)
	if err != nil {
		t.Fatal(err)
	}
	otherMachine := uint16(0xaa64)
	if machine == otherMachine {
		otherMachine = 0x8664
	}
	validPE := makeMinimalPE(machine)
	wrongPE := makeMinimalPE(otherMachine)
	root := AssetName("0.3.5", "windows", arch, "")
	validInfo := []byte(`{"version":"0.3.5","os":"windows","arch":"` + arch + `"}`)

	t.Run("valid portable archive passes", func(t *testing.T) {
		zipPath, size, digest := writeTestZIP(t, []struct {
			name string
			data []byte
			mode os.FileMode
		}{
			{name: root + "/GoIM.exe", data: validPE},
			{name: root + "/goim-snip.exe", data: validPE},
			{name: root + "/shotlet/", mode: os.ModeDir | 0o755},
			{name: root + "/shotlet/shotlet-capture.exe", data: validPE},
			{name: root + "/build-info.json", data: validInfo},
		})
		if err := verifyPortableArtifact(zipPath, update.Asset{Size: size, SHA256: digest}); err != nil {
			t.Fatalf("verifyPortableArtifact: %v", err)
		}
		payloadDir, err := extractPortableZIP(zipPath, t.TempDir(), "0.3.5", arch)
		if err != nil {
			t.Fatalf("extractPortableZIP: %v", err)
		}
		if err := verifyPortablePayload(payloadDir, "0.3.5", arch); err != nil {
			t.Fatalf("verifyPortablePayload: %v", err)
		}
	})

	t.Run("tampered artifact fails checksum", func(t *testing.T) {
		zipPath, size, _ := writeTestZIP(t, []struct {
			name string
			data []byte
			mode os.FileMode
		}{{name: root + "/GoIM.exe", data: validPE}})
		err := verifyPortableArtifact(zipPath, update.Asset{Size: size, SHA256: strings.Repeat("0", 64)})
		if !errors.Is(err, update.ErrChecksum) {
			t.Fatalf("err = %v, want ErrChecksum", err)
		}
	})

	t.Run("path traversal is rejected", func(t *testing.T) {
		zipPath, _, _ := writeTestZIP(t, []struct {
			name string
			data []byte
			mode os.FileMode
		}{{name: root + "/../evil.exe", data: validPE}})
		if _, err := extractPortableZIP(zipPath, t.TempDir(), "0.3.5", arch); !errors.Is(err, update.ErrUnsafeArchive) {
			t.Fatalf("err = %v, want ErrUnsafeArchive", err)
		}
	})

	t.Run("case-insensitive duplicate entry is rejected", func(t *testing.T) {
		zipPath, _, _ := writeTestZIP(t, []struct {
			name string
			data []byte
			mode os.FileMode
		}{
			{name: root + "/GoIM.exe", data: validPE},
			{name: root + "/goim.exe", data: validPE},
		})
		if _, err := extractPortableZIP(zipPath, t.TempDir(), "0.3.5", arch); !errors.Is(err, update.ErrUnsafeArchive) {
			t.Fatalf("err = %v, want ErrUnsafeArchive", err)
		}
	})

	t.Run("Uninstall.exe inside portable archive is rejected", func(t *testing.T) {
		zipPath, _, _ := writeTestZIP(t, []struct {
			name string
			data []byte
			mode os.FileMode
		}{
			{name: root + "/GoIM.exe", data: validPE},
			{name: root + "/Uninstall.exe", data: validPE},
		})
		if _, err := extractPortableZIP(zipPath, t.TempDir(), "0.3.5", arch); !errors.Is(err, update.ErrUnsafeArchive) {
			t.Fatalf("err = %v, want ErrUnsafeArchive", err)
		}
	})

	t.Run("symlink entry is rejected", func(t *testing.T) {
		zipPath, _, _ := writeTestZIP(t, []struct {
			name string
			data []byte
			mode os.FileMode
		}{{name: root + "/GoIM.exe", data: []byte("target"), mode: os.ModeSymlink | 0o777}})
		if _, err := extractPortableZIP(zipPath, t.TempDir(), "0.3.5", arch); !errors.Is(err, update.ErrUnsafeArchive) {
			t.Fatalf("err = %v, want ErrUnsafeArchive", err)
		}
	})

	t.Run("wrong top-level folder is rejected", func(t *testing.T) {
		zipPath, _, _ := writeTestZIP(t, []struct {
			name string
			data []byte
			mode os.FileMode
		}{{name: "GoIM_0.3.4_windows_" + arch + "/GoIM.exe", data: validPE}})
		if _, err := extractPortableZIP(zipPath, t.TempDir(), "0.3.5", arch); !errors.Is(err, update.ErrManifest) {
			t.Fatalf("err = %v, want ErrManifest", err)
		}
	})

	t.Run("build-info version mismatch is rejected", func(t *testing.T) {
		zipPath, _, _ := writeTestZIP(t, []struct {
			name string
			data []byte
			mode os.FileMode
		}{
			{name: root + "/GoIM.exe", data: validPE},
			{name: root + "/goim-snip.exe", data: validPE},
			{name: root + "/build-info.json", data: []byte(`{"version":"0.3.4","os":"windows","arch":"` + arch + `"}`)},
		})
		payloadDir, err := extractPortableZIP(zipPath, t.TempDir(), "0.3.5", arch)
		if err != nil {
			t.Fatal(err)
		}
		if err := verifyPortablePayload(payloadDir, "0.3.5", arch); !errors.Is(err, update.ErrManifest) {
			t.Fatalf("err = %v, want ErrManifest", err)
		}
	})

	t.Run("wrong PE architecture is rejected", func(t *testing.T) {
		zipPath, _, _ := writeTestZIP(t, []struct {
			name string
			data []byte
			mode os.FileMode
		}{
			{name: root + "/GoIM.exe", data: validPE},
			{name: root + "/goim-snip.exe", data: wrongPE},
			{name: root + "/build-info.json", data: validInfo},
		})
		payloadDir, err := extractPortableZIP(zipPath, t.TempDir(), "0.3.5", arch)
		if err != nil {
			t.Fatal(err)
		}
		if err := verifyPortablePayload(payloadDir, "0.3.5", arch); !errors.Is(err, update.ErrManifest) {
			t.Fatalf("err = %v, want ErrManifest", err)
		}
	})
}

func TestIsWindowsBuildInfoFileAcceptsUTF8BOM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "build-info.json")
	bomJSON := append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"version":"0.3.3","os":"windows","arch":"amd64"}`)...)
	if err := os.WriteFile(path, bomJSON, 0644); err != nil {
		t.Fatal(err)
	}
	if !isWindowsBuildInfoFile(path) {
		t.Fatal("UTF-8 BOM build-info.json should be recognized as Windows portable build info")
	}
}
