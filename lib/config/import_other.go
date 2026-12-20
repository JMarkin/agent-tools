//go:build !unix

package config

import "os"

const nonblock = 0

func trustedImport(os.FileInfo) bool { return true }
func privateImport(os.FileInfo) bool { return true }
