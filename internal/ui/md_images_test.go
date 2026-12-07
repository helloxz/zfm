package zfmui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"github.com/egoist/mygo/ui"

	"zfm/internal/fsops"
)

// writeTestPNG 生成一张纯色测试图，避免依赖外部图片资源。
func writeTestPNG(t *testing.T, path string, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write png: %v", err)
	}
	return buf.Bytes()
}

func TestMDImageLoaderLocalPaths(t *testing.T) {
	root := t.TempDir()
	writeTestPNG(t, filepath.Join(root, "logo.png"), 64, 48)
	writeTestPNG(t, filepath.Join(root, "a b.png"), 32, 32)
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}

	l := newMDImageLoader(t.Context(), root, "")
	defer l.Close()

	src, err := l.Load("logo.png")
	if err != nil {
		t.Fatalf("load relative image: %v", err)
	}
	bmp, ok := src.(*ui.Bitmap)
	if !ok {
		t.Fatalf("expected *ui.Bitmap, got %T", src)
	}
	if w, h := bmp.Size(); w != 64 || h != 48 {
		t.Fatalf("bitmap size = %dx%d, want 64x48", w, h)
	}

	// 空格文件名在 Markdown 里通常写成 %20，需要解码。
	if _, err := l.Load("a%20b.png"); err != nil {
		t.Fatalf("load percent-escaped path: %v", err)
	}

	// file:// 绝对路径。
	if _, err := l.Load("file://" + filepath.Join(root, "logo.png")); err != nil {
		t.Fatalf("load file url: %v", err)
	}

	if _, err := l.Load("note.txt"); !errors.Is(err, errMDImageUnsupported) {
		t.Fatalf("unsupported extension error = %v", err)
	}
	if _, err := l.Load("missing.png"); err == nil {
		t.Fatal("expected error for missing image")
	}
}

