package window

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func zipped(t *testing.T, name, content string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte(content))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestUnpack(t *testing.T) {
	dir := t.TempDir()
	if exe, err := unpack(dir, nil); exe != "" || err != nil {
		t.Errorf("a build without a window: %q, %v", exe, err)
	}
	for _, version := range []string{"one", "one", "two"} {
		exe, err := unpack(dir, zipped(t, program, version))
		if err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(exe); err != nil || string(b) != version {
			t.Errorf("got %s, %v; want %s", b, err, version)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, folder, "*")); len(left) != 1 {
		t.Errorf("left %v", left)
	}
	if _, err := unpack(dir, zipped(t, "../evil.exe", "x")); err == nil {
		t.Error("unpacked outside the folder")
	}
	if exe, err := unpack(dir, zipped(t, program, "two")); err != nil || exe == "" {
		t.Errorf("a bad zip broke what was there: %v", err)
	}
}
