// TestMain pins the working directory of this test binary to the repository root.
//
// The two suites here are the library's live-server ladder: openttd.ReadSecrets() probes ./, ../,
// ../../ and ../../.. for openttd/secrets.cfg, and server.NewDedicatedServer() resolves
// openttd/openttd.cfg the same way — both relative to the process's working directory, which `go test`
// sets to the tested package's own directory. They used to live in src/openttd/admin, two levels under
// the root; test/go/openttd/admin is one level deeper, and the skip message in integration_test.go
// prints that cfg path to the user, so it must read as a repo-root-relative path too. Chdir fixes all
// three without touching vendored code, and affects nothing else in this binary: both files expect
// repo-root-relative paths.
//
// SB_REPO names the root. Otherwise the walk up stops at the first directory holding
// openttd/secrets.cfg; failing to find one is reported and left alone rather than failed, so a suite
// that has no gameserver still skips instead of erroring.
package admin_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	root := os.Getenv("SB_REPO")
	if root == "" {
		dir, err := os.Getwd()
		if err == nil {
			for path := dir; path != "/" && path != ""; path = filepath.Dir(path) {
				if _, err := os.Stat(filepath.Join(path, "openttd", "secrets.cfg")); err == nil {
					root = path
					break
				}
			}
		}
	}
	if root != "" {
		if err := os.Chdir(root); err != nil {
			fmt.Fprintf(os.Stderr, "test/go/openttd/admin: cannot chdir to %s: %v\n", root, err)
		}
	}
	os.Exit(m.Run())
}
