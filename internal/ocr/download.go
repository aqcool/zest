package ocr

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ortNuGetURL = "https://api.nuget.org/v3-flatcontainer/microsoft.ml.onnxruntime/1.23.2/microsoft.ml.onnxruntime.1.23.2.nupkg"

	detModelPath = "PaddlePaddle/PP-OCRv6_small_det_onnx/resolve/main/inference.onnx"
	recModelPath = "PaddlePaddle/PP-OCRv6_small_rec_onnx/resolve/main/inference.onnx"
	recDictPath  = "PaddlePaddle/PP-OCRv6_small_rec_onnx/resolve/main/inference.yml"
)

// AssetPaths 保存本地就绪的 ONNX Runtime 动态库及 PP-OCRv6 模型与词表路径。
type AssetPaths struct {
	LibPath  string
	DetPath  string
	RecPath  string
	DictPath string
}

var ensureAssetsMu sync.Mutex

// ResolveDir 解析本地 OCR 缓存目录（优先调用方指定，其次 ZEST_OCR_DIR，默认 <UserConfigDir>/Zest/ocr）。
func ResolveDir(override string) (string, error) {
	if p := strings.TrimSpace(override); p != "" {
		return p, nil
	}
	if p := strings.TrimSpace(os.Getenv("ZEST_OCR_DIR")); p != "" {
		return p, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Zest", "ocr"), nil
}

func platformLibSpec(goos, goarch string) (localName string, zipEntry string, err error) {
	switch goos + "/" + goarch {
	case "darwin/arm64":
		return "libonnxruntime.dylib", "runtimes/osx-arm64/native/libonnxruntime.dylib", nil
	case "darwin/amd64":
		return "libonnxruntime.dylib", "runtimes/osx-x64/native/libonnxruntime.dylib", nil
	case "windows/amd64":
		return "onnxruntime.dll", "runtimes/win-x64/native/onnxruntime.dll", nil
	case "windows/arm64":
		return "onnxruntime.dll", "runtimes/win-arm64/native/onnxruntime.dll", nil
	case "linux/amd64":
		return "libonnxruntime.so", "runtimes/linux-x64/native/libonnxruntime.so", nil
	case "linux/arm64":
		return "libonnxruntime.so", "runtimes/linux-arm64/native/libonnxruntime.so", nil
	default:
		return "", "", fmt.Errorf("ocr: unsupported platform %s/%s", goos, goarch)
	}
}

func fileReady(path string, minBytes int64) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() >= minBytes
}

// EnsureAssets 确保当前平台所需的 ONNX Runtime 动态库和 PP-OCRv6 Small 模型及词表全部就绪；缺失项按需自动下载。
func EnsureAssets(ctx context.Context, dir string, onProgress func(stage string, pct float64)) (AssetPaths, error) {
	resolved, err := ResolveDir(dir)
	if err != nil {
		return AssetPaths{}, err
	}
	libName, zipEntry, err := platformLibSpec(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return AssetPaths{}, err
	}

	paths := AssetPaths{
		LibPath:  filepath.Join(resolved, libName),
		DetPath:  filepath.Join(resolved, "det.onnx"),
		RecPath:  filepath.Join(resolved, "rec.onnx"),
		DictPath: filepath.Join(resolved, "rec.yml"),
	}

	ensureAssetsMu.Lock()
	defer ensureAssetsMu.Unlock()

	if err := os.MkdirAll(resolved, 0o755); err != nil {
		return AssetPaths{}, err
	}

	report := func(stage string, pct float64) {
		if onProgress != nil {
			onProgress(stage, pct)
		}
	}

	if !fileReady(paths.LibPath, 1<<20) {
		report("正在下载 ONNX Runtime", 0.05)
		if err := downloadORTLibrary(ctx, ortNuGetURL, zipEntry, paths.LibPath, func(p float64) {
			report("正在下载 ONNX Runtime", 0.05+0.25*p)
		}); err != nil {
			return AssetPaths{}, err
		}
	}

	if !fileReady(paths.DetPath, 1<<18) {
		report("正在下载 PP-OCRv6 检测模型", 0.30)
		if err := downloadHFWithMirror(ctx, detModelPath, paths.DetPath, func(p float64) {
			report("正在下载 PP-OCRv6 检测模型", 0.30+0.25*p)
		}); err != nil {
			return AssetPaths{}, err
		}
	}

	if !fileReady(paths.RecPath, 1<<18) {
		report("正在下载 PP-OCRv6 识别模型", 0.55)
		if err := downloadHFWithMirror(ctx, recModelPath, paths.RecPath, func(p float64) {
			report("正在下载 PP-OCRv6 识别模型", 0.55+0.35*p)
		}); err != nil {
			return AssetPaths{}, err
		}
	}

	if !fileReady(paths.DictPath, 1<<10) {
		report("正在下载 PP-OCRv6 词表", 0.90)
		if err := downloadHFWithMirror(ctx, recDictPath, paths.DictPath, func(p float64) {
			report("正在下载 PP-OCRv6 词表", 0.90+0.08*p)
		}); err != nil {
			return AssetPaths{}, err
		}
	}

	report("模型准备就绪", 1.0)
	return paths, nil
}

