package fsops

import "strings"

// SupportsBuiltInAudioExt 判断扩展名是否属于内置音频迷你播放器可解码的高频格式白名单。
// 与 mygo/audio 已注册的解码器保持一致：WAV 内置，MP3 / Ogg Vorbis / FLAC 通过对应子包注册。
// AAC / m4a / wma / aiff / midi / opus 等格式不内置解码，空格预览不做处理，仍由系统默认程序打开。
func SupportsBuiltInAudioExt(ext string) bool {
	switch strings.ToLower(strings.TrimPrefix(ext, ".")) {
	case "wav", "mp3", "ogg", "flac":
		return true
	default:
		return false
	}
}

// CanPreviewAudioEntry 判断目录条目是否应由内置音频迷你播放器打开。
func CanPreviewAudioEntry(e Entry) bool {
	return !e.IsDir && e.Kind == KindAudio && SupportsBuiltInAudioExt(e.Ext)
}
