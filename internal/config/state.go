package config

import (
	"fmt"
	"path/filepath"
	"strings"
)

// UserStateDir resolves user-scoped persistent state, not system fstab policy.
// Per XDG, unset, empty and relative XDG_STATE_HOME use the home fallback.
func UserStateDir(xdgStateHome, home string) (string, error) {
	valid := func(path string) bool {
		return filepath.IsAbs(path) && !strings.ContainsRune(path, 0)
	}
	if valid(xdgStateHome) {
		return filepath.Join(xdgStateHome, "vifstab"), nil
	}
	if !valid(home) {
		return "", fmt.Errorf("cannot determine persistent user state directory")
	}
	return filepath.Join(home, ".local", "state", "vifstab"), nil
}
