//go:build !darwin && !windows

package scroll

import (
	"fmt"
	"runtime"
)

func injectWheel(int) error {
	return fmt.Errorf("scroll: automatic wheel injection is unsupported on %s", runtime.GOOS)
}

func injectWheelAt(_, _, _ int) error {
	return fmt.Errorf("scroll: automatic wheel injection is unsupported on %s", runtime.GOOS)
}
