package lexer

import (
	"math/bits"
	"unsafe"
)

// SWAR (SIMD Within A Register) byte classifiers on uint64. The word
// loops use little-endian byte order. Scalar prefixes align the native
// loads, and scalar tails scan any remaining bytes.
//
// The trick: for a uint64 word `w` holding 8 bytes, find positions where
// `w[i] == b`:
//
//	replicatedB := uint64(b) * 0x0101010101010101
//	xored := w ^ replicatedB
//	mask := (xored - 0x0101010101010101) & ^xored & 0x8080808080808080
//
// If the mask is nonzero, its lowest set bit identifies the first
// match. Borrows can also set bits in later bytes. Searches for
// non-matches use XOR to make matching bytes zero without borrowing
// across bytes.
//
// The range end is clamped to the source length, and uint32 offsets
// address at most the first 2^32-1 bytes of a source.

const (
	wordBytes      = 8
	wordMask       = 0x8080808080808080
	wordReplicator = 0x0101010101010101
)

// FindByte returns the smallest i in [start,end) with src[i]==b,
// or end if none. The end is capped at len(src).
func FindByte(src []byte, start, end uint32, b byte) uint32 {
	end = uint32(min(uint64(end), uint64(len(src))))
	if start >= end {
		return end
	}
	for start < end && uintptr(unsafe.Pointer(&src[start]))%wordBytes != 0 {
		if src[start] == b {
			return start
		}
		start++
	}
	chunk := uint64(b) * wordReplicator
	for end-start >= wordBytes {
		w := loadAlignedWord(&src[start])
		mask := byteMask(w, chunk)
		if mask != 0 {
			return start + uint32(bits.TrailingZeros64(mask)>>3)
		}
		start += wordBytes
	}
	for start < end {
		if src[start] == b {
			return start
		}
		start++
	}
	return end
}

// FindByteNot returns the smallest i in [start,end) with src[i]!=b,
// or end if none. The end is capped at len(src).
func FindByteNot(src []byte, start, end uint32, b byte) uint32 {
	end = uint32(min(uint64(end), uint64(len(src))))
	if start >= end {
		return end
	}
	i := start
	for i < end && uintptr(unsafe.Pointer(&src[i]))%wordBytes != 0 {
		if src[i] != b {
			return i
		}
		i++
	}
	chunk := uint64(b) * wordReplicator
	for end-i >= wordBytes {
		x := loadAlignedWord(&src[i]) ^ chunk
		if x != 0 {
			// The first set bit is in the first byte that differs from b.
			return i + uint32(bits.TrailingZeros64(x)>>3)
		}
		i += wordBytes
	}
	for i < end {
		if src[i] != b {
			return i
		}
		i++
	}
	return end
}

// SkipWS advances pos past leading ' ' and '\t' up to end. Returns the
// first non-WS byte position (or end if all WS). The end is capped at len(src).
func SkipWS(src []byte, pos, end uint32) uint32 {
	end = uint32(min(uint64(end), uint64(len(src))))
	if pos >= end {
		return end
	}
	i := pos
	for i < end && uintptr(unsafe.Pointer(&src[i]))%wordBytes != 0 {
		if !isWSByte(src[i]) {
			return i
		}
		i++
	}
	spaceChunk := uint64(' ') * wordReplicator
	const tabDelta = uint64(' ' ^ '\t')
	for end-i >= wordBytes {
		x := loadAlignedWord(&src[i]) ^ spaceChunk
		if x == 0 {
			i += wordBytes
			continue
		}
		// Space is now zero and tab is tabDelta. Use each byte's low bit
		// to select zero or tabDelta. The product fits within each byte,
		// so exactly those two values fold to zero without cross-byte carries.
		nonWS := x ^ ((x & wordReplicator) * tabDelta)
		if nonWS != 0 {
			return i + uint32(bits.TrailingZeros64(nonWS)>>3)
		}
		i += wordBytes
	}
	for i < end {
		if !isWSByte(src[i]) {
			return i
		}
		i++
	}
	return end
}

func isWSByte(b byte) bool {
	return b == ' ' || b == '\t'
}

