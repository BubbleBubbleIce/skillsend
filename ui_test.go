package main

import "testing"

func TestValidateLoopbackAddr(t *testing.T) {
	allowed := []string{"127.0.0.1:0", "localhost:49856", "[::1]:0"}
	for _, addr := range allowed {
		if err := validateLoopbackAddr(addr); err != nil {
			t.Errorf("validateLoopbackAddr(%q) = %v, want nil", addr, err)
		}
	}
	rejected := []string{":3000", "0.0.0.0:3000", "[::]:3000", "192.168.1.20:3000", "example.com:3000", "not-an-address"}
	for _, addr := range rejected {
		if err := validateLoopbackAddr(addr); err == nil {
			t.Errorf("validateLoopbackAddr(%q) = nil, want refusal", addr)
		}
	}
}
