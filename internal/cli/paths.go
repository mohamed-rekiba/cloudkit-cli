package cli

import (
	"path/filepath"
	"strings"
)

// tilde shortens a path under the home folder to ~/..., for the rail only.
// Plain output keeps the full path, so a script can use it.
func (a *env) tilde(path string) string {
	if !a.UI().RailOpen() {
		return path
	}
	home, err := a.HomeDir()
	if err != nil {
		return path
	}
	homes := []string{home}
	if dest, err := filepath.EvalSymlinks(home); err == nil {
		homes = append(homes, dest) // the home folder may sit behind a link, and a path may use the real name
	}
	for _, h := range homes {
		if h != "" && strings.HasPrefix(path, h+string(filepath.Separator)) {
			return "~" + filepath.ToSlash(strings.TrimPrefix(path, h))
		}
	}
	return path
}
