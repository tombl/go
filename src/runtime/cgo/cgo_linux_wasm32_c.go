// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !goexperiment.runtimecgopurego && linux && wasm32

package cgo

// linux/wasm32 has only the Go implementation of runtime/cgo.
var _ = linux_wasm32_requires_GOEXPERIMENT_runtimecgopurego
