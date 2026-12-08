package platform

// OSVersion 返回用于匿名统计的系统版本号（如 macOS "15.3"、Windows "11 23H2"）。
// 内部会读取系统接口，只应在启动阶段的后台 goroutine 调用一次并缓存结果，
// 禁止在渲染帧内调用。
func OSVersion() string {
	return osVersionPlatform()
}
