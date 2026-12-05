package storage

import (
	"os"
	"path/filepath"
	"strings"
)

// serverDataDir resolves runtime persistence to the data directory,
// checking AGF_DATA_DIR and the executable's own directory before CWD fallbacks.
func serverDataDir() string {
	if envData := strings.TrimSpace(os.Getenv("AGF_DATA_DIR")); envData != "" {
		return envData
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		if filepath.Base(exeDir) == "build" {
			return filepath.Join(filepath.Dir(exeDir), "data")
		}
		exeData := filepath.Join(exeDir, "data")
		if info, statErr := os.Stat(filepath.Join(exeData, "config")); statErr == nil && info.IsDir() {
			return exeData
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		return "data"
	}
	for _, candidate := range []string{
		filepath.Join(cwd, "data"),
		filepath.Join(cwd, "..", "data"),
		filepath.Join(cwd, "..", "..", "data"),
		filepath.Join(cwd, "server", "data"),
	} {
		abs, absErr := filepath.Abs(candidate)
		if absErr != nil {
			continue
		}
		if info, statErr := os.Stat(filepath.Join(abs, "config")); statErr == nil && info.IsDir() {
			return abs
		}
	}
	return filepath.Join(cwd, "data")
}

func serverDataFile(name string) string {
	return filepath.Join(serverDataDir(), name)
}
