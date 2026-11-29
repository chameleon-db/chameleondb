package vault

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// HasAppliedVersion reports whether the integrity log records at least one
// successful `migrate --apply` ("[MIGRATE] ... status=applied").
//
// The vault is versioned, so this answer travels with the repository: a fresh
// clone of a project whose schema was applied elsewhere sees true, even though
// its local state (.chameleon/state, not versioned) records nothing. A missing
// log means nothing was applied.
//
// This is read from a plain file: someone who edits the log can change the
// answer, and nothing here detects that (see ADR-0013).
func (v *Vault) HasAppliedVersion() (bool, error) {
	f, err := os.Open(filepath.Join(v.RootPath, VaultDirName, IntegrityLogName))
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("failed to read integrity log: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.Contains(line, "[MIGRATE]") {
			continue
		}
		for _, field := range strings.Fields(line) {
			if field == "status=applied" {
				return true, nil
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return false, fmt.Errorf("failed to read integrity log: %w", err)
	}
	return false, nil
}
