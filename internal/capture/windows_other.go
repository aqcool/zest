//go:build !darwin && !windows

package capture

import "github.com/egoist/mygo"

func listWindows(mygo.Display) ([]WindowInfo, error) {
	return nil, nil
}
