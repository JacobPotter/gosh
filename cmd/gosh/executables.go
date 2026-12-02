package main

import (
	"io/fs"
	"os"
)

// executable represents a resolvable shell executable, either a shell builtin or binary on disk.
type executable struct {
	builtin         bool
	path            string
	completerScript string
}

// findExecutables scans the provided filesystem directory paths in order to discover executable files,
// registers built-in commands, and returns a map of command names to executable definitions.
func findExecutables(paths []string) map[string]executable {
	executables := make(map[string]executable)

	for _, p := range paths {
		entries, err := os.ReadDir(p)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			canExec, err := isExecutable(e)
			if err != nil {
				continue
			}

			if canExec {
				if _, ok := executables[e.Name()]; ok {
					continue
				}
				executables[e.Name()] = executable{
					path: p,
				}
			}
		}
	}

	for _, b := range builtins {
		executables[string(b)] = executable{
			builtin: true,
			path:    executables[string(b)].path,
		}
	}
	return executables
}

// isExecutable checks whether a directory entry has executable permissions set.
func isExecutable(entry fs.DirEntry) (bool, error) {
	info, err := entry.Info()
	if err != nil {
		return false, err
	}
	return info.Mode().Perm()&0111 != 0, nil
}
