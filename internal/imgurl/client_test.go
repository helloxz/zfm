package imgurl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestIsSupportedExt(t *testing.T) {
	supported := []string{"a.jpg", "a.JPEG", "b.png", "c.gif", "d.bmp", "e.WebP", "f.ico"}
	for _, name := range supported {
		if !IsSupportedExt(name) {
			t.Errorf("expected %q to be supported", name)
		}
	}
	unsupported := []string{"a.svg", "a.heic", "a.avif", "a.txt", "a.pdf", "noext", ""}
	for _, name := range unsupported {
		if IsSupportedExt(name) {
			t.Errorf("expected %q to be unsupported", name)
		}
	}
}

func TestFormatLink(t *testing.T) {
	raw := "https://www.imgurl.org/2026/12/13/demo.png"
	if got := FormatLink(CopyFormatURL, raw, "photo.png"); got != raw {
		t.Fatalf("URL format mismatch: got %q", got)
	}
	if got := FormatLink(CopyFormatMarkdown, raw, "my [photo].png"); got != "![my photo.png]("+raw+")" {
		t.Fatalf("Markdown format mismatch: got %q", got)
	}
	if got := FormatLink(CopyFormatHTML, raw, `a"b<c>.png`); got != `<img src="`+raw+`" alt="a&#34;b&lt;c&gt;.png" />` {
		t.Fatalf("HTML format mismatch: got %q", got)
	}
	if got := FormatLink(CopyFormatBBCode, raw, "photo.png"); got != "[img]"+raw+"[/img]" {
		t.Fatalf("BBCode format mismatch: got %q", got)
	}
}

func TestClientListAlbums(t *testing.T) {
	client := &Client{
		BaseURL: "https://imgurl.test",
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v3/album_list" {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer sk-test-token" {
					return jsonResponse(http.StatusUnauthorized, `{"code":401,"msg":"invalid token"}`), nil
				}
				return jsonResponse(http.StatusOK, `{"code":200,"msg":"success","data":{"items":[{"album_id":1,"name":"默认相册"},{"album_id":5,"name":"博客配图"},{"album_id":5,"name":"重复ID"}]}}`), nil
			}),
		},
	}

	albums, err := client.ListAlbums(context.Background(), "sk-test-token")
	if err != nil {
		t.Fatalf("ListAlbums failed: %v", err)
	}
	if len(albums) != 2 || albums[0].ID != 1 || albums[1].ID != 5 || albums[1].Name != "博客配图" {
		t.Fatalf("unexpected albums: %+v", albums)
	}

	if _, err := client.ListAlbums(context.Background(), "sk-wrong"); err == nil || !strings.Contains(err.Error(), "invalid token") {
		t.Fatalf("expected invalid token error, got %v", err)
	}
}

func TestClientUploadAndProgress(t *testing.T) {
	imgBytes := bytes.Repeat([]byte{0x89, 0x50, 0x4E, 0x47}, 32<<10) // 128KB
	imgPath := filepath.Join(t.TempDir(), "cover.png")
	if err := os.WriteFile(imgPath, imgBytes, 0o644); err != nil {
		t.Fatalf("write temp image: %v", err)
	}

	client := &Client{
		BaseURL: "https://imgurl.test",
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/v3/upload" {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer sk-upload-key" {
					t.Fatalf("unexpected auth header: %q", got)
				}
				rawBody, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("read body: %v", err)
				}
				if int64(len(rawBody)) != r.ContentLength {
					t.Fatalf("ContentLength mismatch: header=%d actual=%d", r.ContentLength, len(rawBody))
				}
				r.Body = io.NopCloser(bytes.NewReader(rawBody))
				mr, err := r.MultipartReader()
				if err != nil {
					t.Fatalf("MultipartReader: %v", err)
				}
				var gotParams UploadOptions
				var gotFile []byte
				var gotFileName string
				for {
					part, err := mr.NextPart()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatalf("NextPart: %v", err)
					}
					data, err := io.ReadAll(part)
					if err != nil {
						t.Fatalf("read part: %v", err)
					}
					switch part.FormName() {
					case "params":
						if err := json.Unmarshal(data, &gotParams); err != nil {
							t.Fatalf("unmarshal params: %v", err)
						}
					case "file":
						gotFile = data
						gotFileName = part.FileName()
					}
				}
				if gotParams.AlbumID != 7 || !gotParams.Compress || !gotParams.Dedup {
					t.Fatalf("unexpected params: %+v", gotParams)
				}
				if gotFileName != "cover.png" || !bytes.Equal(gotFile, imgBytes) {
					t.Fatalf("uploaded file mismatch: name=%q len=%d", gotFileName, len(gotFile))
				}
				return jsonResponse(http.StatusOK, `{"code":200,"msg":"success","data":{"imgid":"abc123","url":"https://www.imgurl.org/2026/12/13/abc123.png","filename":"cover.png","size":131072}}`), nil
			}),
		},
	}

	var sawProcessing bool
	var maxSent int64
	res, err := client.Upload(
		context.Background(),
		"sk-upload-key",
		imgPath,
		UploadOptions{AlbumID: 7, Compress: true, Dedup: true},
		func(p UploadProgress) {
			if p.SentBytes > maxSent {
				maxSent = p.SentBytes
			}
			if p.Processing {
				sawProcessing = true
			}
		},
	)
	if err != nil {
		t.Fatalf("Upload failed: %v", err)
	}
	if res.URL != "https://www.imgurl.org/2026/12/13/abc123.png" {
		t.Fatalf("unexpected result url: %+v", res)
	}
	if maxSent != int64(len(imgBytes)) || !sawProcessing {
		t.Fatalf("expected full progress and processing phase, got maxSent=%d sawProcessing=%v", maxSent, sawProcessing)
	}
}

func TestClientUploadRejectsOversizedAndEmptyWithoutNetwork(t *testing.T) {
	dir := t.TempDir()
	emptyPath := filepath.Join(dir, "empty.png")
	if err := os.WriteFile(emptyPath, nil, 0o644); err != nil {
		t.Fatalf("write empty file: %v", err)
	}
	bigPath := filepath.Join(dir, "huge.png")
	f, err := os.Create(bigPath)
	if err != nil {
		t.Fatalf("create huge file: %v", err)
	}
	if err := f.Truncate(MaxUploadSize + 1); err != nil {
		_ = f.Close()
		t.Fatalf("truncate huge file: %v", err)
	}
	_ = f.Close()

	called := false
	client := &Client{
		BaseURL: "https://imgurl.test",
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				called = true
				return jsonResponse(http.StatusOK, `{}`), nil
			}),
		},
	}

	if _, err := client.Upload(context.Background(), "sk-test", emptyPath, UploadOptions{}, nil); !errors.Is(err, ErrEmptyFile) {
		t.Fatalf("expected ErrEmptyFile, got %v", err)
	}
	if _, err := client.Upload(context.Background(), "sk-test", bigPath, UploadOptions{}, nil); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("expected ErrFileTooLarge, got %v", err)
	}
	if called {
		t.Fatal("network transport must not be called for empty or oversized files")
	}
}