func TestMDImageLoaderSVGAndDataURI(t *testing.T) {
	root := t.TempDir()
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="#fff"/></svg>`)
	if err := os.WriteFile(filepath.Join(root, "icon.svg"), svg, 0o644); err != nil {
		t.Fatal(err)
	}
	l := newMDImageLoader(t.Context(), root, "")
	defer l.Close()

	src, err := l.Load("icon.svg")
	if err != nil {
		t.Fatalf("load svg: %v", err)
	}
	if _, ok := src.(*ui.SVG); !ok {
		t.Fatalf("expected *ui.SVG, got %T", src)
	}

	pngData := writeTestPNG(t, filepath.Join(root, "dot.png"), 4, 4)
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngData)
	if _, err := l.Load(dataURI); err != nil {
		t.Fatalf("load data uri: %v", err)
	}

	if _, err := l.Load("data:image/png,notbase64"); !errors.Is(err, errMDImageUnsupported) {
		t.Fatalf("non-base64 data uri error = %v", err)
	}
}

func TestMDImageLoaderHTTPCacheAndRevalidate(t *testing.T) {
	pngData := writeTestPNG(t, filepath.Join(t.TempDir(), "remote.png"), 40, 30)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(pngData)
	}))
	defer srv.Close()
	url := srv.URL + "/logo.png"
	cacheDir := t.TempDir()

	l1 := newMDImageLoader(t.Context(), "", cacheDir)
	if _, err := l1.Load(url); err != nil {
		t.Fatalf("first load: %v", err)
	}
	l1.Close()
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests after first load = %d, want 1", got)
	}

	// 新会话命中磁盘缓存且仍在新鲜期内，不应再发请求。
	l2 := newMDImageLoader(t.Context(), "", cacheDir)
	if _, err := l2.Load(url); err != nil {
		t.Fatalf("cached load: %v", err)
	}
	l2.Close()
	if got := requests.Load(); got != 1 {
		t.Fatalf("fresh cache made a request: %d", got)
	}

	// 手动把元数据改为过期，验证条件请求走 304 并复用正文。
	_, metaPath := l2.cachePaths(url)
	meta := readMDMeta(t, metaPath)
	meta.FreshUntil = time.Now().Add(-time.Hour)
	writeMDMeta(t, metaPath, meta)

	l3 := newMDImageLoader(t.Context(), "", cacheDir)
	if _, err := l3.Load(url); err != nil {
		t.Fatalf("revalidate load: %v", err)
	}
	l3.Close()
	if got := requests.Load(); got != 2 {
		t.Fatalf("revalidation requests = %d, want 2", got)
	}
}

func TestMDImageLoaderStaleFallbackWhenOffline(t *testing.T) {
	pngData := writeTestPNG(t, filepath.Join(t.TempDir(), "remote.png"), 16, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(pngData)
	}))
	url := srv.URL + "/logo.png"
	cacheDir := t.TempDir()

	l1 := newMDImageLoader(t.Context(), "", cacheDir)
	if _, err := l1.Load(url); err != nil {
		t.Fatalf("prime cache: %v", err)
	}
	l1.Close()

	// 过期 + 源站不可达：应回退到磁盘里的陈旧副本。
	_, metaPath := l1.cachePaths(url)
	meta := readMDMeta(t, metaPath)
	meta.FreshUntil = time.Now().Add(-time.Hour)
	writeMDMeta(t, metaPath, meta)
	srv.Close()

	l2 := newMDImageLoader(t.Context(), "", cacheDir)
	defer l2.Close()
	if _, err := l2.Load(url); err != nil {
		t.Fatalf("stale fallback failed: %v", err)
	}
}

func TestMDImageLoaderGuardsAndBudget(t *testing.T) {
	root := t.TempDir()
	writeTestPNG(t, filepath.Join(root, "huge-wide.png"), fsops.MaxPreviewImageDimension+1, 1)
	writeTestPNG(t, filepath.Join(root, "wide.png"), 2000, 100)
	writeTestPNG(t, filepath.Join(root, "ok.png"), 20, 20)

	// 稀疏文件模拟超过 10 MiB 的图片，读取前的体积检查应直接拒绝。
	bigPath := filepath.Join(root, "big.png")
	bigFile, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := bigFile.Truncate(mdPreviewMaxBytes + 1); err != nil {
		t.Fatal(err)
	}
	bigFile.Close()

	l := newMDImageLoader(t.Context(), root, "")
	defer l.Close()

	if _, err := l.Load("huge-wide.png"); !errors.Is(err, errMDImageTooManyPixels) {
		t.Fatalf("oversized image error = %v", err)
	}
	if _, err := l.Load("big.png"); !errors.Is(err, errMDImageTooLarge) {
		t.Fatalf("over-10MiB image error = %v", err)
	}

	// 单边解码上限 1600px：2000×100 应缩到 1600×80。
	src, err := l.Load("wide.png")
	if err != nil {
		t.Fatalf("load wide image: %v", err)
	}
	if w, h := src.(*ui.Bitmap).Size(); w != 1600 || h != 80 {
		t.Fatalf("scaled size = %dx%d, want 1600x80", w, h)
	}

	// 预算耗尽后仍应先降级到 1024px，再失败；这里直接占满并锁死张数。
	l.mu.Lock()
	l.rasters = mdPreviewMaxRasters
	l.mu.Unlock()
	if _, err := l.Load("ok.png"); !errors.Is(err, errMDImageBudget) {
		t.Fatalf("budget error = %v", err)
	}
}

func TestMDImageLoaderCloseCancelsDownload(t *testing.T) {
	started := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
	}))
	defer srv.Close()

	l := newMDImageLoader(t.Context(), "", "")
	errCh := make(chan error, 1)
	go func() {
		_, err := l.Load(srv.URL + "/slow.png")
		errCh <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("download did not start")
	}
	l.Close()
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("expected canceled download to fail")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("download was not canceled by Close")
	}
}

func TestPruneMDImageCache(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i, name := range []string{"a", "b", "c"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, bytes.Repeat([]byte{0x1}, 100), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(path+".json", []byte("{}"), 0o644)
		stamp := now.Add(time.Duration(i-3) * time.Hour) // a 最旧
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	pruneMDImageCache(dir, 200)

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			kept = append(kept, entry.Name())
		}
	}
	if len(kept) != 2 {
		t.Fatalf("kept %d files (%v), want 2", len(kept), kept)
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); !os.IsNotExist(err) {
		t.Fatal("oldest cache entry should be pruned")
	}
}

func readMDMeta(t *testing.T, path string) mdImageMeta {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read meta: %v", err)
	}
	var meta mdImageMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		t.Fatalf("decode meta: %v", err)
	}
	return meta
}

func writeMDMeta(t *testing.T, path string, meta mdImageMeta) {
	t.Helper()
	data, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestMDImageLoaderReleasesBitmaps 验证关闭会话后位图不再被加载器持有，
// 关闭预览即可由 GC 回收像素（GPU 纹理随后由渲染器的弱引用清扫）。
func TestMDImageLoaderReleasesBitmaps(t *testing.T) {
	root := t.TempDir()
	writeTestPNG(t, filepath.Join(root, "logo.png"), 64, 64)

	l := newMDImageLoader(t.Context(), root, "")
	src, err := l.Load("logo.png")
	if err != nil {
		t.Fatal(err)
	}
	bmp := src.(*ui.Bitmap)
	ref := weak.Make(bmp)
	l.Close()
	bmp = nil
	src = nil

	runtime.GC()
	runtime.GC()
	if ref.Value() != nil {
		t.Fatal("bitmap is still reachable after closing the preview loader")
	}
}
