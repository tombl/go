// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"debug/dwarf"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On wasm32, runtime.asmcgocall calls every wrapper through call_indirect
// with type int32(void*), which WebAssembly checks exactly.

func TestWasm32WrapperSignature(t *testing.T) {
	oldGoarch := goarch
	goarch = "wasm32"
	t.Cleanup(func() { goarch = oldGoarch })

	p := &Package{PtrSize: 4, IntSize: 4, Written: make(map[string]bool)}
	n := &Name{
		Go:       "wrapped",
		C:        "wrapped",
		Mangle:   "_Cfunc_wrapped",
		FuncType: &FuncType{},
	}
	path := filepath.Join(t.TempDir(), "wrapper.c")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	p.writeOutputFunc(out, n)
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	generated := string(contents)
	if !strings.Contains(generated, "int\n_cgo") || !strings.Contains(generated, "\treturn 0;\n") {
		t.Fatalf("wasm32 wrapper does not implement int(void*) ABI:\n%s", generated)
	}
}

func TestWasm32MallocWrapperSignature(t *testing.T) {
	oldGoarch := goarch
	goarch = "wasm32"
	t.Cleanup(func() { goarch = oldGoarch })

	generated := (&Package{PtrSize: 4, IntSize: 4}).cMallocDefC()
	for _, want := range []string{"int _cgo", "return 0;"} {
		if !strings.Contains(generated, want) {
			t.Fatalf("wasm32 malloc wrapper is missing %q:\n%s", want, generated)
		}
	}
}

func TestWasm32ScalarAlignment(t *testing.T) {
	// Go aligns 8-byte scalars to 8 on wasm32, as C does, although
	// pointers are 4 bytes. cgo's argument frames must agree.
	oldGoarch := goarch
	goarch = "wasm32"
	t.Cleanup(func() { goarch = oldGoarch })

	p := &Package{PtrSize: 4, IntSize: 4}
	var conv typeConv
	conv.Init(p.PtrSize, p.IntSize)
	conv.maxAlign = 8
	u64 := conv.Type(&dwarf.UintType{BasicType: dwarf.BasicType{
		CommonType: dwarf.CommonType{ByteSize: 8, Name: "unsigned long long"},
	}}, token.NoPos)
	if u64.Align != 8 {
		t.Fatalf("uint64 alignment = %d, want 8", u64.Align)
	}
	i32 := conv.Type(&dwarf.IntType{BasicType: dwarf.BasicType{
		CommonType: dwarf.CommonType{ByteSize: 4, Name: "int"},
	}}, token.NoPos)
	// f(int, uint64): the uint64 is at offset 8, after 4 bytes of padding.
	frame, size := p.structType(&Name{FuncType: &FuncType{Params: []*Type{i32, u64}}})
	if size != 16 || !strings.Contains(frame, "__pad4[4]") {
		t.Fatalf("frame = %q, size %d; want uint64 at offset 8", frame, size)
	}
}
