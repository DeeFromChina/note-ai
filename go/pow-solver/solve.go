package powsolver

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime"
	"sync"
)

var (
	ErrSolveTimeout         = errors.New("pow solve timeout")
	ErrUnsupportedAlgorithm = errors.New("unsupported pow algorithm")
)

type Challenge struct {
	Algorithm  string
	Challenge  string
	Salt       string
	Difficulty int64
	ExpireAt   string
}

func (c Challenge) Prefix() string {
	return c.Salt + "_" + c.ExpireAt + "_"
}

func Solve(c Challenge) (int64, error) {
	switch c.Algorithm {
	case "DeepSeekHashV1":
		return solveDeepSeekHash(c)
	case "sha256":
		return solveSHA256(c, 1000000)
	default:
		return 0, fmt.Errorf("%w: %s", ErrUnsupportedAlgorithm, c.Algorithm)
	}
}

func solveDeepSeekHash(c Challenge) (int64, error) {
	prefix := []byte(c.Prefix())
	limit := c.Difficulty
	if limit < 1 {
		limit = 1
	}

	workers := runtime.NumCPU()
	if workers > 8 {
		workers = 8
	}
	if workers < 1 {
		workers = 1
	}

	chunk := (limit + int64(workers) - 1) / int64(workers)
	var wg sync.WaitGroup
	var mu sync.Mutex
	best := int64(-1)

	for w := 0; w < workers; w++ {
		start := int64(w) * chunk
		end := start + chunk
		if end > limit {
			end = limit
		}
		if start >= end {
			continue
		}
		wg.Add(1)
		go func(from, to int64) {
			defer wg.Done()
			buf := make([]byte, 0, len(prefix)+20)
			buf = append(buf, prefix...)
			for n := from; n < to; n++ {
				b := buf[:len(prefix)]
				b = appendDecimal(b, n)
				digest := deepSeekDigest(b)
				if digest == c.targetDigest() {
					mu.Lock()
					if best < 0 || n < best {
						best = n
					}
					mu.Unlock()
					return
				}
			}
		}(start, end)
	}
	wg.Wait()

	if best >= 0 {
		return best, nil
	}
	return 0, fmt.Errorf("%w: no DeepSeekHashV1 answer within [0, %d) for challenge %s", ErrSolveTimeout, limit, c.Challenge)
}

func (c Challenge) targetDigest() [32]byte {
	var out [32]byte
	for i := 0; i < 32 && i*2 < len(c.Challenge); i++ {
		out[i] = hexPair(c.Challenge[i*2], c.Challenge[i*2+1])
	}
	return out
}

func hexPair(hi, lo byte) byte {
	return hexVal(hi)<<4 | hexVal(lo)
}

func hexVal(b byte) byte {
	switch {
	case b >= '0' && b <= '9':
		return b - '0'
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10
	}
	return 0
}

func appendDecimal(dst []byte, n int64) []byte {
	if n == 0 {
		return append(dst, '0')
	}
	var tmp [20]byte
	i := len(tmp)
	for n > 0 {
		i--
		tmp[i] = byte('0' + n%10)
		n /= 10
	}
	return append(dst, tmp[i:]...)
}

func solveSHA256(c Challenge, maxAttempts int64) (int64, error) {
	required := c.Difficulty
	if required > 1000 {
		bits := int64(0)
		for v := required; v > 0; v >>= 1 {
			bits++
		}
		required = bits - 1
	}
	base := c.Salt + c.Challenge
	for n := int64(0); n < maxAttempts; n++ {
		buf := make([]byte, 0, len(base)+20)
		buf = append(buf, base...)
		buf = appendDecimal(buf, n)
		digest := sha256.Sum256(buf)
		if int64(leadingZeroBits(digest)) >= required {
			return n, nil
		}
	}
	return 0, fmt.Errorf("%w: no sha256 answer within %d attempts", ErrSolveTimeout, maxAttempts)
}

func leadingZeroBits(digest [32]byte) int {
	bits := 0
	for _, b := range digest {
		if b == 0 {
			bits += 8
			continue
		}
		bits += 8 - bitLen(b)
		break
	}
	return bits
}

func bitLen(b byte) int {
	n := 0
	for ; b > 0; b >>= 1 {
		n++
	}
	return n
}
