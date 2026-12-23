//go:build unix

package project

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// Opening a FIFO for reading blocks until something writes to it, so a file
// replaced by one has to be refused before the open.
func TestVerificationRefusesAFIFOWithoutOpeningIt(t *testing.T) {
	root := exportProject(t)
	writeExportFile(t, root, "data/a.json", "{}")
	inventory, err := LoadExportInventory(root)
	require.NoError(t, err)
	absolute := filepath.Join(root, "data", "a.json")
	require.NoError(t, os.Remove(absolute))
	require.NoError(t, syscall.Mkfifo(absolute, 0o644))
	require.ErrorContains(t, inventory.VerifyFile("data/a.json"), "read data/a.json: changed during the scan")
	_, err = inventory.ContentDigest("data/a.json")
	require.ErrorContains(t, err, "read data/a.json: changed during the scan")
}
