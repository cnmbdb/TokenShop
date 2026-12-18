package main

import "testing"

func TestVerify(t *testing.T) {
	a := Trace{"id", 1, 2, 3, "model", 10, 5}
	if verify(a, a) != "matched" || verify(a, Trace{}) != "pending" || verify(Trace{}, Trace{}) != "invalid" {
		t.Fatal("invalid baseline")
	}
	for _, change := range []func(*Trace){
		func(b *Trace) { b.Account++ }, func(b *Trace) { b.Group++ }, func(b *Trace) { b.Channel++ }, func(b *Trace) { b.Request += "x" }, func(b *Trace) { b.Model += "x" }, func(b *Trace) { b.Input++ }, func(b *Trace) { b.Output++ },
	} {
		b := a
		change(&b)
		if verify(a, b) != "mismatch" {
			t.Errorf("missed %+v", b)
		}
	}
}
