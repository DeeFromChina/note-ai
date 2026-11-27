package deepseek

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

const (
	powMask      = ^uint64(0)
	powRateBytes = 136
)

var powRoundConstants = [24]uint64{
	0x0000000000000001, 0x0000000000008082, 0x800000000000808A, 0x8000000080008000,
	0x000000000000808B, 0x0000000080000001, 0x8000000080008081, 0x8000000000008009,
	0x000000000000008A, 0x0000000000000088, 0x0000000080008009, 0x000000008000000A,
	0x000000008000808B, 0x800000000000008B, 0x8000000000008089, 0x8000000000008003,
	0x8000000000008002, 0x8000000000000080, 0x000000000000800A, 0x800000008000000A,
	0x8000000080008081, 0x8000000000008080, 0x0000000080000001, 0x8000000080008008,
}

type PowChallenge struct {
	Algorithm  string
	Challenge  string
	Salt       string
	Difficulty int
	ExpireAt   any
	Signature  string
	Raw        map[string]any
}

type UnsupportedPowAlgorithmError struct {
	Algorithm string
}

func (e *UnsupportedPowAlgorithmError) Error() string {
	return "unsupported PoW algorithm: " + e.Algorithm
}

type PowSolveTimeoutError struct {
	Message string
}

func (e *PowSolveTimeoutError) Error() string { return e.Message }

func NewPowChallenge(payload map[string]any) PowChallenge {
	return PowChallenge{
		Algorithm:  asText(payload["algorithm"]),
		Challenge:  asText(payload["challenge"]),
		Salt:       asText(payload["salt"]),
		Difficulty: asIntOrZero(payload["difficulty"]),
		ExpireAt:   payload["expire_at"],
		Signature:  asText(payload["signature"]),
		Raw:        payload,
	}
}

func (c PowChallenge) Prefix() string {
	return c.Salt + "_" + expireAtText(c.ExpireAt) + "_"
}

func rotateLeft(value uint64, shift uint) uint64 {
	return ((value << shift) | (value >> (64 - shift))) & powMask
}

func permuteSkipFirstRound(lanes []uint64) []uint64 {
	var a [25]uint64
	copy(a[:], lanes)

	for round := 1; round < 24; round++ {
		c0 := a[0] ^ a[5] ^ a[10] ^ a[15] ^ a[20]
		c1 := a[1] ^ a[6] ^ a[11] ^ a[16] ^ a[21]
		c2 := a[2] ^ a[7] ^ a[12] ^ a[17] ^ a[22]
		c3 := a[3] ^ a[8] ^ a[13] ^ a[18] ^ a[23]
		c4 := a[4] ^ a[9] ^ a[14] ^ a[19] ^ a[24]

		d0 := c4 ^ rotateLeft(c1, 1)
		d1 := c0 ^ rotateLeft(c2, 1)
		d2 := c1 ^ rotateLeft(c3, 1)
		d3 := c2 ^ rotateLeft(c4, 1)
		d4 := c3 ^ rotateLeft(c0, 1)

		for row := 0; row < 5; row++ {
			base := row * 5
			a[base] ^= d0
			a[base+1] ^= d1
			a[base+2] ^= d2
			a[base+3] ^= d3
			a[base+4] ^= d4
		}

		var b [25]uint64
		b[0] = a[0]
		b[16] = rotateLeft(a[5], 36)
		b[7] = rotateLeft(a[10], 3)
		b[23] = rotateLeft(a[15], 41)
		b[14] = rotateLeft(a[20], 18)
		b[10] = rotateLeft(a[1], 1)
		b[1] = rotateLeft(a[6], 44)
		b[17] = rotateLeft(a[11], 10)
		b[8] = rotateLeft(a[16], 45)
		b[24] = rotateLeft(a[21], 2)
		b[20] = rotateLeft(a[2], 62)
		b[11] = rotateLeft(a[7], 6)
		b[2] = rotateLeft(a[12], 43)
		b[18] = rotateLeft(a[17], 15)
		b[9] = rotateLeft(a[22], 61)
		b[5] = rotateLeft(a[3], 28)
		b[21] = rotateLeft(a[8], 55)
		b[12] = rotateLeft(a[13], 25)
		b[3] = rotateLeft(a[18], 21)
		b[19] = rotateLeft(a[23], 56)
		b[15] = rotateLeft(a[4], 27)
		b[6] = rotateLeft(a[9], 20)
		b[22] = rotateLeft(a[14], 39)
		b[13] = rotateLeft(a[19], 8)
		b[4] = rotateLeft(a[24], 14)

		for row := 0; row < 5; row++ {
			base := row * 5
			a[base] = b[base] ^ ((^b[base+1]) & b[base+2] & powMask)
			a[base+1] = b[base+1] ^ ((^b[base+2]) & b[base+3] & powMask)
			a[base+2] = b[base+2] ^ ((^b[base+3]) & b[base+4] & powMask)
			a[base+3] = b[base+3] ^ ((^b[base+4]) & b[base] & powMask)
			a[base+4] = b[base+4] ^ ((^b[base]) & b[base+1] & powMask)
		}

		a[0] ^= powRoundConstants[round]
	}

	result := make([]uint64, 25)
	copy(result, a[:])
	return result
}

func deepseekHash(message []byte) string {
	padded := make([]byte, 0, len(message)+1+powRateBytes)
	padded = append(padded, message...)
	padded = append(padded, 0x06)
	for len(padded)%powRateBytes != 0 {
		padded = append(padded, 0)
	}
	padded[len(padded)-1] ^= 0x80

	lanes := make([]uint64, 25)
	for offset := 0; offset < len(padded); offset += powRateBytes {
		block := padded[offset : offset+powRateBytes]
		for index := 0; index < powRateBytes/8; index++ {
			lanes[index] ^= binary.LittleEndian.Uint64(block[index*8 : index*8+8])
		}
		lanes = permuteSkipFirstRound(lanes)
	}

	out := make([]byte, 32)
	for index := 0; index < 4; index++ {
		binary.LittleEndian.PutUint64(out[index*8:index*8+8], lanes[index])
	}
	return hex.EncodeToString(out)
}

func solveDeepSeekHash(challenge PowChallenge) (int, error) {
	target := strings.ToLower(challenge.Challenge)
	prefix := challenge.Prefix()
	limit := challenge.Difficulty
	if limit < 1 {
		limit = 1
	}

	for nonce := 0; nonce < limit; nonce++ {
		if deepseekHash([]byte(prefix+strconv.Itoa(nonce))) == target {
			return nonce, nil
		}
	}
	return 0, &PowSolveTimeoutError{
		Message: fmt.Sprintf("no DeepSeekHashV1 answer within [0, %d) for challenge %s", limit, challenge.Challenge),
	}
}

func SolvePow(challenge PowChallenge) (int, error) {
	switch challenge.Algorithm {
	case "DeepSeekHashV1":
		return solveDeepSeekHash(challenge)
	case "sha256":
		return 0, &UnsupportedPowAlgorithmError{Algorithm: challenge.Algorithm}
	default:
		return 0, &UnsupportedPowAlgorithmError{Algorithm: challenge.Algorithm}
	}
}
