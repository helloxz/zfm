package core

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zfm/internal/applog"
	"zfm/internal/fsops"
	"zfm/internal/i18n"
	"zfm/internal/imgurl"
	"zfm/internal/platform"
)

type imgURLRoundTripFunc func(*http.Request) (*http.Response, error)

func (f imgURLRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func mockImgURLJSON(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestCanUploadToImgURL(t *testing.T) {
	s := NewAppStateWithPath(t.TempDir())
	s.WaitAllAsync()

	pngEntry := fsops.Entry{Name: "shot.png", Path: "/tmp/shot.png"}
	txtEntry := fsops.Entry{Name: "note.txt", Path: "/tmp/note.txt"}
	dirEntry := fsops.Entry{Name: "pics.png", Path: "/tmp/pics.png", IsDir: true}

	if s.CanUploadToImgURL(pngEntry) {
		t.Fatal("expected upload disabled by default")
	}
	s.SetImgURLConfig(imgurl.Config{Enabled: true, Token: ""})
	if s.CanUploadToImgURL(pngEntry) {
		t.Fatal("expected empty token to keep upload hidden")
	}
	s.SetImgURLConfig(imgurl.Config{Enabled: true, Token: "sk-ready"})
	if !s.CanUploadToImgURL(pngEntry) {
		t.Fatal("expected png upload ready when enabled and token set")
	}
	if s.CanUploadToImgURL(txtEntry) {
		t.Fatal("expected unsupported txt extension rejected")
	}
	if s.CanUploadToImgURL(dirEntry) {
		t.Fatal("expected directory rejected")
	}
}

func TestImgURLFetchAlbumsAndUploadFlow(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "demo.png")
	if err := os.WriteFile(imgPath, []byte("fake-png-content"), 0o644); err != nil {
		t.Fatalf("write image: %v", err)
	}

	const secretToken = "sk-never-log-me"
	const uploadedURL = "https://www.imgurl.org/2026/12/13/demo.png"

	client := &imgurl.Client{
		BaseURL: "https://imgurl.test",
		HTTPClient: &http.Client{
			Transport: imgURLRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/v3/album_list":
					return mockImgURLJSON(http.StatusOK, `{"code":200,"msg":"success","data":{"items":[{"album_id":3,"name":"截图"}]}}`), nil
				case "/api/v3/upload":
					_, _ = io.Copy(io.Discard, r.Body)
					return mockImgURLJSON(http.StatusOK, `{"code":200,"msg":"success","data":{"imgid":"x1","url":"`+uploadedURL+`"}}`), nil
				default:
					return mockImgURLJSON(http.StatusNotFound, `{}`), nil
				}
			}),
		},
	}

	var copiedText string
	platform.SetClipboardTextHandler(func(text string) error {
		copiedText = text
		return nil
	})
	defer platform.SetClipboardTextHandler(nil)

	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()
	_ = s.DrainToasts()
	s.SetImgURLClient(client)

	// 1. 拉取相册列表
	s.FetchImgURLAlbums(secretToken)
	s.WaitAllAsync()
	if s.ImgURLAlbumsBusy || s.ImgURLAlbumsErr != "" || len(s.ImgURLFetchedAlbums) != 1 || s.ImgURLFetchedAlbums[0].ID != 3 {
		t.Fatalf("unexpected album fetch state: busy=%v err=%q albums=%+v", s.ImgURLAlbumsBusy, s.ImgURLAlbumsErr, s.ImgURLFetchedAlbums)
	}

	// 2. 保存配置并上传单张图片
	var savedCount int
	s.SetOnImgURLChange(func() { savedCount++ })
	s.SaveImgURLConfig(imgurl.Config{
		Enabled:    true,
		Token:      secretToken,
		AlbumID:    3,
		AlbumName:  "截图",
		Albums:     s.ImgURLFetchedAlbums,
		Compress:   true,
		Dedup:      true,
		CopyFormat: imgurl.CopyFormatMarkdown,
	})
	if savedCount != 1 {
		t.Fatalf("expected save callback invoked once, got %d", savedCount)
	}
	_ = s.DrainToasts()

	s.UploadToImgURL(fsops.Entry{Name: "demo.png", Path: imgPath, Size: 16})
	if s.ImgURLUpload == nil {
		t.Fatal("expected active ImgURLUpload task")
	}
	s.WaitAllAsync()

	if s.ImgURLUpload != nil {
		t.Fatalf("expected upload task cleared after finish, got %+v", s.ImgURLUpload)
	}
	wantCopied := "![demo.png](" + uploadedURL + ")"
	if copiedText != wantCopied {
		t.Fatalf("clipboard mismatch: got %q want %q", copiedText, wantCopied)
	}
	toasts := s.DrainToasts()
	if len(toasts) == 0 || toasts[len(toasts)-1].IsError || toasts[len(toasts)-1].Desc != uploadedURL {
		t.Fatalf("unexpected upload toast: %+v", toasts)
	}

	// 校验操作日志已记录上传 URL，且绝不泄露 Token。
	entries := applog.Recent(20)
	foundUploadLog := false
	for _, e := range entries {
		if strings.Contains(e.Err, secretToken) || strings.Contains(e.Dest, secretToken) || strings.Contains(e.Note, secretToken) {
			t.Fatalf("token leaked in applog entry: %+v", e)
		}
		if e.Kind == applog.KindUpload && e.Dest == uploadedURL {
			foundUploadLog = true
		}
	}
	if !foundUploadLog {
		t.Fatalf("expected KindUpload entry with url %q in applog", uploadedURL)
	}
}

