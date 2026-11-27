package powsolver

import (
	"encoding/hex"
	"testing"
)

func TestDeepSeekHashMatchesPython(t *testing.T) {
	vectors := []struct {
		input string
		want  string
	}{
		{"", "e594808bc5b7151ac160c6d39a02e0a8e261ed588578403099e3561dc40c26b3"},
		{"abc", "f841106c601ce9be9bc38525e90d4178d47f21dd8eb9f238fc55ffaa4ca94506"},
		{"hello world", "d3861d3283d610f532813c30dd15162c6980aed6d34f05aa26caac9baf306f95"},
		{"test", "9335d95d1a5f0a0ca02ec2772fa2ca461969f1923032cb5781e05c10e4966d7c"},
		{"\x00\x01\x02", "62d75afd59028f8bf64cb4b667383fd0efd126ca681591c94161489d92b52c9f"},
	}

	for _, v := range vectors {
		got := DeepSeekHash([]byte(v.input))
		if got != v.want {
			t.Errorf("DeepSeekHash(%q) = %s, want %s", v.input, got, v.want)
		}
	}
}

func TestSolveDeepSeekHash(t *testing.T) {
	cases := []struct {
		nonce int64
		want  string
	}{
		{0, "bfd36ac78ac9d4015a217fd5695eefffb4e557f79ce26d89caae95d190bcd47c"},
		{7, "bed714b816abe50f030696e7605e3821be08ac10d8a7315f26c37595f281f255"},
		{99, "6610385b15dee2971aef9370087146ec8c1d9c1004608b6e0b3fafe7086cc374"},
		{500, "b614067d4277140c300664d6d41ed0efe4d91412141e75a1f43705d0b79fa0c9"},
		{1234, "2f685f4c43e0de29aa5c65ec2dd41e01f60f4cc3d517edff52d9abb630e020b8"},
	}

	for _, c := range cases {
		ch := Challenge{
			Algorithm:  "DeepSeekHashV1",
			Challenge:  c.want,
			Salt:       "1712",
			Difficulty: c.nonce + 1,
			ExpireAt:   "1735689600",
		}
		got, err := Solve(ch)
		if err != nil {
			t.Fatalf("Solve nonce=%d error: %v", c.nonce, err)
		}
		if got != c.nonce {
			t.Errorf("Solve returned %d, want %d", got, c.nonce)
		}
	}
}

func TestTargetDigestParsing(t *testing.T) {
	c := Challenge{Challenge: "2f685f4c43e0de29aa5c65ec2dd41e01f60f4cc3d517edff52d9abb630e020b8"}
	d := c.targetDigest()
	if got := hex.EncodeToString(d[:]); got != c.Challenge {
		t.Errorf("targetDigest roundtrip = %s, want %s", got, c.Challenge)
	}
}

func TestUnsupportedAlgorithm(t *testing.T) {
	_, err := Solve(Challenge{Algorithm: "unknown"})
	if err == nil {
		t.Fatal("expected error for unsupported algorithm")
	}
}
