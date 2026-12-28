package app

import (
	"syscall"

	"golang.org/x/sys/windows"
)

func startProcess(dir, file string) error {
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	filePtr, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	dirPtr, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, filePtr, nil, dirPtr, 1 /* SW_SHOWNORMAL */)
}
