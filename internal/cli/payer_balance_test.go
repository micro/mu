package cli

import (
	"errors"
	"math/big"
	"strings"
	"testing"
)

func TestPayerBalance(t *testing.T) {
	for _, tc := range []struct {
		name, human string
		raw         *big.Int
		err         error
		want        string
		fund        bool
	}{
		{"rpc failure", "0", big.NewInt(0), errors.New("offline"), "unavailable", false},
		{"missing result", "0", nil, nil, "unavailable", false},
		{"confirmed zero", "0", big.NewInt(0), nil, "0 USDC on Base", true},
		{"positive", "1.25", big.NewInt(1250000), nil, "1.25 USDC on Base", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			balance, msg := payerBalance(tc.human, tc.raw, tc.err)
			if !strings.Contains(msg, tc.want) || strings.Contains(msg, "send native") != tc.fund || strings.Contains(msg, "Solana") != tc.fund {
				t.Fatal(msg)
			}
			if tc.err != nil || tc.raw == nil {
				if balance != nil || strings.Contains(msg, "0 USDC") {
					t.Fatal("unknown reported as a balance")
				}
			} else if balance != tc.raw {
				t.Fatal("lost confirmed amount")
			}
		})
	}
}
