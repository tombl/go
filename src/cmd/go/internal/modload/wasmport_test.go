// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package modload

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/module"
	"golang.org/x/mod/sumdb/dirhash"
)

func writeWasmPortTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0o666); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWasmPort(t *testing.T) {
	mod := module.Version{Path: "example.com/Sys", Version: "v1.2.3"}
	tmp := t.TempDir()
	upstream := filepath.Join(tmp, "cache")
	writeWasmPortTree(t, upstream, map[string]string{
		"go.mod":       "module example.com/Sys\n",
		"unix/unix.go": "package unix\n",
	})
	upstreamSum, err := dirhash.HashDir(upstream, mod.String(), dirhash.Hash1)
	if err != nil {
		t.Fatal(err)
	}

	// The prepared tree lives in a separate directory reached through a
	// symlink, as with a Nix store path; the module path is case-escaped.
	root := filepath.Join(tmp, "ports")
	store := filepath.Join(tmp, "store")
	writeWasmPortTree(t, store, map[string]string{
		"go.mod":            "module example.com/Sys\n",
		"unix/unix.go":      "package unix\n",
		"unix/unix_wasm.go": "package unix\n\nconst Wasm = true\n",
	})
	portSum, err := dirhash.HashDir(store, mod.String(), dirhash.Hash1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "example.com"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(store, filepath.Join(root, "example.com", "!sys@v1.2.3")); err != nil {
		t.Skip(err)
	}
	wantDir, err := filepath.EvalSymlinks(store)
	if err != nil {
		t.Fatal(err)
	}

	index := func(t *testing.T, ports string) *wasmPortIndex {
		t.Helper()
		writeWasmPortTree(t, root, map[string]string{"ports.txt": ports})
		idx, err := readWasmPortIndex(root)
		if err != nil {
			t.Fatal(err)
		}
		return idx
	}
	good := "# module version upstream port\n" + mod.Path + " " + mod.Version + " " + upstreamSum + " " + portSum + "\n"

	t.Run("ok", func(t *testing.T) {
		dir, sum, err := index(t, good).port(mod, upstreamSum, upstream)
		if err != nil || dir != wantDir || sum != portSum {
			t.Fatalf("port = %q, %q, %v; want %q, %q, nil", dir, sum, err, wantDir, portSum)
		}
	})

	t.Run("unlisted path", func(t *testing.T) {
		other := module.Version{Path: "example.com/other", Version: "v1.2.3"}
		dir, _, err := index(t, good).port(other, upstreamSum, upstream)
		if dir != "" || err != nil {
			t.Fatalf("port = %q, %v; want \"\", nil", dir, err)
		}
	})

	errorCases := []struct {
		name, ports string
		mod         module.Version
		upstream    string
		want        string
	}{
		{
			name:  "missing version",
			ports: good,
			mod:   module.Version{Path: mod.Path, Version: "v1.2.4"},
			want:  "no linux/wasm32 port in GOWASMPORTS (ported versions: v1.2.3)",
		},
		{
			name:     "identity",
			ports:    good,
			mod:      mod,
			upstream: "h1:other=",
			want:     "was prepared from " + upstreamSum + ", but the verified module is h1:other=",
		},
		{
			name:  "tree hash",
			ports: mod.Path + " " + mod.Version + " " + upstreamSum + " " + upstreamSum + "\n",
			mod:   mod,
			want:  "has hash " + portSum + ", but ports.txt records " + upstreamSum,
		},
	}
	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			sum := upstreamSum
			if tc.upstream != "" {
				sum = tc.upstream
			}
			dir, _, err := index(t, tc.ports).port(tc.mod, sum, upstream)
			if dir != "" || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("port = %q, %v; want error containing %q", dir, err, tc.want)
			}
		})
	}

	t.Run("go.mod", func(t *testing.T) {
		changed := filepath.Join(tmp, "changed")
		writeWasmPortTree(t, changed, map[string]string{"unix/unix.go": "package unix\n"})
		for _, gomod := range []string{"", "module example.com/Sys\n\nrequire example.com/x v1.0.0\n"} {
			if gomod != "" {
				writeWasmPortTree(t, changed, map[string]string{"go.mod": gomod})
			}
			// A go.mod difference is reported before the tree hash is checked.
			if err := os.Remove(filepath.Join(root, "example.com", "!sys@v1.2.3")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(changed, filepath.Join(root, "example.com", "!sys@v1.2.3")); err != nil {
				t.Fatal(err)
			}
			_, _, err := index(t, good).port(mod, upstreamSum, upstream)
			if err == nil || !strings.Contains(err.Error(), "changes go.mod") {
				t.Fatalf("go.mod %q: port error = %v; want changes go.mod", gomod, err)
			}
		}
	})
}

func TestReadWasmPortIndexErrors(t *testing.T) {
	if _, err := readWasmPortIndex("relative"); err == nil || !strings.Contains(err.Error(), "not an absolute path") {
		t.Errorf("relative root: %v", err)
	}
	for _, tc := range []struct{ ports, want string }{
		{"example.com/m v1.0.0 h1:a=\n", "want \"module version h1:upstream h1:port\""},
		{"example.com/m v1.0.0 sha:a= h1:b=\n", "want \"module version h1:upstream h1:port\""},
		{"example.com/m latest h1:a= h1:b=\n", "ports.txt:1:"},
		{"\nexample.com/m v1.0.0 h1:a= h1:b=\nexample.com/m v1.0.0 h1:a= h1:b=\n", "ports.txt:3: duplicate entry"},
	} {
		root := t.TempDir()
		writeWasmPortTree(t, root, map[string]string{"ports.txt": tc.ports})
		if _, err := readWasmPortIndex(root); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("ports.txt %q: error %v, want %q", tc.ports, err, tc.want)
		}
	}
}

func TestWasmPortSetCaches(t *testing.T) {
	root := t.TempDir()
	writeWasmPortTree(t, root, map[string]string{"ports.txt": ""})
	var s wasmPortSet
	mod := module.Version{Path: "example.com/m", Version: "v1.0.0"}
	calls := 0
	for range 2 {
		dir, ok, err := s.lookup(root, mod, func() (string, string) { calls++; return "h1:x=", "" })
		if dir != "" || ok || err != nil {
			t.Fatalf("lookup = %q, %v, %v", dir, ok, err)
		}
	}
	if calls != 1 {
		t.Errorf("upstream called %d times, want 1", calls)
	}
	if _, ok := s.used.Load(mod); ok {
		t.Errorf("unported module recorded as used")
	}
}
