//go:build !darwin && !linux && !windows

package raftlog

func renameNoOverwrite(oldPath, newPath string) error {
	return errSnapshotNoOverwriteRenameUnsupported
}
