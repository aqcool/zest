package rightclick

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/zest-app/zest/internal/config"
)

func TestNewFileCollisionAndCreate(t *testing.T) {
	dir := t.TempDir()
	tpls := config.Default().RightClick.Templates

	p1, err := NewFile(dir, ".go", tpls)
	if err != nil {
		t.Fatalf("NewFile 1 failed: %v", err)
	}
	if filepath.Base(p1) != "untitled.go" {
		t.Fatalf("expected untitled.go, got %s", p1)
	}
	if _, err := os.Stat(p1); err != nil {
		t.Fatalf("expected created file to exist: %v", err)
	}

	p2, err := NewFile(dir, ".go", tpls)
	if err != nil {
		t.Fatalf("NewFile 2 failed: %v", err)
	}
	if filepath.Base(p2) != "untitled-1.go" {
		t.Fatalf("expected untitled-1.go on collision, got %s", p2)
	}
}

func TestComputeHashes(t *testing.T) {
	srcDir := t.TempDir()

	src := filepath.Join(srcDir, "hello.txt")
	if err := os.WriteFile(src, []byte("hello zest"), 0o644); err != nil {
		t.Fatal(err)
	}

	h, err := ComputeHashes(src)
	if err != nil {
		t.Fatalf("ComputeHashes failed: %v", err)
	}
	if h.Size != 10 || len(h.MD5) != 32 || len(h.SHA1) != 40 || len(h.SHA256) != 64 {
		t.Fatalf("unexpected hash result: %+v", h)
	}
}

func TestShredPathsSafetyGuard(t *testing.T) {
	if err := ShredPaths([]string{"/"}); err == nil {
		t.Fatal("expected ShredPaths to refuse root /")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if err := ShredPaths([]string{home}); err == nil {
			t.Fatalf("expected ShredPaths to refuse home directory %s", home)
		}
	}

	victim := filepath.Join(t.TempDir(), "temp.txt")
	if err := os.WriteFile(victim, []byte("bye"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ShredPaths([]string{victim}); err != nil {
		t.Fatalf("ShredPaths valid file failed: %v", err)
	}
	if _, err := os.Stat(victim); !os.IsNotExist(err) {
		t.Fatalf("expected file removed, stat err=%v", err)
	}
}

func TestExecuteURL(t *testing.T) {
	dir := t.TempDir()
	store, err := config.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	handled, created, err := ExecuteURL("zest://rc?action=new-file&dir="+dir+"&ext=.md", store)
	if err != nil || !handled {
		t.Fatalf("ExecuteURL new-file failed: handled=%v err=%v", handled, err)
	}
	if filepath.Base(created) != "untitled.md" {
		t.Fatalf("expected untitled.md, got %s", created)
	}
	if _, err := os.Stat(created); err != nil {
		t.Fatalf("expected created file %s to exist: %v", created, err)
	}

	p1 := filepath.Join(dir, "a.txt")
	p2 := filepath.Join(dir, "b.txt")
	handled, copied, err := ExecuteURL("zest://rc?action=copy-path&path="+p1+"&path="+p2, store)
	if err != nil || !handled {
		t.Fatalf("ExecuteURL copy-path failed: handled=%v err=%v", handled, err)
	}
	want := p1 + "\n" + p2
	if copied != want {
		t.Fatalf("copied paths = %q, want %q", copied, want)
	}

	handled, _, err = ExecuteURL("https://example.com/rc?action=new-file", store)
	if handled || err != nil {
		t.Fatalf("expected non-zest URL ignored, got handled=%v err=%v", handled, err)
	}
}

func TestNewFileOOXMLValidZip(t *testing.T) {
	dir := t.TempDir()
	tpls := config.Default().RightClick.Templates

	cases := []struct {
		ext      string
		wantPart string
	}{
		{".docx", "word/document.xml"},
		{".xlsx", "xl/worksheets/sheet1.xml"},
		{".pptx", "ppt/slides/slide1.xml"},
	}

	for _, tc := range cases {
		created, err := NewFile(dir, tc.ext, tpls)
		if err != nil {
			t.Fatalf("NewFile(%s) failed: %v", tc.ext, err)
		}
		zr, err := zip.OpenReader(created)
		if err != nil {
			t.Fatalf("zip.OpenReader(%s) failed: %v", created, err)
		}
		found := false
		for _, f := range zr.File {
			if f.Name == tc.wantPart {
				found = true
				break
			}
		}
		_ = zr.Close()
		if !found {
			t.Fatalf("expected %s to contain %s", created, tc.wantPart)
		}
	}
}
