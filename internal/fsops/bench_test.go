package fsops

import (
	"fmt"
	"testing"
)

func makeSyntheticEntries(n int) []Entry {
	out := make([]Entry, n)
	for i := range n {
		isDir := i%10 == 0
		name := fmt.Sprintf("file_%05d.go", i)
		kind := KindCode
		size := int64((i + 1) * 512)
		sizeText := FormatSize(size)
		if isDir {
			name = fmt.Sprintf("folder_%05d", i)
			kind = KindFolder
			size = 0
			sizeText = "--"
		}
		out[i] = Entry{
			Name:        name,
			NameLower:   name,
			Path:        "/bench/" + name,
			Ext:         "go",
			Kind:        kind,
			Size:        size,
			ModTime:     int64(1700000000 + i),
			SizeText:    sizeText,
			ModTimeText: "2026-12-06 20:00",
			IsDir:       isDir,
		}
	}
	return out
}

// BenchmarkFilterAndSort10k 验证万级条目下复用切片缓冲区的过滤与排序耗时及分配表现。
func BenchmarkFilterAndSort10k(b *testing.B) {
	all := makeSyntheticEntries(10000)
	var reusable []Entry
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reusable, _ = FilterAndSortInto(reusable, all, false, "file_005", SortName, true, false)
	}
	if len(reusable) == 0 {
		b.Fatal("expected matches")
	}
}
