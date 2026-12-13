package folder

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/crate-docs/crate/internal/store"
)

// MountHint is shown with path errors so a missing or unreadable mount is
// obvious. The same guidance is in the Sources page help text.
const MountHint = "Mount the host folder into the container, then add the path inside the container. For example: podman run -v /mnt/nas/scans:/mnt/scans:Z (docker accepts the same -v flag). Then add /mnt/scans as a source."

// blockedNames are directories inside the data dir that hold Crate's own files.
var blockedNames = []string{"originals", "archive", "thumbnails", "backups"}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{store.ErrInvalidInput}, args...)...)
}

// CheckPath reports whether path can be used as a folder source.
// postAction "keep" only needs to be readable; move and delete also need to
// be writable. dataDir is Crate's data directory (its own storage is rejected).
func CheckPath(path, dataDir, postAction string) (string, error) {
	clean, err := cleanAbsolute(path)
	if err != nil {
		return "", err
	}
	if err := rejectInternal(clean, dataDir); err != nil {
		return "", err
	}
	fi, err := os.Stat(clean)
	if err != nil {
		return "", pathAccessError(err)
	}
	if !fi.IsDir() {
		return "", invalid("not a directory")
	}
	// rejectInternal also follows symlinks, so a link that lands in Crate's
	// own storage is refused even when the link itself sits elsewhere.
	f, err := os.Open(clean)
	if err != nil {
		return "", pathAccessError(err)
	}
	_, readErr := f.Readdirnames(1)
	f.Close()
	// An empty directory returns io.EOF.
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return "", pathAccessError(readErr)
	}
	if postAction != PostKeep {
		if err := checkWritable(clean); err != nil {
			return "", err
		}
	}
	return clean, nil
}

func cleanAbsolute(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", invalid("path is required")
	}
	if !filepath.IsAbs(path) {
		return "", invalid("path must be absolute, like /mnt/scans")
	}
	return filepath.Clean(path), nil
}

func rejectInternal(path, dataDir string) error {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil
	}
	path = filepath.Clean(path)
	dataDir = filepath.Clean(dataDir)
	if err := rejectInternalClean(path, dataDir); err != nil {
		return err
	}
	// Temp dirs and container mounts are often reached through a symlink
	// (/tmp -> /var/tmp). Compare the resolved paths too.
	resolvedPath, resolvedData := path, dataDir
	if r, err := filepath.EvalSymlinks(path); err == nil {
		resolvedPath = r
	}
	if r, err := filepath.EvalSymlinks(dataDir); err == nil {
		resolvedData = r
	}
	if resolvedPath == path && resolvedData == dataDir {
		return nil
	}
	return rejectInternalClean(resolvedPath, resolvedData)
}

func rejectInternalClean(path, dataDir string) error {
	if path == dataDir {
		return invalid("that path is Crate's own data directory")
	}
	for _, name := range blockedNames {
		root := filepath.Join(dataDir, name)
		if path == root || strings.HasPrefix(path, root+string(os.PathSeparator)) {
			return invalid("that path is inside Crate's own storage (originals, archive, thumbnails or backups)")
		}
	}
	return nil
}

func pathAccessError(err error) error {
	if os.IsNotExist(err) {
		return invalid("no such directory. %s", MountHint)
	}
	if os.IsPermission(err) {
		return invalid("permission denied. %s", MountHint)
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "permission denied") {
		return invalid("permission denied. %s", MountHint)
	}
	if strings.Contains(msg, "no such file") || strings.Contains(msg, "not a directory") {
		return invalid("no such directory. %s", MountHint)
	}
	return invalid("%s", err.Error())
}

func checkWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".crate-write-*")
	if err != nil {
		return pathAccessError(err)
	}
	name := f.Name()
	f.Close()
	if err := os.Remove(name); err != nil {
		return pathAccessError(err)
	}
	return nil
}