func TestImgURLUploadCancel(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "slow.png")
	if err := os.WriteFile(imgPath, []byte("slow-image"), 0o644); err != nil {
		t.Fatalf("write image: %v", err)
	}

	started := make(chan struct{})
	client := &imgurl.Client{
		BaseURL: "https://imgurl.test",
		HTTPClient: &http.Client{
			Transport: imgURLRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				close(started)
				<-r.Context().Done()
				return nil, r.Context().Err()
			}),
		},
	}

	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()
	s.SetImgURLClient(client)
	s.SetImgURLConfig(imgurl.Config{Enabled: true, Token: "sk-cancel"})
	_ = s.DrainToasts()

	s.UploadToImgURL(fsops.Entry{Name: "slow.png", Path: imgPath, Size: 10})
	<-started
	s.CancelImgURLUpload()
	if s.ImgURLUpload == nil || !s.ImgURLUpload.Canceling {
		t.Fatalf("expected upload marked Canceling, got %+v", s.ImgURLUpload)
	}
	s.WaitAllAsync()
	if s.ImgURLUpload != nil {
		t.Fatalf("expected upload cleared after cancel, got %+v", s.ImgURLUpload)
	}
	toasts := s.DrainToasts()
	if len(toasts) == 0 || toasts[len(toasts)-1].IsError {
		t.Fatalf("expected non-error cancel toast, got %+v", toasts)
	}
}

func TestImgURLUploadTooLargeFastReject(t *testing.T) {
	dir := t.TempDir()
	called := false
	client := &imgurl.Client{
		BaseURL: "https://imgurl.test",
		HTTPClient: &http.Client{
			Transport: imgURLRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				called = true
				return mockImgURLJSON(http.StatusOK, `{}`), nil
			}),
		},
	}

	s := NewAppStateWithPath(dir)
	s.WaitAllAsync()
	s.SetImgURLClient(client)
	s.SetImgURLConfig(imgurl.Config{Enabled: true, Token: "sk-limit"})
	_ = s.DrainToasts()

	oversized := fsops.Entry{
		Name: "raw-photo.png",
		Path: filepath.Join(dir, "raw-photo.png"),
		Size: imgurl.MaxUploadSize + 1,
	}
	// 右键菜单仍然允许展示，但点击后本地直接拦截提示，不启动上传任务也不发起请求。
	if !s.CanUploadToImgURL(oversized) {
		t.Fatal("expected context menu item to remain visible for oversized image")
	}
	s.UploadToImgURL(oversized)
	if s.ImgURLUpload != nil {
		t.Fatalf("expected no upload task started for oversized image, got %+v", s.ImgURLUpload)
	}
	if called {
		t.Fatal("expected zero network requests for oversized image")
	}
	toasts := s.DrainToasts()
	if len(toasts) != 1 || !toasts[0].IsError || toasts[0].Title != i18n.T(s.Lang, i18n.ToastImgURLTooLarge) {
		t.Fatalf("expected oversized error toast, got %+v", toasts)
	}
}
