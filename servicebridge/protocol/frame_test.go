package protocol

import (
	"bytes"
	"strings"
	"testing"
)

func TestWriteReadFrameRoundtrip(t *testing.T) {
	body := []byte("hello ctrl")
	var buf bytes.Buffer
	if err := writeFrame(&buf, FrameCtrl, body); err != nil {
		t.Fatal(err)
	}
	ft, got, err := readFrame(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if ft != FrameCtrl {
		t.Fatalf("frame type: got 0x%02x", ft)
	}
	if !bytes.Equal(got, body) {
		t.Fatalf("body mismatch: %q vs %q", got, body)
	}
}

func TestWriteFrameEmptyBody(t *testing.T) {
	var buf bytes.Buffer
	if err := writeFrame(&buf, FrameBlobStream, nil); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 5 {
		t.Fatalf("expected 5-byte header, got %d", buf.Len())
	}
	ft, body, err := readFrame(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if ft != FrameBlobStream || len(body) != 0 {
		t.Fatalf("unexpected frame: type=0x%02x len=%d", ft, len(body))
	}
}

func TestReadFrameTooLarge(t *testing.T) {
	var buf bytes.Buffer
	hdr := make([]byte, 5)
	hdr[0] = FrameCtrl
	// 512 MiB + 1
	hdr[1], hdr[2], hdr[3], hdr[4] = 0x01, 0x00, 0x00, 0x20
	buf.Write(hdr)

	_, _, err := readFrame(&buf)
	if err == nil || !strings.Contains(err.Error(), "frame too large") {
		t.Fatalf("expected frame too large error, got %v", err)
	}
}

func TestParseBlobStreamBody(t *testing.T) {
	payload := []byte("blob-payload-data")
	frame := buildBlobStreamFrame(7, payload)
	id, data, err := parseBlobStreamBody(frame.body)
	if err != nil {
		t.Fatal(err)
	}
	if id != 7 {
		t.Fatalf("id: got %d", id)
	}
	if !bytes.Equal(data, payload) {
		t.Fatalf("payload mismatch")
	}
}

func TestParseBlobStreamBodySizeMismatch(t *testing.T) {
	body := make([]byte, 20)
	_, _, err := parseBlobStreamBody(body)
	if err == nil || !strings.Contains(err.Error(), "size mismatch") {
		t.Fatalf("expected size mismatch, got %v", err)
	}
}

func TestResolveBodyBlobRef(t *testing.T) {
	blobs := map[uint32][]byte{3: []byte("xyz")}
	body := map[string]any{
		"file": []any{BlobRefTag, uint32(3)},
		"meta": map[string]any{"nested": []any{BlobRefTag, uint8(3)}},
	}
	out := resolveBody(body, blobs)
	if got := out["file"].([]byte); string(got) != "xyz" {
		t.Fatalf("file: %q", got)
	}
	nested := out["meta"].(map[string]any)["nested"].([]byte)
	if string(nested) != "xyz" {
		t.Fatalf("nested: %q", nested)
	}
}
