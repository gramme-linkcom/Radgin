package main

import (
	"encoding/base64"
	"testing"
)

func TestParseVars(t *testing.T) {
	js := `[["x", "Tensor", "(3, 224, 224)", "torch.float32", "tensor([...])"], ["n", "int", "", "", "5"]]`
	repr := "'" + base64.StdEncoding.EncodeToString([]byte(js)) + "'"
	v, ok := parseVars(repr)
	if !ok || len(v) != 2 || v[0].Shape != "(3, 224, 224)" || v[1].Value != "5" {
		t.Fatalf("%v %v", ok, v)
	}
}
