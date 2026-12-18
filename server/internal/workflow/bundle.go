package workflow

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// ReadBundle includes only workflow.yaml, skills, actions, roles and context. Credentials and
// unrelated repository files are never collected by a recursive root upload.
func ReadBundle(directory string) (Bundle, error) {
	bundle := Bundle{Files: map[string]string{}}
	read := func(file string) (string, error) {
		info, err := os.Lstat(file)
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() || info.Size() > 4*1024*1024 {
			return "", fmt.Errorf("bundle file must be a regular file under 4 MiB: %s", file)
		}
		data, err := os.ReadFile(file)
		return string(data), err
	}
	var err error
	bundle.YAML, err = read(filepath.Join(directory, "workflow.yaml"))
	if err != nil {
		return bundle, err
	}
	size := len(bundle.YAML)
	for _, folder := range []string{"skills", "actions", "roles", "context"} {
		root := filepath.Join(directory, folder)
		if _, err := os.Lstat(root); os.IsNotExist(err) {
			continue
		}
		err = filepath.WalkDir(root, func(file string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("symlinks are not accepted in workflow bundles: %s", file)
			}
			if entry.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(directory, file)
			if err != nil {
				return err
			}
			content, err := read(file)
			if err != nil {
				return err
			}
			size += len(content) + len(rel)
			if size > 4*1024*1024 || len(bundle.Files) >= 256 {
				return fmt.Errorf("workflow bundle exceeds limits")
			}
			bundle.Files[filepath.ToSlash(rel)] = content
			return nil
		})
		if err != nil {
			return bundle, err
		}
	}
	_, err = Compile(bundle)
	return bundle, err
}
