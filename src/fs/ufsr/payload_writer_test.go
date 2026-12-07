package ufsr

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanPayloadChainSinglePage(t *testing.T) {
	cl, err := ClustersFromString(defaultClusters)
	if err != nil {
		t.Fatal(err)
	}
	plan := planPayloadChain(cl, pageTypeFile, 100)
	if plan.Pages != 1 {
		t.Fatalf("expected 1 page, got %d", plan.Pages)
	}
}

func TestPlanPayloadChainMultiPage(t *testing.T) {
	cl, err := ClustersFromString(defaultClusters)
	if err != nil {
		t.Fatal(err)
	}
	pageSize := cl.PageSizeBytes(pageTypeFile, len(cl.FileSizesKib)-1)
	headerSize := pageHeaderSize(pageTypeFile, cl, false)
	firstCap := pageSize - headerSize
	contHeader := pageHeaderSize(pageTypeFile, cl, true)
	contCap := pageSize - contHeader
	dataLen := firstCap + contCap + 1
	plan := planPayloadChain(cl, pageTypeFile, dataLen)
	if plan.Pages < 3 {
		t.Fatalf("expected at least 3 pages for %d bytes, got %d", dataLen, plan.Pages)
	}
}

func TestMultiPagePutContentRoundtrip(t *testing.T) {
	img := filepath.Join(t.TempDir(), "large.ufsr")
	u, err := FromFile(img, PackMount, true)
	if err != nil {
		t.Fatal(err)
	}
	reg := &testRegistry{entries: []testEntry{{path: "", dir: true, mode: 0o755}}}
	u.InitRegistryFiles(reg)

	payload := strings.Repeat("x", 12*1024)
	path := PackMount + "/large.txt"
	n := u.PutContent(path, payload, nil)
	if n == nil || *n != len(payload) {
		t.Fatalf("putContent mismatch: %v", n)
	}
	got := u.GetContent(path, nil)
	if got == nil || *got != payload {
		t.Fatalf("read after multi-page write mismatch: len=%d want=%d", lenPtr(got), len(payload))
	}

	entry := u.resolve("large.txt")
	if entry == nil {
		t.Fatal("entry not found")
	}
	child, err := ReadChild(u.image, u.clusters, entry.ChildOffset)
	if err != nil {
		t.Fatal(err)
	}
	if child.Pages < 2 {
		t.Fatalf("expected multi-page child metadata, pages=%d", child.Pages)
	}
}

func TestRewriteFileGrowsToMultiPage(t *testing.T) {
	img := filepath.Join(t.TempDir(), "grow.ufsr")
	u, err := FromFile(img, PackMount, true)
	if err != nil {
		t.Fatal(err)
	}
	reg := &testRegistry{entries: []testEntry{{path: "", dir: true, mode: 0o755}}}
	u.InitRegistryFiles(reg)

	path := PackMount + "/cache.json"
	small := `{"version":2,"small":true}`
	if n := u.PutContent(path, small, nil); n == nil || *n != len(small) {
		t.Fatalf("initial put failed: %v", n)
	}

	large := strings.Repeat(`{"version":2,"defects":[]},`, 4000)
	large = "{" + large + `"end":true}`
	if n := u.PutContent(path, large, nil); n == nil || *n != len(large) {
		t.Fatalf("rewrite put failed: %v", n)
	}
	got := u.GetContent(path, nil)
	if got == nil || *got != large {
		t.Fatalf("read after grow mismatch: len=%d want=%d", lenPtr(got), len(large))
	}
}

func lenPtr(s *string) int {
	if s == nil {
		return -1
	}
	return len(*s)
}
