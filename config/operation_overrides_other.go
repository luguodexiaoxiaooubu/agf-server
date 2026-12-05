//go:build !windows

package config

import "os"

func replaceOperationOverridesFile(source, destination string) error {
	return os.Rename(source, destination)
}
