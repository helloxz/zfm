package assets

import _ "embed"

// AppIconPNG 是打包与应用内「关于」共用的 1024px 应用图标。
// 关于页需要渲染真实图标，因此随二进制内嵌；渲染前由 internal/ui 缩小解码，避免保留大图。
//
//go:embed icon.png
var AppIconPNG []byte
