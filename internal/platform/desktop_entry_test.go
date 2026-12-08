package platform

import (
	"reflect"
	"testing"
)

const sampleDesktopEntry = `[Desktop Entry]
Type=Application
Name=Visual Studio Code
Exec=code --new-window %F
Icon=code
MimeType=text/plain;

[Desktop Action new-empty-window]
Name=New Empty Window
Exec=code --new-window %f
`

// TestDesktopEntryExec 校验只取 [Desktop Entry] 段的 Exec，并忽略本地化键与其它分组。
func TestDesktopEntryExec(t *testing.T) {
	if got := desktopEntryExec([]byte(sampleDesktopEntry)); got != "code --new-window %F" {
		t.Fatalf("desktopEntryExec = %q, want code --new-window %%F", got)
	}
	localized := "[Desktop Entry]\nExec[zh_CN]=code %f\nExec=code %U\n"
	if got := desktopEntryExec([]byte(localized)); got != "code %U" {
		t.Fatalf("localized Exec = %q, want code %%U", got)
	}
	if got := desktopEntryExec([]byte("[Other]\nExec=bad\n")); got != "" {
		t.Fatalf("exec outside Desktop Entry = %q, want empty", got)
	}
	if got := desktopEntryExec(nil); got != "" {
		t.Fatalf("empty entry = %q, want empty", got)
	}
}

// TestDesktopExecArgs 校验字段码展开、引号与转义处理。
func TestDesktopExecArgs(t *testing.T) {
	cases := []struct {
		name     string
		execLine string
		file     string
		want     []string
	}{
		{
			name:     "positional file code",
			execLine: "code --new-window %F",
			file:     "/tmp/a.md",
			want:     []string{"code", "--new-window", "/tmp/a.md"},
		},
		{
			name:     "inline code",
			execLine: "app --file=%f",
			file:     "/tmp/a.md",
			want:     []string{"app", "--file=/tmp/a.md"},
		},
		{
			name:     "quoted argument",
			execLine: `app "with space" %U`,
			file:     "/tmp/a b.md",
			want:     []string{"app", "with space", "/tmp/a b.md"},
		},
		{
			name:     "ignored field codes dropped",
			execLine: "app %i %c %k %U",
			file:     "/tmp/a.md",
			want:     []string{"app", "/tmp/a.md"},
		},
		{
			name:     "escaped percent",
			execLine: "app --percent=100%% 50%",
			file:     "/tmp/a.md",
			want:     []string{"app", "--percent=100%", "50%"},
		},
		{
			name:     "quoted escape",
			execLine: `app "a\"b" %f`,
			file:     "/tmp/a.md",
			want:     []string{"app", `a"b`, "/tmp/a.md"},
		},
		{
			name:     "trailing separators",
			execLine: "  app   %u  ",
			file:     "/tmp/a.md",
			want:     []string{"app", "/tmp/a.md"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := desktopExecArgs(c.execLine, c.file); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("desktopExecArgs(%q, %q) = %#v, want %#v", c.execLine, c.file, got, c.want)
			}
		})
	}
}

// TestDesktopExecArgsWithoutFile 校验 file 为空时字段码片段被丢弃。
func TestDesktopExecArgsWithoutFile(t *testing.T) {
	if got := desktopExecArgs("app %U", ""); !reflect.DeepEqual(got, []string{"app"}) {
		t.Fatalf("desktopExecArgs without file = %#v, want [app]", got)
	}
}
