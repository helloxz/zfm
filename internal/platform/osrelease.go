package platform

import "strings"

// parseOSRelease 从 /etc/os-release 的内容中提取可读的发行版标识（如 "Ubuntu 26.04"）。
//
// 优先「NAME + VERSION_ID」而不是 PRETTY_NAME：后者通常带 LTS 或 (codename) 后缀
// （"Ubuntu 26.04 LTS"、"Debian GNU/Linux 12 (bookworm)"），会把看板的版本分布切得过碎，
// 也与 macOS 端只报 major.minor 的粒度不一致。
//
// 解析规则见 os-release(5)：每行 KEY=VALUE，值可用单/双引号包裹并支持反斜杠转义，
// 以 # 开头的行是注释。本函数与平台无关，便于在任何系统上做表驱动测试。
func parseOSRelease(data []byte) string {
	fields := make(map[string]string, 3)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key = strings.TrimSpace(key); key {
		case "NAME", "VERSION_ID", "PRETTY_NAME":
			fields[key] = unquoteOSRelease(value)
		}
	}

	if name := fields["NAME"]; name != "" {
		if version := fields["VERSION_ID"]; version != "" {
			return name + " " + version
		}
		return name
	}
	return fields["PRETTY_NAME"]
}

// unquoteOSRelease 去掉值两侧的单/双引号并还原标准转义（\\ \" \' \$ \`）。
// 未加引号的值按原样返回（规范允许其不含空白与特殊字符）。
func unquoteOSRelease(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 {
		return raw
	}
	quote := raw[0]
	if (quote != '"' && quote != '\'') || raw[len(raw)-1] != quote {
		return raw
	}

	body := raw[1 : len(raw)-1]
	var b strings.Builder
	b.Grow(len(body))
	escaped := false
	for i := 0; i < len(body); i++ {
		c := body[i]
		if escaped {
			b.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' {
			escaped = true
			continue
		}
		b.WriteByte(c)
	}
	if escaped {
		b.WriteByte('\\')
	}
	return b.String()
}
