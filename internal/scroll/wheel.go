package scroll

// InjectWheel 向系统当前光标所在窗口注入垂直滚轮滚动事件（负数表示向下滚动）。
func InjectWheel(deltaLines int) error {
	return injectWheel(deltaLines)
}

// InjectWheelAt 将光标定位到指定屏幕坐标后平滑注入像素单位滚轮事件（负数表示向下滚动）。
func InjectWheelAt(screenX, screenY, deltaPixels int) error {
	return injectWheelAt(screenX, screenY, deltaPixels)
}
