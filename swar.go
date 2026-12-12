package lexer

import (
	"encoding/binary"
	"math/bits"
)

// SWAR (SIMD Within A Register) byte classifiers on uint64. Each helper
// uses little-endian loads for full 8-byte chunks at any alignment and
// scans the remaining 0–7 bytes individually.
//
// The trick: for a uint64 word `w` holding 8 bytes, find positions where
// `w[i] == b`:
//
//	replicatedB := uint64(b) * 0x0101010101010101
//	xored := w ^ replicatedB
//	mask := (xored - 0x0101010101010101) & ^xored & 0x8080808080808080
//
// If the mask is nonzero, its lowest set bit identifies the first
// match. Borrows can also set bits in later bytes, so searches for
// non-matches use an exact per-byte mask before inverting it.
//
// The range end is clamped to the source length, and uint32 offsets
// address at most the first 2^32-1 bytes of a source.

const (
	wordBytes      = 8
	wordMask       = 0x8080808080808080
	wordLowBits    = 0x7f7f7f7f7f7f7f7f
	wordReplicator = 0x0101010101010101
)

// FindByte returns the smallest i in [start,end) with src[i]==b,
// or end if none. The end is capped at len(src).
func FindByte(src []byte, start, end uint32, b byte) uint32 {
	end = uint32(min(uint64(end), uint64(len(src))))
	if start >= end {
		return end
	}
	src = src[start:end]
	chunk := uint64(b) * wordReplicator
	for len(src) >= wordBytes {
		w := binary.LittleEndian.Uint64(src)
		mask := byteMask(w, chunk)
		if mask != 0 {
			return start + uint32(bits.TrailingZeros64(mask)>>3)
		}
		src = src[wordBytes:]
		start += wordBytes
	}
	for i, c := range src {
		if c == b {
			return start + uint32(i)
		}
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
	src = src[start:end]
	chunk := uint64(b) * wordReplicator
	for len(src) >= wordBytes {
		w := binary.LittleEndian.Uint64(src)
		nonMatch := wordMask &^ exactZeroByteMask(w^chunk)
		if nonMatch != 0 {
			return start + uint32(bits.TrailingZeros64(nonMatch)>>3)
		}
		src = src[wordBytes:]
		start += wordBytes
	}
	for i, c := range src {
		if c != b {
			return start + uint32(i)
		}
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
	src = src[pos:end]
	spaceChunk := uint64(' ') * wordReplicator
	tabChunk := uint64('\t') * wordReplicator
	for len(src) >= wordBytes {
		w := binary.LittleEndian.Uint64(src)
		wsMask := exactZeroByteMask(w^spaceChunk) | exactZeroByteMask(w^tabChunk)
		nonWS := wordMask &^ wsMask
		if nonWS != 0 {
			return pos + uint32(bits.TrailingZeros64(nonWS)>>3)
		}
		src = src[wordBytes:]
		pos += wordBytes
	}
	for i, c := range src {
		if !isWSByte(c) {
			return pos + uint32(i)
		}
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
	src = src[start:end]
	c0 := uint64(sig[0]) * wordReplicator
	c1 := uint64(sig[1]) * wordReplicator
	c2 := uint64(sig[2]) * wordReplicator
	c3 := uint64(sig[3]) * wordReplicator
	c4 := uint64(sig[4]) * wordReplicator
	c5 := uint64(sig[5]) * wordReplicator
	for len(src) >= wordBytes {
		w := binary.LittleEndian.Uint64(src)
		m := byteMask(w, c0) | byteMask(w, c1) | byteMask(w, c2) |
			byteMask(w, c3) | byteMask(w, c4) | byteMask(w, c5)
		if m != 0 {
			return start + uint32(bits.TrailingZeros64(m)>>3)
		}
		src = src[wordBytes:]
		start += wordBytes
	}
	for i, c := range src {
		if c == sig[0] || c == sig[1] || c == sig[2] ||
			c == sig[3] || c == sig[4] || c == sig[5] {
			return start + uint32(i)
		}
	}
	return end
}

// byteMask returns a mask whose lowest set bit marks the first byte where
// w equals chunk. The subtraction may also set bits in later bytes.
func byteMask(w, chunk uint64) uint64 {
	x := w ^ chunk
	return (x - wordReplicator) &^ x & wordMask
}

// exactZeroByteMask sets the high bit of each zero byte in w. Clearing the
// high bits before adding 0x7f prevents carries between bytes. The sum sets
// the high bit if any lower bit was set, while the OR restores the original
// high bit so only zero bytes survive the inversion.
func exactZeroByteMask(w uint64) uint64 {
	return wordMask &^ (((w & wordLowBits) + wordLowBits) | w)
}

// FindAnyByte8 returns the smallest i in [start,end) with src[i] in sigils,
// or end if none. The end is capped at len(src).
func FindAnyByte8(src []byte, start, end uint32, sig [8]byte) uint32 {
	end = uint32(min(uint64(end), uint64(len(src))))
	if start >= end {
		return end
	}
	src = src[start:end]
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
	for len(src) >= wordBytes {
		w := binary.LittleEndian.Uint64(src)
		m := byteMask(w, c[0]) | byteMask(w, c[1]) | byteMask(w, c[2]) | byteMask(w, c[3]) |
			byteMask(w, c[4]) | byteMask(w, c[5]) | byteMask(w, c[6]) | byteMask(w, c[7])
		if m != 0 {
			return start + uint32(bits.TrailingZeros64(m)>>3)
		}
		src = src[wordBytes:]
		start += wordBytes
	}
	for i, c := range src {
		if c == sig[0] || c == sig[1] || c == sig[2] || c == sig[3] ||
			c == sig[4] || c == sig[5] || c == sig[6] || c == sig[7] {
			return start + uint32(i)
		}
	}
	return end
}
