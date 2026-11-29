package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestAuthorityFormat(t *testing.T) {
	cookie := bytes.Repeat([]byte{7}, 16)
	b := authority(cookie)
	want := append([]byte{255, 255, 0, 0, 0, 2, '2', '0', 0, 18}, []byte("MIT-MAGIC-COOKIE-1")...)
	want = append(want, 0, 16)
	want = append(want, cookie...)
	if !bytes.Equal(b, want) {
		t.Fatalf("incorrect Xauthority encoding")
	}
}
func TestPrivateAuthorityAndNoAdoption(t *testing.T) {
	root := filepath.Join(t.TempDir(), "runtime")
	if err := prepare(root); err != nil {
		t.Fatal(err)
	}
	dir, _ := os.Stat(root)
	f, _ := os.Stat(filepath.Join(root, "Xauthority"))
	if dir.Mode().Perm() != 0700 || f.Mode().Perm() != 0600 {
		t.Fatal("unsafe modes")
	}
	before, _ := os.ReadFile(filepath.Join(root, "Xauthority"))
	if err := prepare(root); err == nil {
		t.Fatal("adopted existing state")
	}
	after, _ := os.ReadFile(filepath.Join(root, "Xauthority"))
	if !bytes.Equal(before, after) {
		t.Fatal("existing state overwritten")
	}
	link := filepath.Join(filepath.Dir(root), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if err := prepare(link); err == nil {
		t.Fatal("adopted symlink")
	}
}
