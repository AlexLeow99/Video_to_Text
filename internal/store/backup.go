package store

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"summavox/internal/config"
)

const maxBackups = 10

// BackupDatabase snapshots the SQLite file (plus WAL/SHM sidecars if present)
// into ./backups before the database is opened. The newest maxBackups copies
// are kept; older ones are pruned. This is a safety net so data survives
// accidental deletions during updates.
func BackupDatabase(path string) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return
	}
	backupDir := filepath.Join(config.BaseDir, "backups")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return
	}
	stamp := time.Now().Format("20060102-150405")
	base := filepath.Join(backupDir, "database-"+stamp+".db")
	if !copyFile(path, base) {
		return
	}
	_ = copyFile(path+"-wal", base+"-wal") // sidecars may not exist: best effort
	_ = copyFile(path+"-shm", base+"-shm")
	pruneBackups(backupDir)
}

func copyFile(src, dst string) bool {
	in, err := os.Open(src)
	if err != nil {
		return false
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return false
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return false
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return false
	}
	return true
}

func pruneBackups(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "database-") && strings.HasSuffix(name, ".db") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for len(names) > maxBackups {
		oldest := filepath.Join(dir, names[0])
		names = names[1:]
		_ = os.Remove(oldest)
		_ = os.Remove(oldest + "-wal")
		_ = os.Remove(oldest + "-shm")
	}
}
