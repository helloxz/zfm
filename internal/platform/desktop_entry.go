package platform

import (
	"strings"
)

// 本文件解析 freedesktop desktop entry 的 Exec= 行，供 Linux 的「打开方式」在
// 没有 gio 可执行文件时回退使用。纯字符串处理，无 build tag，任何平台都能单测。

// desktopEntryExec 从 .desktop 文本中取出 [Desktop Entry] 段的 Exec= 值。
// 忽略注释、其它分组与本地化键（如 Exec[zh_CN]）。
func desktopEntryExec(data []byte) string {
	section := ""
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = line[1 : len(line)-1]
			continue
		}
		if section != "Desktop Entry" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "Exec" {
			continue
		}
		return strings.TrimSpace(value)
	}
	return ""
}

// desktopExecArgs 把 Exec= 行展开为可直接执行的 argv：
// 处理双引号、反斜杠转义，以及 %f/%F/%u/%U/%% 等字段码（其余字段码按规范丢弃）。
func desktopExecArgs(execLine, filePath string) []string {
	tokens := splitDesktopExec(execLine)
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		value, keep := expandDesktopFieldCodes(tok, filePath)
		if keep {
			out = append(out, value)
		}
	}
	return out
}

// splitDesktopExec 按空白切分 Exec 行，双引号内不切分，反斜杠转义下一个字符。
func splitDesktopExec(s string) []string {
	var (
		out     []string
		cur     strings.Builder
		quoted  bool
		started bool
	)
	flush := func() {
		if started {
			out = append(out, cur.String())
			cur.Reset()
			started = false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			started = true
		case c == '"':
			quoted = !quoted
			started = true
		case (c == ' ' || c == '\t') && !quoted:
			flush()
		default:
			cur.WriteByte(c)
			started = true
		}
	}
	flush()
	return out
}

// expandDesktopFieldCodes 展开单个 argv 片段中的字段码。
// keep 为 false 表示该片段展开后为空（例如只有 %i），应整段丢弃。
func expandDesktopFieldCodes(token, filePath string) (string, bool) {
	var b strings.Builder
	b.Grow(len(token))
	for i := 0; i < len(token); i++ {
		if token[i] != '%' || i+1 >= len(token) {
			b.WriteByte(token[i])
			continue
		}
		switch token[i+1] {
		case '%':
			b.WriteByte('%')
			i++
		case 'f', 'F', 'u', 'U':
			b.WriteString(filePath)
			i++
		default:
			// %i %c %k %d %D %n %N %v %m 等：本应用无法提供，按规范忽略。
			i++
		}
	}
	if b.Len() == 0 && token != "" {
		return "", false
	}
	return b.String(), true
}
