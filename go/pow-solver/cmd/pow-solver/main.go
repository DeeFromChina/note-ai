package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"

	powsolver "powsolver"
)

type request struct {
	Algorithm  string `json:"algorithm"`
	Challenge  string `json:"challenge"`
	Salt       string `json:"salt"`
	Difficulty int64  `json:"difficulty"`
	ExpireAt   string `json:"expire_at"`
}

type response struct {
	Nonce int64  `json:"nonce,omitempty"`
	Error string `json:"error,omitempty"`
}

func main() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	encoder := json.NewEncoder(os.Stdout)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			_ = encoder.Encode(response{Error: fmt.Sprintf("invalid request: %v", err)})
			continue
		}

		nonce, err := powsolver.Solve(powsolver.Challenge{
			Algorithm:  req.Algorithm,
			Challenge:  req.Challenge,
			Salt:       req.Salt,
			Difficulty: req.Difficulty,
			ExpireAt:   req.ExpireAt,
		})
		if err != nil {
			_ = encoder.Encode(response{Error: err.Error()})
			continue
		}
		_ = encoder.Encode(response{Nonce: nonce})
	}
}
