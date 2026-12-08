package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	artifact "github.com/godeps/wkim/pkg/backup"
	"golang.org/x/sys/windows"
)

const (
	archiveDirectoryAccess = windows.FILE_GENERIC_READ | windows.FILE_TRAVERSE
	archiveDirectoryShare  = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE
	archiveObjectShare     = archiveDirectoryShare | windows.FILE_SHARE_DELETE
)

var reopenArchiveFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReOpenFile")

// Open each component relative to a checked directory handle. Omitting
// FILE_SHARE_DELETE keeps an open directory from being renamed or replaced.
func openArchiveRoot(path string, create bool) (*os.File, error) {
	volume := filepath.VolumeName(path)
	name, err := windows.UTF16PtrFromString(volume + string(filepath.Separator))
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, archiveDirectoryAccess, archiveDirectoryShare, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	directory, err := checkedArchiveHandle(handle, volume, err)
	if err != nil {
		return nil, err
	}
	info, err := directory.Stat()
	if err != nil {
		_ = directory.Close()
		return nil, err
	}
	if !info.IsDir() {
		_ = directory.Close()
		return nil, windows.ERROR_DIRECTORY
	}
	for _, part := range strings.Split(strings.TrimPrefix(path[len(volume):], string(filepath.Separator)), string(filepath.Separator)) {
		next, err := openArchiveDirectory(directory, part, create)
		_ = directory.Close()
		if err != nil {
			return nil, err
		}
		directory = next
	}
	return directory, nil
}

func openArchiveDirectory(parent *os.File, name string, create bool) (*os.File, error) {
	disposition := uint32(windows.FILE_OPEN)
	if create {
		disposition = windows.FILE_OPEN_IF
	}
	return openArchiveAt(parent, name, archiveDirectoryAccess, archiveDirectoryShare, disposition, windows.FILE_DIRECTORY_FILE)
}

func openArchiveObject(parent *os.File, name string) (*os.File, error) {
	return openArchiveAt(parent, name, windows.FILE_GENERIC_READ, archiveObjectShare, windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE)
}

func openArchiveTemp(parent *os.File, name string) (*os.File, error) {
	return openArchiveAt(parent, name, windows.FILE_GENERIC_WRITE|windows.FILE_READ_ATTRIBUTES|windows.DELETE, 0,
		windows.FILE_CREATE, windows.FILE_NON_DIRECTORY_FILE|windows.FILE_WRITE_THROUGH)
}

func deleteArchiveObject(parent *os.File, name string) error {
	file, err := openArchiveAt(parent, name, windows.FILE_READ_ATTRIBUTES|windows.DELETE, archiveObjectShare,
		windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE)
	if err != nil {
		return err
	}
	return errors.Join(markArchiveFileForDeletion(file), file.Close())
}

func discardArchiveTemp(_ *os.File, _ string, file *os.File) {
	_ = markArchiveFileForDeletion(file)
}

func markArchiveFileForDeletion(file *os.File) error {
	handle := windows.Handle(file.Fd())
	flags := uint32(windows.FILE_DISPOSITION_DELETE | windows.FILE_DISPOSITION_POSIX_SEMANTICS)
	err := windows.SetFileInformationByHandle(handle, windows.FileDispositionInfoEx,
		(*byte)(unsafe.Pointer(&flags)), uint32(unsafe.Sizeof(flags)))
	if !errors.Is(err, windows.ERROR_INVALID_FUNCTION) && !errors.Is(err, windows.ERROR_INVALID_PARAMETER) &&
		!errors.Is(err, windows.ERROR_NOT_SUPPORTED) {
		return err
	}
	deleteFile := byte(1)
	return windows.SetFileInformationByHandle(handle, windows.FileDispositionInfo, &deleteFile, 1)
}

func validArchiveComponent(name string) bool {
	return filepath.IsLocal(name) && !strings.ContainsAny(name, `<>:"/\|?*`) &&
		!strings.HasSuffix(name, ".") && !strings.HasSuffix(name, " ") &&
		strings.IndexFunc(name, func(r rune) bool { return r < 32 }) < 0
}

