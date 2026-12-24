package ufsr

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestWritableMissKeepsIndex(t *testing.T) {
	img := filepath.Join(t.TempDir(), "app.ufsr")
	buildImageViaPHP(t, img, map[string]string{"hello.txt": "Hi\n"})

	raw, err := os.ReadFile(img)
	if err != nil {
		t.Fatal(err)
	}
	before := binary.LittleEndian.Uint64(raw[16:24])
	if before == 0 {
		t.Skip("php packer wrote no index")
	}

	u, err := FromFile(img, PackMount, true)
	if err != nil {
		t.Fatal(err)
	}
	if info := u.GetInfo(PackMount + "/missing.txt"); info != nil && info.Exists() {
		t.Fatal("missing path must stay missing")
	}
	raw, err = os.ReadFile(img)
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint64(raw[16:24]) != before {
		t.Fatal("writable miss must keep path index")
	}
	got := u.GetContent(PackMount+"/hello.txt", nil)
	if got == nil || *got != "Hi\n" {
		t.Fatalf("content after miss: %v", got)
	}
}
