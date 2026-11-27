package powsolver

import (
	"testing"
	"time"
)

func BenchmarkDeepSeekHash(b *testing.B) {
	msg := []byte("1712_1735689600_12345")
	for i := 0; i < b.N; i++ {
		DeepSeekHash(msg)
	}
}

func TestRealDifficultyTiming(t *testing.T) {
	prefix := "1712_1735689600_"
	nonce := int64(144000)
	// 构造一个位于 144000 的目标，测量真实难度下的耗时
	var target string
	for n := int64(0); n <= nonce; n++ {
		b := make([]byte, 0, len(prefix)+8)
		b = append(b, prefix...)
		b = appendDecimal(b, n)
		if n == nonce {
			target = DeepSeekHash(b)
		}
	}
	start := time.Now()
	got, err := Solve(Challenge{
		Algorithm: "DeepSeekHashV1", Challenge: target,
		Salt: "1712", Difficulty: nonce + 1, ExpireAt: "1735689600",
	})
	cost := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("difficulty=144000 worst-case: nonce=%d cost=%v", got, cost)
}
