// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package modload

// Prepared linux/wasm32 module sources (GOWASMPORTS).
//
// Some modules, notably golang.org/x/sys, carry per-GOOS/GOARCH source that
// upstream does not provide for linux/wasm32. GOWASMPORTS names a read-only
// directory of source trees prepared for exact upstream module versions:
//
//	$GOWASMPORTS/ports.txt
//	$GOWASMPORTS/<escaped module path>@<escaped version>/   (module root)
//
// Each line of ports.txt, ignoring blank lines and # comments, is
//
//	<module path> <version> <upstream hash> <port hash>
//
// The upstream hash is the module's go.sum hash. The port hash is the same
// hash (dirhash.Hash1, with file names prefixed by path@version) of the
// prepared tree.
//
// When loading packages for GOOS=linux GOARCH=wasm32, after a module has been
// downloaded and verified against go.sum and GOSUMDB as usual, its packages
// are loaded from the prepared tree instead of the module cache, provided
// that the upstream hash equals the verified hash, the prepared go.mod is
// byte-identical to the upstream one (so the module graph is unchanged),
// and the prepared tree matches the port hash. Otherwise loading fails.
// A module path listed in ports.txt must be ported: selecting a version
// without a port is an error. Main modules, directory replacements and
// vendored builds are never substituted.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"cmd/go/internal/fsys"

	"golang.org/x/mod/module"
	"golang.org/x/mod/sumdb/dirhash"
)

// wasmPortIndex is a parsed $GOWASMPORTS/ports.txt.
type wasmPortIndex struct {
	root     string
	ports    map[module.Version]wasmPortEntry
	versions map[string][]string // module path → versions in ports, in file order
}

type wasmPortEntry struct {
	upstream string // go.sum hash of the upstream module
	port     string // hash of the prepared tree
}

func readWasmPortIndex(root string) (*wasmPortIndex, error) {
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("GOWASMPORTS=%s is not an absolute path", root)
	}
	file := filepath.Join(root, "ports.txt")
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("GOWASMPORTS: %v", err)
	}
	idx := &wasmPortIndex{
		root:     root,
		ports:    make(map[module.Version]wasmPortEntry),
		versions: make(map[string][]string),
	}
	for i, line := range strings.Split(string(data), "\n") {
		if j := strings.IndexByte(line, '#'); j >= 0 {
			line = line[:j]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 4 || !strings.HasPrefix(f[2], "h1:") || !strings.HasPrefix(f[3], "h1:") {
			return nil, fmt.Errorf("%s:%d: want \"module version h1:upstream h1:port\"", file, i+1)
		}
		m := module.Version{Path: f[0], Version: f[1]}
		if err := module.Check(m.Path, m.Version); err != nil {
			return nil, fmt.Errorf("%s:%d: %v", file, i+1, err)
		}
		if _, dup := idx.ports[m]; dup {
			return nil, fmt.Errorf("%s:%d: duplicate entry for %v", file, i+1, m)
		}
		idx.ports[m] = wasmPortEntry{upstream: f[2], port: f[3]}
		idx.versions[m.Path] = append(idx.versions[m.Path], m.Version)
	}
	return idx, nil
}

// port returns the prepared tree for mod and its hash, given the verified
// hash and module cache directory of the upstream module. It returns dir ""
// if mod's path is not ported.
func (idx *wasmPortIndex) port(mod module.Version, upstreamSum, upstreamDir string) (dir, sum string, err error) {
	e, ok := idx.ports[mod]
	if !ok {
		if vs := idx.versions[mod.Path]; len(vs) > 0 {
			return "", "", fmt.Errorf("no linux/wasm32 port in GOWASMPORTS (ported versions: %s)", strings.Join(vs, ", "))
		}
		return "", "", nil
	}
	if upstreamSum != e.upstream {
		return "", "", fmt.Errorf("linux/wasm32 port in GOWASMPORTS was prepared from %s, but the verified module is %s", e.upstream, upstreamSum)
	}
	escPath, err := module.EscapePath(mod.Path)
	if err != nil {
		return "", "", err
	}
	escVers, err := module.EscapeVersion(mod.Version)
	if err != nil {
		return "", "", err
	}
	// Resolve symlinks so that the tree may be a link to an immutable store
	// path; dirhash does not descend through a symlinked root.
	dir, err = filepath.EvalSymlinks(filepath.Join(idx.root, escPath+"@"+escVers))
	if err != nil {
		return "", "", fmt.Errorf("linux/wasm32 port in GOWASMPORTS: %v", err)
	}
	if from, replaced := fsys.DirContainsReplacement(dir); replaced {
		return "", "", fmt.Errorf("overlay contains a replacement for %s. Files in a GOWASMPORTS tree (%s) must not be replaced", from, dir)
	}
	upMod, upErr := os.ReadFile(filepath.Join(upstreamDir, "go.mod"))
	portMod, portErr := os.ReadFile(filepath.Join(dir, "go.mod"))
	for _, err := range []error{upErr, portErr} {
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", "", err
		}
	}
	if (upErr == nil) != (portErr == nil) || !bytes.Equal(upMod, portMod) {
		return "", "", fmt.Errorf("linux/wasm32 port in GOWASMPORTS changes go.mod")
	}
	sum, err = dirhash.HashDir(dir, mod.String(), dirhash.Hash1)
	if err != nil {
		return "", "", fmt.Errorf("linux/wasm32 port in GOWASMPORTS: %v", err)
	}
	if sum != e.port {
		return "", "", fmt.Errorf("linux/wasm32 port %s has hash %s, but ports.txt records %s", dir, sum, e.port)
	}
	return dir, sum, nil
}

// wasmPortSet caches port resolution for the life of the process.
type wasmPortSet struct {
	indexOnce sync.Once
	index     *wasmPortIndex
	indexErr  error
	results   sync.Map // module.Version → *wasmPortResult
	used      sync.Map // module.Version → *wasmPortResult, verified ports only
}

type wasmPortResult struct {
	once     sync.Once
	dir, sum string
	err      error
}

var wasmPorts wasmPortSet

// lookup returns the prepared tree under root to use for mod, if any.
// upstream returns the verified hash and module cache directory of mod.
func (s *wasmPortSet) lookup(root string, mod module.Version, upstream func() (sum, dir string)) (dir string, ok bool, err error) {
	s.indexOnce.Do(func() { s.index, s.indexErr = readWasmPortIndex(root) })
	if s.indexErr != nil {
		return "", false, s.indexErr
	}
	v, _ := s.results.LoadOrStore(mod, new(wasmPortResult))
	r := v.(*wasmPortResult)
	r.once.Do(func() {
		sum, udir := upstream()
		r.dir, r.sum, r.err = s.index.port(mod, sum, udir)
		if r.err == nil && r.dir != "" {
			s.used.Store(mod, r)
		}
	})
	return r.dir, r.dir != "", r.err
}

// WasmPort returns the directory and hash of the verified GOWASMPORTS
// tree used for mod, or empty strings if no port was used.
func WasmPort(mod module.Version) (dir, sum string) {
	v, ok := wasmPorts.used.Load(mod)
	if !ok {
		return "", ""
	}
	r := v.(*wasmPortResult)
	return r.dir, r.sum
}
