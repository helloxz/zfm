package core

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestFormatToastNameMiddleTruncation 验证结果提示中的长文件名保留首尾并省略中段，
// 且扩展名不会在截断时丢失。
func TestFormatToastNameMiddleTruncation(t *testing.T) {
	short := "report.txt"
	if got := formatToastName(short); got != short {
		t.Fatalf("short name should stay unchanged, got %q", got)
	}

	long := "zfile-2024-annual-report-final-version-very-long-name.jpg"
	got := formatToastName(long)
	if n := utf8.RuneCountInString(got); n != toastObjectMaxRunes {
		t.Fatalf("truncated name has %d runes, want %d: %q", n, toastObjectMaxRunes, got)
	}
	if !strings.HasPrefix(got, "zfile-") || !strings.HasSuffix(got, ".jpg") {
		t.Fatalf("head or extension lost after truncation: %q", got)
	}
	if !strings.Contains(got, "…") {
		t.Fatalf("expected middle ellipsis: %q", got)
	}
}
