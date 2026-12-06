//go:build windows

package ocr

import (
	"path/filepath"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

func openNativeORT(libPath string) (uintptr, uintptr, error) {
	dir, err := windows.UTF16PtrFromString(filepath.Dir(libPath))
	if err == nil {
		_ = windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
		_, _ = windows.AddDllDirectory(dir)
	}
	h, err := windows.LoadLibraryEx(libPath, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
	if err != nil {
		return 0, 0, err
	}
	addr, err := windows.GetProcAddress(h, "OrtGetApiBase")
	if err != nil {
		_ = windows.FreeLibrary(h)
		return 0, 0, err
	}
	return uintptr(h), addr, nil
}

func bindCreateSession(addr uintptr) func(env ortPointer, modelPath string, opt ortPointer, out *ortPointer) ortPointer {
	var fn func(ortPointer, *uint16, ortPointer, *ortPointer) ortPointer
	purego.RegisterFunc(&fn, addr)
	return func(env ortPointer, modelPath string, opt ortPointer, out *ortPointer) ortPointer {
		ptr, err := windows.UTF16PtrFromString(modelPath)
		if err != nil {
			return nil
		}
		return fn(env, ptr, opt, out)
	}
}

func closeNativeORT(h uintptr) error {
	if h == 0 {
		return nil
	}
	return windows.FreeLibrary(windows.Handle(h))
}
