//go:build windows

package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"golang.org/x/sys/windows"
)

type binaryRemoveOutcome struct {
	Removed       bool
	Deferred      bool
	NeedsManual   bool
	ManualCommand string
	Err           error
}

func isDirWritable(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return false
	}
	// FILE_WRITE_DATA means FILE_ADD_FILE for a directory handle.
	handle, err := windows.CreateFile(path, windows.FILE_WRITE_DATA, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return false
	}
	_ = windows.CloseHandle(handle)
	return true
}

func removeExecutableFile(_ context.Context, path string, _ bool) binaryRemoveOutcome {
	err := os.Remove(path)
	if err == nil || os.IsNotExist(err) {
		return binaryRemoveOutcome{Removed: true}
	}
	cmd := exec.Command("cmd.exe", "/C", `ping -n 3 127.0.0.1 >NUL & del /F /Q "%MIHOSH_UNINSTALL_TARGET%"`)
	cmd.Env = append(os.Environ(), "MIHOSH_UNINSTALL_TARGET="+path)
	if startErr := cmd.Start(); startErr == nil {
		return binaryRemoveOutcome{Deferred: true}
	}
	return binaryRemoveOutcome{
		NeedsManual:   true,
		ManualCommand: fmt.Sprintf("del /F /Q %q", path),
	}
}
