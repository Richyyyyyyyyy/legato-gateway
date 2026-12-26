package main

import "testing"

func TestPurchaseRequiresExactlyOneArgument(t *testing.T) {
	for _, args := range [][]string{
		{"record-statement", "-file", "first", "-file=second"},
		{"record-statement", "-file=", "-file", "second"},
		{"obligation", "-attempt=a", "-attempt", "b"},
		{"record-statement", "-file=x", "extra"},
		{"record-statement"},
	} {
		if _, err := purchaseArg(args); err == nil {
			t.Error("ambiguous operator input", args)
		}
	}
	if name, err := purchaseArg([]string{"record-statement", "-file", "reviewed.json"}); err != nil || name != "reviewed.json" {
		t.Fatal(name, err)
	}
}
