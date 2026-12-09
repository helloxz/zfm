package fsops

import "testing"

func TestCanPreviewAudioEntry(t *testing.T) {
	cases := []struct {
		name string
		ext  string
		kind EntryKind
		dir  bool
		want bool
	}{
		{"song.wav", "wav", KindAudio, false, true},
		{"song.mp3", "mp3", KindAudio, false, true},
		{"song.ogg", "ogg", KindAudio, false, true},
		{"song.flac", "flac", KindAudio, false, true},
		{"song.m4a", "m4a", KindAudio, false, false}, // AAC 未内置解码
		{"song.aac", "aac", KindAudio, false, false},
		{"song.wma", "wma", KindAudio, false, false},
		{"clip.mp4", "mp4", KindVideo, false, false},
		{"folder.wav", "wav", KindAudio, true, false}, // 目录即使带扩展名也不预览
		{"notes.txt", "txt", KindText, false, false},
	}
	for _, tc := range cases {
		e := Entry{Name: tc.name, Ext: tc.ext, Kind: tc.kind, IsDir: tc.dir}
		if got := CanPreviewAudioEntry(e); got != tc.want {
			t.Fatalf("CanPreviewAudioEntry(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}