func openArchiveAt(parent *os.File, name string, access, share, disposition, options uint32) (*os.File, error) {
	if !validArchiveComponent(name) {
		return nil, windows.ERROR_INVALID_NAME
	}
	objectName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return nil, err
	}
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(parent.Fd()),
		ObjectName:    objectName,
		Attributes:    windows.OBJ_CASE_INSENSITIVE,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var handle windows.Handle
	err = windows.NtCreateFile(&handle, access|windows.SYNCHRONIZE, &attrs, &windows.IO_STATUS_BLOCK{},
		nil, windows.FILE_ATTRIBUTE_NORMAL, share, disposition,
		options|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	return checkedArchiveHandle(handle, name, archiveWindowsError(err))
}

func archiveWindowsError(err error) error {
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}

// Check attributes on the opened handle, including reparse tags that Go's
// os.FileMode does not classify as symlinks.
func checkedArchiveHandle(handle windows.Handle, name string, err error) (*os.File, error) {
	if err != nil {
		return nil, err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		_ = windows.CloseHandle(handle)
		return nil, fmt.Errorf("%w: reparse point %q", artifact.ErrInvalidObject, name)
	}
	return os.NewFile(uintptr(handle), name), nil
}

// Rename the opened file to a single name in the opened destination directory.
// FILE_RENAME_INFORMATION and FILE_RENAME_INFORMATION_EX have the same layout,
// with the legacy ReplaceIfExists byte occupying the low byte of Flags.
func publishArchiveObject(_ *os.File, _ string, file, parent *os.File, base string, ifAbsent bool) (bool, error) {
	if !validArchiveComponent(base) {
		return false, fmt.Errorf("%w: invalid Windows object name %q", artifact.ErrInvalidObject, base)
	}
	// Obtain a writable handle to the same directory for the namespace flush.
	// Reopening by handle keeps publication and flushing anchored to one object.
	writable, _, err := reopenArchiveFile.Call(parent.Fd(), windows.GENERIC_WRITE, archiveDirectoryShare,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT)
	if windows.Handle(writable) == windows.InvalidHandle {
		return false, fmt.Errorf("backup file store: open object directory for sync: %w", err)
	}
	defer windows.CloseHandle(windows.Handle(writable))
	name, err := windows.UTF16FromString(base)
	var info struct {
		Flags          uint32
		RootDirectory  windows.Handle
		FileNameLength uint32
		FileName       [256]uint16
	}
	if err != nil || len(name) > len(info.FileName) {
		return false, fmt.Errorf("%w: invalid Windows object name %q", artifact.ErrInvalidObject, base)
	}
	info.RootDirectory = windows.Handle(parent.Fd())
	info.FileNameLength = uint32(2 * (len(name) - 1))
	copy(info.FileName[:], name)
	rename := func(class uint32) error {
		return windows.NtSetInformationFile(windows.Handle(file.Fd()), &windows.IO_STATUS_BLOCK{},
			(*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), class)
	}
	if ifAbsent {
		err = rename(windows.FileRenameInformation)
	} else {
		const fileRenameInformationEx = 65
		info.Flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
		err = rename(fileRenameInformationEx)
		if errors.Is(err, windows.STATUS_INVALID_INFO_CLASS) || errors.Is(err, windows.STATUS_INVALID_PARAMETER) ||
			errors.Is(err, windows.STATUS_NOT_SUPPORTED) {
			info.Flags = windows.FILE_RENAME_REPLACE_IF_EXISTS
			err = rename(windows.FileRenameInformation)
		}
	}
	if err != nil {
		if ifAbsent && errors.Is(archiveWindowsError(err), os.ErrExist) {
			return false, artifact.ErrObjectExists
		}
		return false, fmt.Errorf("backup file store: publish object: %w", archiveWindowsError(err))
	}
	// The handle was opened write-through. Flush the file after renaming too,
	// so file metadata is included along with the data flushed before publishing.
	if err := file.Sync(); err != nil {
		return true, fmt.Errorf("backup file store: sync published object: %w", err)
	}
	if err := windows.FlushFileBuffers(windows.Handle(writable)); err != nil {
		return true, fmt.Errorf("backup file store: sync object directory: %w", err)
	}
	return true, file.Close()
}
