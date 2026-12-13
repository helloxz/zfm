package zfmui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/imgurl"
)

// TestImgURLModalAndStatusPill 覆盖独立「图床设置」弹窗编辑保存流程，以及底部状态栏上传进度胶囊与取消按钮。
func TestImgURLModalAndStatusPill(t *testing.T) {
	state := core.NewAppStateWithPath(t.TempDir())
	state.WaitAllAsync()

	v := NewAppView(state, nil)
	tt := ui.NewTester(v.View, 1120, 720)
	tt.SetTitleBar(ui.TitleBar{Height: 42, Left: 76})

	// 1. 打开独立图床设置弹窗
	state.OpenImgURLSettings()
	tt.Frame()

	if !tt.HasText(i18n.T(i18n.LangZH, i18n.ImgURLModalTitle)) {
		t.Fatalf("expected ImgURL modal title, got %v", tt.Texts())
	}

	// 开启启用开关、压缩、去重并切换复制格式为 Markdown
	clickRightmostNamed(t, tt, i18n.T(i18n.LangZH, i18n.ImgURLEnable))
	tt.Frame()
	clickRightmostNamed(t, tt, i18n.T(i18n.LangZH, i18n.ImgURLCompress))
	tt.Frame()
	clickRightmostNamed(t, tt, i18n.T(i18n.LangZH, i18n.ImgURLDedup))
	tt.Frame()
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ImgURLFormatMarkdown)); err != nil {
		t.Fatalf("click markdown format: %v", err)
	}
	v.imgURLModal.draft.Token = "sk-ui-test"
	tt.Frame()

	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ImgURLSave)); err != nil {
		t.Fatalf("click save: %v", err)
	}
	tt.Frame()

	if state.ImgURLOpen {
		t.Fatal("expected ImgURL modal closed after save")
	}
	if !state.ImgURL.Enabled || state.ImgURL.Token != "sk-ui-test" ||
		!state.ImgURL.Compress || !state.ImgURL.Dedup ||
		state.ImgURL.CopyFormat != imgurl.CopyFormatMarkdown {
		t.Fatalf("unexpected saved ImgURL config: %+v", state.ImgURL)
	}

	// 2. 验证底部状态栏上传进度胶囊与取消按钮
	state.ImgURLUpload = &core.ImgURLUploadTask{
		ID:         1,
		FileName:   "banner.png",
		SentBytes:  420,
		TotalBytes: 1000,
		StartedAt:  time.Now(),
	}
	tt.Frame()
	if !tt.HasText("42%") {
		t.Fatalf("expected upload percent 42%% in status bar, got %v", tt.Texts())
	}

	// 切到服务端处理中态
	state.ImgURLUpload.Processing = true
	tt.Frame()
	if !tt.HasText(i18n.T(i18n.LangZH, i18n.ImgURLProcessing)) {
		t.Fatalf("expected processing label in status bar, got %v", tt.Texts())
	}

	// 点击取消按钮
	if err := tt.Click(i18n.T(i18n.LangZH, i18n.ImgURLCancelUpload)); err != nil {
		t.Fatalf("click cancel upload: %v", err)
	}
	tt.Frame()
	if !state.ImgURLUpload.Canceling {
		t.Fatal("expected upload task marked Canceling after clicking cancel button")
	}
}
