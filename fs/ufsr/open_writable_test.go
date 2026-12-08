package ufsr

import (
	"testing"

	ufs "github.com/raidkon-world/unified-sdk-go/fs"
)

func TestOpenAppendCreatesAndAppends(t *testing.T) {
	u, mount := openWritableFlysystemFixture(t)
	path := mount + "/src/Local/embed-append.log"
	if ok := u.Mkdir(mount+"/src/Local", &ufs.DirOption{Recursive: true, Mode: 0o755}); ok == nil || !*ok {
		t.Fatalf("mkdir failed: %v", ok)
	}

	stream := u.Open(path, "ab", nil)
	if stream == nil {
		t.Fatal("open ab returned nil")
	}
	if !stream.IsWritable() {
		t.Fatal("stream not writable")
	}
	if n := stream.Write([]byte("line1\n")); n != 6 {
		t.Fatalf("write line1: got %d", n)
	}
	if n := stream.Write([]byte("line2\n")); n != 6 {
		t.Fatalf("write line2: got %d", n)
	}
	stream.Close()

	got := u.GetContent(path, nil)
	if got == nil || *got != "line1\nline2\n" {
		t.Fatalf("content mismatch: %#v", got)
	}
}

func TestOpenWriteTruncates(t *testing.T) {
	u, mount := openWritableFlysystemFixture(t)
	path := mount + "/src/Local/embed-truncate.txt"
	if n := u.PutContent(path, "old-data", nil); n == nil {
		t.Fatal("seed putContent failed")
	}

	stream := u.Open(path, "wb", nil)
	if stream == nil {
		t.Fatal("open wb returned nil")
	}
	if n := stream.Write([]byte("new")); n != 3 {
		t.Fatalf("write new: got %d", n)
	}
	stream.Close()

	got := u.GetContent(path, nil)
	if got == nil || *got != "new" {
		t.Fatalf("content mismatch: %#v", got)
	}
}

func TestOpenReadWriteSeekAndOverwrite(t *testing.T) {
	u, mount := openWritableFlysystemFixture(t)
	path := mount + "/src/Local/embed-rw.txt"
	if n := u.PutContent(path, "abcdef", nil); n == nil {
		t.Fatal("seed putContent failed")
	}

	stream := u.Open(path, "r+b", nil)
	if stream == nil {
		t.Fatal("open r+b returned nil")
	}
	if stream.Seek(3, 0) != 3 {
		t.Fatal("seek failed")
	}
	if n := stream.Write([]byte("XY")); n != 2 {
		t.Fatalf("write XY: got %d", n)
	}
	stream.Close()

	got := u.GetContent(path, nil)
	if got == nil || *got != "abcXYf" {
		t.Fatalf("content mismatch: %#v", got)
	}
}
