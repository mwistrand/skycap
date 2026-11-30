//go:build !darwin && !linux && !windows

package artifactfs

import "os"

// Leave generated files in place unless the filesystem supplies a durable identity.
func fileIdentity(*os.File) string { return "" }
