package ipmsg

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func receiveDirStream(t *testing.T, stream []byte) (string, int, error) {
	t.Helper()
	server, client := net.Pipe()
	go func() {
		_, _ = server.Write(stream)
		_ = server.Close()
	}()
	defer client.Close()
	stage := t.TempDir()
	_, files, err := readDirectoryStream(context.Background(), client, stage, nil)
	return stage, files, err
}

// Entries whose names clean to the same file keep both copies, and Windows
// device names are written as ordinary files.
func TestDirectoryReceiveKeepsCollidingAndDeviceNames(t *testing.T) {
	var stream bytes.Buffer
	stream.Write(formatDirEntryHeader("root", 0, fileDir, 0, false))
	for _, entry := range []struct{ name, data string }{{"x/y", "first"}, {"y", "second"}, {"NUL", "device"}, {"com1.txt", "port"}} {
		stream.Write(formatDirEntryHeader(entry.name, int64(len(entry.data)), fileRegular, 0, false))
		stream.WriteString(entry.data)
	}
	stream.Write(formatDirEntryHeader(".", 0, fileRetParent, 0, false))

	stage, files, err := receiveDirStream(t, stream.Bytes())
	if err != nil || files != 4 {
		t.Fatalf("receive = %d files, %v", files, err)
	}
	entries, _ := os.ReadDir(stage)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	if want := []string{"_NUL", "_com1.txt", "y", "y (2)"}; !slices.Equal(names, want) {
		t.Fatalf("names = %q, want %q", names, want)
	}
	if got, _ := os.ReadFile(filepath.Join(stage, "y")); string(got) != "first" {
		t.Fatalf("first entry overwritten: %q", got)
	}
}

func TestDirectoryReceiveRejectsParentBeforeRoot(t *testing.T) {
	if _, _, err := receiveDirStream(t, formatDirEntryHeader(".", 0, fileRetParent, 0, false)); err == nil {
		t.Fatal("a stream starting with a parent entry was accepted as an empty folder")
	}
}

func TestDirectoryReceiveRejectsFileBeforeRoot(t *testing.T) {
	var stream bytes.Buffer
	stream.Write(formatDirEntryHeader("stray.txt", 2, fileRegular, 0, false))
	stream.WriteString("hi")
	stream.Write(formatDirEntryHeader("root", 0, fileDir, 0, false))
	stream.Write(formatDirEntryHeader(".", 0, fileRetParent, 0, false))
	if _, _, err := receiveDirStream(t, stream.Bytes()); err == nil {
		t.Fatal("a stream with a file entry before the root folder was accepted")
	}
}