func downloadHFWithMirror(ctx context.Context, repoPath, dst string, onFrac func(float64)) error {
	hosts := []string{
		"https://huggingface.co/",
		"https://hf-mirror.com/",
	}
	var lastErr error
	for _, host := range hosts {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := downloadToFile(ctx, host+repoPath, dst, onFrac); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return lastErr
}

func downloadToFile(ctx context.Context, rawURL, dst string, onFrac func(float64)) error {
	client := &http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Zest-OCR/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("ocr: download %s returned HTTP %d", rawURL, resp.StatusCode)
	}

	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	total := resp.ContentLength
	var written int64
	buf := make([]byte, 64*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				_ = f.Close()
				_ = os.Remove(tmp)
				return wErr
			}
			written += int64(n)
			if total > 0 && onFrac != nil {
				frac := float64(written) / float64(total)
				if frac > 1 {
					frac = 1
				}
				onFrac(frac)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return readErr
		}
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func downloadORTLibrary(ctx context.Context, nupkgURL, entryName, dst string, onFrac func(float64)) error {
	client := &http.Client{Timeout: 2 * time.Minute}
	size, err := remoteContentLength(ctx, client, nupkgURL)
	if err != nil {
		return err
	}
	ra := newHTTPRangeReader(ctx, client, nupkgURL, size)
	zr, err := zip.NewReader(ra, size)
	if err != nil {
		return fmt.Errorf("ocr: inspect ONNX Runtime package: %w", err)
	}

	var target *zip.File
	for _, f := range zr.File {
		if f.Name == entryName {
			target = f
			break
		}
	}
	if target == nil {
		return fmt.Errorf("ocr: runtime entry %q not found in package", entryName)
	}

	rc, err := target.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	tmp := dst + ".tmp"
	mode := os.FileMode(0o644)
	if runtime.GOOS != "windows" {
		mode = 0o755
	}
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}

	uncomp := int64(target.UncompressedSize64)
	var written int64
	buf := make([]byte, 64*1024)
	for {
		n, readErr := rc.Read(buf)
		if n > 0 {
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				_ = out.Close()
				_ = os.Remove(tmp)
				return wErr
			}
			written += int64(n)
			if uncomp > 0 && onFrac != nil {
				frac := float64(written) / float64(uncomp)
				if frac > 1 {
					frac = 1
				}
				onFrac(frac)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = out.Close()
			_ = os.Remove(tmp)
			return readErr
		}
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func remoteContentLength(ctx context.Context, client *http.Client, url string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Zest-OCR/1.0")
	resp, err := client.Do(req)
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.ContentLength > 0 {
			return resp.ContentLength, nil
		}
	}

	req2, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req2.Header.Set("User-Agent", "Zest-OCR/1.0")
	req2.Header.Set("Range", "bytes=0-0")
	resp2, err := client.Do(req2)
	if err != nil {
		return 0, err
	}
	defer resp2.Body.Close()
	cr := resp2.Header.Get("Content-Range")
	if idx := strings.LastIndex(cr, "/"); idx >= 0 {
		if total, err := strconv.ParseInt(strings.TrimSpace(cr[idx+1:]), 10, 64); err == nil && total > 0 {
			return total, nil
		}
	}
	return 0, errors.New("ocr: remote package does not support byte range length discovery")
}

type rangeChunk struct {
	start int64
	data  []byte
}

type httpRangeReader struct {
	ctx    context.Context
	client *http.Client
	url    string
	size   int64

	mu     sync.Mutex
	chunks []rangeChunk
}

func newHTTPRangeReader(ctx context.Context, client *http.Client, url string, size int64) *httpRangeReader {
	return &httpRangeReader{
		ctx:    ctx,
		client: client,
		url:    url,
		size:   size,
	}
}

func (r *httpRangeReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= r.size {
		return 0, io.EOF
	}
	want := len(p)
	if off+int64(want) > r.size {
		want = int(r.size - off)
	}
	readTotal := 0
	for readTotal < want {
		curOff := off + int64(readTotal)
		chunk, err := r.getChunk(curOff)
		if err != nil {
			return readTotal, err
		}
		rel := int(curOff - chunk.start)
		n := copy(p[readTotal:want], chunk.data[rel:])
		if n == 0 {
			return readTotal, io.EOF
		}
		readTotal += n
	}
	if readTotal < len(p) {
		return readTotal, io.EOF
	}
	return readTotal, nil
}

func (r *httpRangeReader) getChunk(off int64) (rangeChunk, error) {
	const blockSize = int64(256 * 1024)
	r.mu.Lock()
	for _, ch := range r.chunks {
		if off >= ch.start && off < ch.start+int64(len(ch.data)) {
			r.mu.Unlock()
			return ch, nil
		}
	}
	r.mu.Unlock()

	aligned := (off / blockSize) * blockSize
	end := aligned + blockSize - 1
	if end >= r.size {
		end = r.size - 1
	}

	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return rangeChunk{}, err
	}
	req.Header.Set("User-Agent", "Zest-OCR/1.0")
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", aligned, end))

	resp, err := r.client.Do(req)
	if err != nil {
		return rangeChunk{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		return rangeChunk{}, fmt.Errorf("ocr: range GET %d-%d returned HTTP %d", aligned, end, resp.StatusCode)
	}

	var buf bytes.Buffer
	buf.Grow(int(end - aligned + 1))
	if _, err := io.Copy(&buf, resp.Body); err != nil {
		return rangeChunk{}, err
	}
	ch := rangeChunk{start: aligned, data: buf.Bytes()}
	if resp.StatusCode == http.StatusOK && int64(len(ch.data)) > aligned {
		ch = rangeChunk{start: 0, data: ch.data}
	}

	r.mu.Lock()
	if len(r.chunks) >= 12 {
		copy(r.chunks, r.chunks[1:])
		r.chunks = r.chunks[:len(r.chunks)-1]
	}
	r.chunks = append(r.chunks, ch)
	r.mu.Unlock()
	return ch, nil
}
