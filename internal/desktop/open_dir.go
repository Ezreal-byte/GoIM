package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// openDirectoryFunc opens a local directory in the system file manager.
// Overridable in tests so headless test suites never spawn external windows.
var openDirectoryFunc = defaultOpenDirectory

func defaultOpenDirectory(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("无法解析文件夹路径: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return errors.New("目标路径不是有效的文件夹")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", abs)
	case "darwin":
		cmd = exec.Command("open", "--", abs)
	default:
		cmd = exec.Command("xdg-open", abs)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法打开文件夹: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
