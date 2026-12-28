package winversion

import (
	"errors"
	"fmt"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	versionDLL           = windows.NewLazySystemDLL("version.dll")
	procGetInfoSize      = versionDLL.NewProc("GetFileVersionInfoSizeW")
	procGetInfo          = versionDLL.NewProc("GetFileVersionInfoW")
	procVerQueryValue    = versionDLL.NewProc("VerQueryValueW")
	errNoVersionResource = errors.New("file has no version resource")
)

// FileVersion returns the major.minor.build.revision string from a PE file's
// version resource. It deliberately uses the version API rather than running
// the executable.
func FileVersion(path string) (string, error) {
	pathPtr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	var zero uint32
	size, _, _ := procGetInfoSize.Call(uintptr(unsafe.Pointer(pathPtr)), uintptr(unsafe.Pointer(&zero)))
	if size == 0 {
		return "", errNoVersionResource
	}
	buf := make([]byte, size)
	// GetFileVersionInfoW(lptstrFilename, dwHandle, dwLen, lpData)
	ok, _, _ := procGetInfo.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		0,
		uintptr(size),
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if ok == 0 {
		return "", errors.New("GetFileVersionInfoW failed")
	}
	subBlock, err := syscall.UTF16PtrFromString(`\`)
	if err != nil {
		return "", err
	}
	var valuePtr unsafe.Pointer
	var valueSize uint32
	ok, _, _ = procVerQueryValue.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(subBlock)),
		uintptr(unsafe.Pointer(&valuePtr)),
		uintptr(unsafe.Pointer(&valueSize)),
	)
	if ok == 0 || valuePtr == nil || valueSize < 52 {
		return "", errNoVersionResource
	}
	// VS_FIXEDFILEINFO starts with dwSignature, dwStrucVersion and then the
	// four version words we need.
	type fixedFileInfo struct {
		Signature        uint32
		StrucVersion     uint32
		FileVersionMS    uint32
		FileVersionLS    uint32
		ProductVersionMS uint32
		ProductVersionLS uint32
	}
	info := (*fixedFileInfo)(valuePtr)
	if info.Signature != 0xFEEF04BD {
		return "", errNoVersionResource
	}
	return fmt.Sprintf("%d.%d.%d.%d", info.FileVersionMS>>16, info.FileVersionMS&0xffff, info.FileVersionLS>>16, info.FileVersionLS&0xffff), nil
}

// ExeVersion is a small helper that keeps path normalization local to version
// probing.
func ExeVersion(dir, exe string) (string, error) {
	return FileVersion(filepath.Join(dir, exe))
}
