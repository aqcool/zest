//go:build darwin || linux

package ocr

import "github.com/ebitengine/purego"

func openNativeORT(libPath string) (uintptr, uintptr, error) {
	h, err := purego.Dlopen(libPath, purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return 0, 0, err
	}
	addr, err := purego.Dlsym(h, "OrtGetApiBase")
	if err != nil {
		_ = purego.Dlclose(h)
		return 0, 0, err
	}
	return h, addr, nil
}

func bindCreateSession(addr uintptr) func(env ortPointer, modelPath string, opt ortPointer, out *ortPointer) ortPointer {
	var fn func(ortPointer, string, ortPointer, *ortPointer) ortPointer
	purego.RegisterFunc(&fn, addr)
	return fn
}

func closeNativeORT(h uintptr) error {
	if h == 0 {
		return nil
	}
	return purego.Dlclose(h)
}
