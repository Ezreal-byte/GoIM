package selfupdate

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	windowsUninstallKey    = `Software\Microsoft\Windows\CurrentVersion\Uninstall\` + AppID
	windowsMSIInstallerKey = `Software\dev.goim.desktop\Installer`
	maxBuildInfoBytes      = 1 << 20
)

type windowsInstallEnv struct {
	userUninstallDir    string
	machineUninstallDir string
	machineInstallerDir string
	programFiles        []string
	systemRoots         []string
	scoopRoots          []string
	regularFile         func(string) bool
	writable            func(string) bool
	windowsBuildInfo    func(string) bool
}

func detectInstall(exe string) Kind {
	return detectWindowsInstall(exe, systemWindowsInstallEnv())
}

func systemWindowsInstallEnv() windowsInstallEnv {
	var programFiles []string
	for _, folder := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
		if root := strings.TrimSpace(os.Getenv(folder)); root != "" {
			programFiles = append(programFiles, root)
		}
	}
	var systemRoots []string
	for _, folder := range []string{"SystemRoot", "WINDIR"} {
		if root := strings.TrimSpace(os.Getenv(folder)); root != "" {
			systemRoots = append(systemRoots, root)
		}
	}
	var scoopRoots []string
	for _, folder := range []string{"SCOOP", "SCOOP_GLOBAL"} {
		if root := strings.TrimSpace(os.Getenv(folder)); root != "" {
			scoopRoots = append(scoopRoots, root)
		}
	}
	if programData := strings.TrimSpace(os.Getenv("ProgramData")); programData != "" {
		scoopRoots = append(scoopRoots, filepath.Join(programData, "scoop"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		scoopRoots = append(scoopRoots, filepath.Join(home, "scoop"))
	}
	return windowsInstallEnv{
		userUninstallDir:    readWindowsInstallLocation(registry.CURRENT_USER, windowsUninstallKey),
		machineUninstallDir: readWindowsInstallLocation(registry.LOCAL_MACHINE, windowsUninstallKey),
		machineInstallerDir: readWindowsInstallLocation(registry.LOCAL_MACHINE, windowsMSIInstallerKey),
		programFiles:        programFiles,
		systemRoots:         systemRoots,
		scoopRoots:          scoopRoots,
		regularFile:         regularFile,
		writable:            parentWritable,
		windowsBuildInfo:    isWindowsBuildInfoFile,
	}
}

func detectWindowsInstall(exe string, env windowsInstallEnv) Kind {
	if !strings.EqualFold(filepath.Base(exe), "GoIM.exe") {
		return Unknown
	}
	dir := filepath.Clean(filepath.Dir(exe))
	hasUninstaller := env.regularFile != nil && env.regularFile(filepath.Join(dir, "Uninstall.exe"))
	if sameWindowsPath(env.userUninstallDir, dir) && hasUninstaller {
		if env.writable != nil && env.writable(dir) {
			return WindowsSetup
		}
		return Unknown
	}
	if sameWindowsPath(env.machineInstallerDir, dir) || sameWindowsPath(env.machineUninstallDir, dir) {
		return WindowsMSI
	}
	for _, root := range env.programFiles {
		if pathUnderWindows(dir, root) {
			return WindowsMSI
		}
	}
	for _, root := range env.systemRoots {
		if pathUnderWindows(dir, root) {
			return Unknown
		}
	}
	if !hasUninstaller && !sameWindowsPath(env.userUninstallDir, dir) &&
		env.regularFile != nil && env.regularFile(filepath.Join(dir, "goim-snip.exe")) &&
		env.windowsBuildInfo != nil && env.windowsBuildInfo(filepath.Join(dir, "build-info.json")) {
		if isScoopManaged(dir, env) || env.writable == nil || !env.writable(dir) {
			return windowsZIPManual
		}
		return WindowsZIP
	}
	return Unknown
}

func isScoopManaged(dir string, env windowsInstallEnv) bool {
	for _, root := range env.scoopRoots {
		if pathUnderWindows(dir, root) {
			return true
		}
	}
	if env.regularFile != nil {
		if env.regularFile(filepath.Join(dir, "install.json")) || env.regularFile(filepath.Join(dir, "manifest.json")) {
			return true
		}
	}
	return false
}

func sameWindowsPath(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func pathUnderWindows(path, root string) bool {
	path, root = strings.TrimSpace(path), strings.TrimSpace(root)
	if path == "" || root == "" {
		return false
	}
	cleanPath := strings.ToLower(filepath.Clean(path))
	cleanRoot := strings.ToLower(filepath.Clean(root))
	rel, err := filepath.Rel(cleanRoot, cleanPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func readWindowsInstallLocation(root registry.Key, name string) string {
	key, err := registry.OpenKey(root, name, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer key.Close()
	path, _, err := key.GetStringValue("InstallLocation")
	if err != nil || !filepath.IsAbs(path) {
		return ""
	}
	actual, err := filepath.EvalSymlinks(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.Clean(actual)
}

func isWindowsBuildInfoFile(path string) bool {
	if !regularFile(path) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBuildInfoBytes+1))
	if err != nil || len(data) > maxBuildInfoBytes {
		return false
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var info struct {
		OS string `json:"os"`
	}
	return json.Unmarshal(data, &info) == nil && strings.EqualFold(strings.TrimSpace(info.OS), "windows")
}
