package ufsr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenImageLazyDoesNotBufferWholeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lazy.ufsr")
	payload := make([]byte, 256*1024)
	for i := range payload {
		payload[i] = byte(i)
	}
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	for _, writable := range []bool{false, true} {
		img, err := OpenImage(path, writable)
		if err != nil {
			t.Fatalf("writable=%v: %v", writable, err)
		}
		if img.data != nil {
			_ = img.Close()
			t.Fatalf("writable=%v: image buffered into RAM, len=%d", writable, len(img.data))
		}
		if img.file == nil {
			_ = img.Close()
			t.Fatalf("writable=%v: missing file handle", writable)
		}
		if img.Size() != len(payload) {
			_ = img.Close()
			t.Fatalf("writable=%v: size=%d", writable, img.Size())
		}
		got := img.Read(100, 4)
		if len(got) != 4 || got[0] != payload[100] || got[3] != payload[103] {
			_ = img.Close()
			t.Fatalf("writable=%v: read %v", writable, got)
		}
		if err := img.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpenImageWritableCreatesMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.ufsr")
	img, err := OpenImage(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("writable open must create image: %v", err)
	}
	if img.Size() != 0 {
		t.Fatalf("new image size=%d", img.Size())
	}
}

func TestOpenImageReadOnlyMissingFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.ufsr")
	if _, err := OpenImage(path, false); err == nil {
		t.Fatal("read-only open of missing image must fail")
	}
}

func TestImageWriteSyncPersistsWithoutChangingUntouchedBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "patch.ufsr")
	seed := make([]byte, 64*1024)
	for i := range seed {
		seed[i] = byte(i)
	}
	if err := os.WriteFile(path, seed, 0o644); err != nil {
		t.Fatal(err)
	}

	img, err := OpenImage(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := img.Write(10, []byte("WXYZ")); err != nil {
		t.Fatal(err)
	}
	if err := img.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := img.Close(); err != nil {
		t.Fatal(err)
	}

	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(onDisk) != len(seed) {
		t.Fatalf("size changed: %d -> %d", len(seed), len(onDisk))
	}
	if string(onDisk[10:14]) != "WXYZ" {
		t.Fatalf("patched bytes mismatch: %q", onDisk[10:14])
	}
	if onDisk[9] != seed[9] || onDisk[14] != seed[14] {
		t.Fatal("untouched neighbour bytes were rewritten")
	}

	reopened, err := OpenImage(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got := reopened.Read(10, 4)
	if string(got) != "WXYZ" {
		t.Fatalf("reopen mismatch: %q", got)
	}
}

func TestImageTruncateGrowZerosAndShrinkPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trunc.ufsr")
	img, err := OpenImage(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()

	if err := img.Write(0, []byte("abcdef")); err != nil {
		t.Fatal(err)
	}
	if err := img.Truncate(-1); err == nil {
		t.Fatal("negative truncate must fail")
	}
	if err := img.Truncate(10); err != nil {
		t.Fatal(err)
	}
	if img.Size() != 10 {
		t.Fatalf("grown size=%d", img.Size())
	}
	tail := img.Read(6, 4)
	if len(tail) != 4 || tail[0] != 0 || tail[1] != 0 || tail[2] != 0 || tail[3] != 0 {
		t.Fatalf("grow must zero new bytes: %v", tail)
	}
	if err := img.Truncate(3); err != nil {
		t.Fatal(err)
	}
	if err := img.Sync(); err != nil {
		t.Fatal(err)
	}

	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(onDisk) != "abc" {
		t.Fatalf("disk after shrink: %q", onDisk)
	}
}

func TestImageWriteGrowsAndKeepsPrefix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grow.ufsr")
	img, err := OpenImage(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()

	if err := img.Write(0, []byte("head")); err != nil {
		t.Fatal(err)
	}
	if err := img.Write(8, []byte("tail")); err != nil {
		t.Fatal(err)
	}
	if img.Size() != 12 {
		t.Fatalf("size=%d", img.Size())
	}
	if string(img.Read(0, 4)) != "head" {
		t.Fatal("prefix lost after grow")
	}
	gap := img.Read(4, 4)
	if gap[0] != 0 || gap[1] != 0 || gap[2] != 0 || gap[3] != 0 {
		t.Fatalf("gap must be zeros: %v", gap)
	}
	if string(img.Read(8, 4)) != "tail" {
		t.Fatal("tail mismatch")
	}
}

func TestImageReadOnlyGuards(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ro.ufsr")
	if err := os.WriteFile(path, []byte("ro-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	img, err := OpenImage(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	if err := img.Write(0, []byte("x")); err == nil {
		t.Fatal("write must fail on read-only image")
	}
	if err := img.Truncate(1); err == nil {
		t.Fatal("truncate must fail on read-only image")
	}
	if err := img.Sync(); err != nil {
		t.Fatalf("sync on read-only must be noop: %v", err)
	}
}

func TestImageReloadFromDiskReopensReplacedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "replace.ufsr")
	if err := os.WriteFile(path, []byte("old-image"), 0o644); err != nil {
		t.Fatal(err)
	}
	img, err := OpenImage(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("new-image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := img.reopenWritable(); err != nil {
		t.Fatal(err)
	}
	if err := img.Write(0, []byte("NEW")); err != nil {
		t.Fatal(err)
	}
	if err := img.Sync(); err != nil {
		t.Fatal(err)
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(onDisk) != "NEW-image" {
		t.Fatalf("write after inode replace landed in stale fd: %q", onDisk)
	}
}

func TestImageRefreshSizeReloadsWhenDiskGrows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "refresh.ufsr")
	if err := os.WriteFile(path, []byte("ab"), 0o644); err != nil {
		t.Fatal(err)
	}
	img, err := OpenImage(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	if err := os.WriteFile(path, []byte("abcd"), 0o644); err != nil {
		t.Fatal(err)
	}
	if img.RefreshSize() != 4 {
		t.Fatalf("refresh size=%d", img.Size())
	}
	if string(img.Read(0, 4)) != "abcd" {
		t.Fatalf("reloaded content: %q", img.Read(0, 4))
	}
}

func TestImageRepeatedSmallSyncKeepsDiskContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "repeat.ufsr")
	img, err := OpenImage(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()

	payload := make([]byte, 256*1024)
	for i := range payload {
		payload[i] = 7
	}
	if err := img.Write(0, payload); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if err := img.Write(i, []byte{byte(i + 1)}); err != nil {
			t.Fatal(err)
		}
		if err := img.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(onDisk) != len(payload) {
		t.Fatalf("size=%d", len(onDisk))
	}
	for i := 0; i < 20; i++ {
		if onDisk[i] != byte(i+1) {
			t.Fatalf("byte %d = %d", i, onDisk[i])
		}
	}
	if onDisk[20] != 7 {
		t.Fatal("untouched payload changed")
	}
}
