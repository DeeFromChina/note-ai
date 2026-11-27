package deepseek

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type powFixture struct {
	Input string `json:"input"`
	Hash  string `json:"hash"`
}

func TestDeepSeekHashMatchesPython(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "pow_fixtures.json"))
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}
	var fixtures []powFixture
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatalf("decode fixtures: %v", err)
	}
	if len(fixtures) == 0 {
		t.Fatal("empty fixtures")
	}
	for _, fixture := range fixtures {
		got := deepseekHash([]byte(fixture.Input))
		if got != fixture.Hash {
			t.Errorf("hash mismatch for %q: got %s want %s", fixture.Input, got, fixture.Hash)
		}
	}
}

func TestPowPrefixMatchesPythonFormat(t *testing.T) {
	cases := []struct {
		expireAt any
		want     string
	}{
		{expireAt: float64(1750000000), want: "salt_1750000000_"},
		{expireAt: json.Number("1750000000"), want: "salt_1750000000_"},
		{expireAt: "1750000000", want: "salt_1750000000_"},
	}
	for _, testCase := range cases {
		challenge := PowChallenge{Salt: "salt", ExpireAt: testCase.expireAt}
		if got := challenge.Prefix(); got != testCase.want {
			t.Errorf("prefix for %v: got %q want %q", testCase.expireAt, got, testCase.want)
		}
	}
}

func TestSolveDeepSeekHashFindsNonce(t *testing.T) {
	challenge := PowChallenge{
		Algorithm:  "DeepSeekHashV1",
		Salt:       "salt",
		ExpireAt:   float64(1750000000),
		Difficulty: 200,
	}
	prefix := challenge.Prefix()
	challenge.Challenge = deepseekHash([]byte(prefix + "137"))

	nonce, err := SolvePow(challenge)
	if err != nil {
		t.Fatalf("solve pow: %v", err)
	}
	if nonce != 137 {
		t.Fatalf("expected nonce 137, got %d", nonce)
	}
}
