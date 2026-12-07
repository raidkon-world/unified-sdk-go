package ufsr

import (
	"encoding/binary"
	"math"
)

func u8(b []byte, offset int) uint8 {
	return b[offset]
}

func u16le(b []byte, offset int) uint16 {
	return binary.LittleEndian.Uint16(b[offset:])
}

func u32le(b []byte, offset int) uint32 {
	return binary.LittleEndian.Uint32(b[offset:])
}

func u64le(b []byte, offset int) uint64 {
	return binary.LittleEndian.Uint64(b[offset:])
}

func packU8(v int) []byte { return []byte{byte(v & 0xFF)} }

func packU16le(v int) []byte {
	out := make([]byte, 2)
	binary.LittleEndian.PutUint16(out, uint16(v))
	return out
}

func packU32le(v int) []byte {
	out := make([]byte, 4)
	binary.LittleEndian.PutUint32(out, uint32(v))
	return out
}

func packU64le(v uint64) []byte {
	out := make([]byte, 8)
	binary.LittleEndian.PutUint64(out, v)
	return out
}

func packU(bits int, value int) []byte {
	bytes := int(math.Ceil(float64(bits) / 8))
	out := make([]byte, bytes)
	for i := 0; i < bytes; i++ {
		out[i] = byte((value >> (8 * i)) & 0xFF)
	}
	return out
}

func uLe(b []byte, offset int, bits int) int {
	bytes := int(math.Ceil(float64(bits) / 8))
	value := 0
	for i := 0; i < bytes; i++ {
		value |= int(b[offset+i]) << (8 * i)
	}
	return value
}
