//go:build windows

package coord

import "os"

// rootOwned is false for every file, so openBuild follows no link on
// Windows: the module that links the store's builds into the coordinator's
// builds folder is NixOS's, deploy-local copies real files, and the folder
// is the account's own there.
func rootOwned(os.FileInfo) bool { return false }

// stampNoBlock is nothing on Windows: opening a file never waits for
// another process to write it.
const stampNoBlock = 0