// FindAnyByte6 returns the smallest i in [start,end) with src[i] in sigils,
// or end if none. The end is capped at len(src). 8 bytes per cycle via SWAR.
// Six sigils are handled by computing six byte-masks per 8-byte word and
// OR-ing them; the first set bit gives the position. The fixed-size
// signature keeps the sigil array on the caller's stack — no heap
// allocation.
func FindAnyByte6(src []byte, start, end uint32, sig [6]byte) uint32 {
	end = uint32(min(uint64(end), uint64(len(src))))
	if start >= end {
		return end
	}
	for start < end && uintptr(unsafe.Pointer(&src[start]))%wordBytes != 0 {
		if matchesByte6(src[start], sig) {
			return start
		}
		start++
	}
	c0 := uint64(sig[0]) * wordReplicator
	c1 := uint64(sig[1]) * wordReplicator
	c2 := uint64(sig[2]) * wordReplicator
	c3 := uint64(sig[3]) * wordReplicator
	c4 := uint64(sig[4]) * wordReplicator
	c5 := uint64(sig[5]) * wordReplicator
	for end-start >= wordBytes {
		w := loadAlignedWord(&src[start])
		m := byteMask(w, c0) | byteMask(w, c1) | byteMask(w, c2) |
			byteMask(w, c3) | byteMask(w, c4) | byteMask(w, c5)
		if m != 0 {
			return start + uint32(bits.TrailingZeros64(m)>>3)
		}
		start += wordBytes
	}
	for start < end {
		if matchesByte6(src[start], sig) {
			return start
		}
		start++
	}
	return end
}

func matchesByte6(b byte, sig [6]byte) bool {
	return b == sig[0] || b == sig[1] || b == sig[2] ||
		b == sig[3] || b == sig[4] || b == sig[5]
}

// byteMask returns a mask whose lowest set bit marks the first byte where
// w equals chunk. The subtraction may also set bits in later bytes.
func byteMask(w, chunk uint64) uint64 {
	x := w ^ chunk
	return (x - wordReplicator) &^ x & wordMask
}

// loadAlignedWord requires an 8-byte aligned pointer with eight live
// bytes. Its callers clamp end to len(src) before checking end-i >= 8.
func loadAlignedWord(p *byte) uint64 {
	w := *(*uint64)(unsafe.Pointer(p))
	if nativeBigEndian {
		w = bits.ReverseBytes64(w)
	}
	return w
}

// FindAnyByte8 returns the smallest i in [start,end) with src[i] in sigils,
// or end if none. The end is capped at len(src).
func FindAnyByte8(src []byte, start, end uint32, sig [8]byte) uint32 {
	end = uint32(min(uint64(end), uint64(len(src))))
	if start >= end {
		return end
	}
	for start < end && uintptr(unsafe.Pointer(&src[start]))%wordBytes != 0 {
		if matchesByte8(src[start], sig) {
			return start
		}
		start++
	}
	c := [8]uint64{
		uint64(sig[0]) * wordReplicator,
		uint64(sig[1]) * wordReplicator,
		uint64(sig[2]) * wordReplicator,
		uint64(sig[3]) * wordReplicator,
		uint64(sig[4]) * wordReplicator,
		uint64(sig[5]) * wordReplicator,
		uint64(sig[6]) * wordReplicator,
		uint64(sig[7]) * wordReplicator,
	}
	for end-start >= wordBytes {
		w := loadAlignedWord(&src[start])
		m := byteMask(w, c[0]) | byteMask(w, c[1]) | byteMask(w, c[2]) | byteMask(w, c[3]) |
			byteMask(w, c[4]) | byteMask(w, c[5]) | byteMask(w, c[6]) | byteMask(w, c[7])
		if m != 0 {
			return start + uint32(bits.TrailingZeros64(m)>>3)
		}
		start += wordBytes
	}
	for start < end {
		if matchesByte8(src[start], sig) {
			return start
		}
		start++
	}
	return end
}

func matchesByte8(b byte, sig [8]byte) bool {
	return b == sig[0] || b == sig[1] || b == sig[2] || b == sig[3] ||
		b == sig[4] || b == sig[5] || b == sig[6] || b == sig[7]
}

// findStringSpecial scans for a quote or backslash after the scanner's
// scalar prefix. The caller has already checked end against len(src).
func findStringSpecial(src []byte, start, end uint32) uint32 {
	for start < end && uintptr(unsafe.Pointer(&src[start]))%wordBytes != 0 {
		if src[start] == '\'' || src[start] == '\\' {
			return start
		}
		start++
	}
	const quote = uint64('\'') * wordReplicator
	const backslash = uint64('\\') * wordReplicator
	for end-start >= wordBytes {
		w := loadAlignedWord(&src[start])
		mask := byteMask(w, quote) | byteMask(w, backslash)
		if mask != 0 {
			return start + uint32(bits.TrailingZeros64(mask)>>3)
		}
		start += wordBytes
	}
	for start < end {
		if src[start] == '\'' || src[start] == '\\' {
			return start
		}
		start++
	}
	return end
}
