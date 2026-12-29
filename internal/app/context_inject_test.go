package app

import (
	"strings"
	"testing"
)

func TestInjectionEndpoint(t *testing.T) {
	if got := injectionEndpoint(ResourceEndpoint{Status: "invalid", Problem: "internal"}); got != "(endpoint invalid here)" {
		t.Fatal(got)
	}
	if got := injectionEndpoint(ResourceEndpoint{Status: "resolved", URI: strings.Repeat("界", 201)}); got != "`"+strings.Repeat("界", 199)+"…`" {
		t.Fatal(got)
	}
}
