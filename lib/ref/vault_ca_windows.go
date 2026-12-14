//go:build windows

package ref

import "os"

func openCAFile(name string) (*os.File, error) {
	file, err := os.Open(name) //nolint:gosec // Only the selected trusted backend supplies this explicit path.
	if err != nil {
		return nil, invalidCAFile()
	}
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		if err := file.Close(); err != nil {
			return nil, invalidCAFile()
		}
		return nil, invalidCAFile()
	}
	return file, nil
}
