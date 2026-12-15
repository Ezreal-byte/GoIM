package filemove

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

var (
	renameNoReplace = func(source, destination string) error {
		return unix.Renameat2(unix.AT_FDCWD, source, unix.AT_FDCWD, destination, unix.RENAME_NOREPLACE)
	}
	linkFile = func(source, destination string) error {
		return unix.Linkat(unix.AT_FDCWD, source, unix.AT_FDCWD, destination, 0)
	}
)

// Exclusive publishes a complete file or directory without replacing an existing path.
func Exclusive(source, destination string) error {
	err := renameNoReplace(source, destination)
	if err == nil || !unsupportedNoReplace(err) {
		return err
	}
	return exclusiveFallback(source, destination)
}

func unsupportedNoReplace(err error) bool {
	return errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EOPNOTSUPP)
}

func unsupportedLink(err error) bool {
	return errors.Is(err, unix.EPERM) || errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EINVAL) ||
		errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EMLINK) || errors.Is(err, unix.EACCES)
}

func exclusiveFallback(source, destination string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		err = linkFile(source, destination)
		if err == nil {
			// The destination is published once the link exists. A source
			// that cannot be removed is only a leftover stage entry; an error
			// here would make the caller treat a published file as failed.
			_ = os.Remove(source)
			return nil
		}
		if !unsupportedLink(err) {
			return err
		}
	}
	// Directories and filesystems without hardlink support (such as FAT/exFAT,
	// NTFS-3G, FUSE, CIFS, eCryptfs, or 9p mounts) check absence then rename.
	if _, err := os.Lstat(destination); err == nil {
		return unix.EEXIST
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(source, destination)
}
