package powsolver

import (
	"encoding/binary"
	"encoding/hex"
)

const rateBytes = 136

var roundConstants = [24]uint64{
	0x0000000000000001, 0x0000000000008082, 0x800000000000808A, 0x8000000080008000,
	0x000000000000808B, 0x0000000080000001, 0x8000000080008081, 0x8000000000008009,
	0x000000000000008A, 0x0000000000000088, 0x0000000080008009, 0x000000008000000A,
	0x000000008000808B, 0x800000000000008B, 0x8000000000008089, 0x8000000000008003,
	0x8000000000008002, 0x8000000000000080, 0x000000000000800A, 0x800000008000000A,
	0x8000000080008081, 0x8000000000008080, 0x0000000080000001, 0x8000000080008008,
}

func rotl(x uint64, n uint) uint64 {
	return x<<n | x>>(64-n)
}

func permuteSkipFirstRound(a *[25]uint64) {
	for rnd := 1; rnd < 24; rnd++ {
		c0 := a[0] ^ a[5] ^ a[10] ^ a[15] ^ a[20]
		c1 := a[1] ^ a[6] ^ a[11] ^ a[16] ^ a[21]
		c2 := a[2] ^ a[7] ^ a[12] ^ a[17] ^ a[22]
		c3 := a[3] ^ a[8] ^ a[13] ^ a[18] ^ a[23]
		c4 := a[4] ^ a[9] ^ a[14] ^ a[19] ^ a[24]

		d0 := c4 ^ rotl(c1, 1)
		d1 := c0 ^ rotl(c2, 1)
		d2 := c1 ^ rotl(c3, 1)
		d3 := c2 ^ rotl(c4, 1)
		d4 := c3 ^ rotl(c0, 1)

		a[0] ^= d0
		a[1] ^= d1
		a[2] ^= d2
		a[3] ^= d3
		a[4] ^= d4
		a[5] ^= d0
		a[6] ^= d1
		a[7] ^= d2
		a[8] ^= d3
		a[9] ^= d4
		a[10] ^= d0
		a[11] ^= d1
		a[12] ^= d2
		a[13] ^= d3
		a[14] ^= d4
		a[15] ^= d0
		a[16] ^= d1
		a[17] ^= d2
		a[18] ^= d3
		a[19] ^= d4
		a[20] ^= d0
		a[21] ^= d1
		a[22] ^= d2
		a[23] ^= d3
		a[24] ^= d4

		b0 := a[0]
		b16 := rotl(a[5], 36)
		b7 := rotl(a[10], 3)
		b23 := rotl(a[15], 41)
		b14 := rotl(a[20], 18)
		b10 := rotl(a[1], 1)
		b1 := rotl(a[6], 44)
		b17 := rotl(a[11], 10)
		b8 := rotl(a[16], 45)
		b24 := rotl(a[21], 2)
		b20 := rotl(a[2], 62)
		b11 := rotl(a[7], 6)
		b2 := rotl(a[12], 43)
		b18 := rotl(a[17], 15)
		b9 := rotl(a[22], 61)
		b5 := rotl(a[3], 28)
		b21 := rotl(a[8], 55)
		b12 := rotl(a[13], 25)
		b3 := rotl(a[18], 21)
		b19 := rotl(a[23], 56)
		b15 := rotl(a[4], 27)
		b6 := rotl(a[9], 20)
		b22 := rotl(a[14], 39)
		b13 := rotl(a[19], 8)
		b4 := rotl(a[24], 14)

		a[0] = b0 ^ ((^b1) & b2)
		a[1] = b1 ^ ((^b2) & b3)
		a[2] = b2 ^ ((^b3) & b4)
		a[3] = b3 ^ ((^b4) & b0)
		a[4] = b4 ^ ((^b0) & b1)
		a[5] = b5 ^ ((^b6) & b7)
		a[6] = b6 ^ ((^b7) & b8)
		a[7] = b7 ^ ((^b8) & b9)
		a[8] = b8 ^ ((^b9) & b5)
		a[9] = b9 ^ ((^b5) & b6)
		a[10] = b10 ^ ((^b11) & b12)
		a[11] = b11 ^ ((^b12) & b13)
		a[12] = b12 ^ ((^b13) & b14)
		a[13] = b13 ^ ((^b14) & b10)
		a[14] = b14 ^ ((^b10) & b11)
		a[15] = b15 ^ ((^b16) & b17)
		a[16] = b16 ^ ((^b17) & b18)
		a[17] = b17 ^ ((^b18) & b19)
		a[18] = b18 ^ ((^b19) & b15)
		a[19] = b19 ^ ((^b15) & b16)
		a[20] = b20 ^ ((^b21) & b22)
		a[21] = b21 ^ ((^b22) & b23)
		a[22] = b22 ^ ((^b23) & b24)
		a[23] = b23 ^ ((^b24) & b20)
		a[24] = b24 ^ ((^b20) & b21)

		a[0] ^= roundConstants[rnd]
	}
}

func deepSeekDigest(message []byte) [32]byte {
	var state [25]uint64
	total := (len(message) + 1 + rateBytes - 1) / rateBytes * rateBytes
	buf := make([]byte, total)
	copy(buf, message)
	buf[len(message)] = 0x06
	buf[total-1] ^= 0x80

	for off := 0; off < total; off += rateBytes {
		for i := 0; i < rateBytes/8; i++ {
			state[i] ^= binary.LittleEndian.Uint64(buf[off+i*8:])
		}
		permuteSkipFirstRound(&state)
	}

	var digest [32]byte
	for i := 0; i < 4; i++ {
		binary.LittleEndian.PutUint64(digest[i*8:], state[i])
	}
	return digest
}

func DeepSeekHash(message []byte) string {
	digest := deepSeekDigest(message)
	return hex.EncodeToString(digest[:])
}
