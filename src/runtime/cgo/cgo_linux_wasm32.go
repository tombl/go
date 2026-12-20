// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build goexperiment.runtimecgopurego

package cgo

import (
	"internal/abi"
	"unsafe"
)

// linux/wasm32 links libc statically. The _cgo_libc_* symbols are adapters
// in asm_unix_wasm32.s that call these functions directly, so the C prelink
// must keep them even though only Go refers to them.
//
//go:cgo_import_static __errno_location
//go:cgo_import_static clearenv
//go:cgo_import_static pthread_attr_destroy
//go:cgo_import_static pthread_attr_getstack
//go:cgo_import_static pthread_attr_getstacksize
//go:cgo_import_static pthread_attr_init
//go:cgo_import_static pthread_attr_setdetachstate
//go:cgo_import_static pthread_attr_setstacksize
//go:cgo_import_static pthread_create
//go:cgo_import_static pthread_getattr_np
//go:cgo_import_static pthread_key_create
//go:cgo_import_static pthread_self
//go:cgo_import_static pthread_setspecific
//go:cgo_import_static pthread_sigmask
//go:cgo_import_static sbrk
//go:cgo_import_static setegid
//go:cgo_import_static setenv
//go:cgo_import_static seteuid
//go:cgo_import_static setgid
//go:cgo_import_static setgroups
//go:cgo_import_static setregid
//go:cgo_import_static setresgid
//go:cgo_import_static setresuid
//go:cgo_import_static setreuid
//go:cgo_import_static setuid
//go:cgo_import_static sigfillset
//go:cgo_import_static unsetenv

//go:cgo_ldflag "-lpthread"

// cgoCallTrampoline is the C-callable assembly entrypoint used by asmcgocall.
func cgoCallTrampoline()

//go:nosplit
//go:norace
func cgoCallTrampolinePC() unsafe.Pointer {
	return unsafe.Pointer(abi.FuncPCABI0(cgoCallTrampoline))
}

// C function pointers are table indices on wasm32. The entry PCs of the
// //go:wasmexport functions below are set in asm_unix_wasm32.s.
var (
	threadentryEntry          uintptr
	pthreadKeyDestructorEntry uintptr
)

//go:linknamestd wasmCFuncIndex runtime.wasmCFuncIndex
func wasmCFuncIndex(pc uintptr) uintptr

//go:nosplit
//go:norace
func pthreadKeyDestructorPC() uintptr {
	return wasmCFuncIndex(pthreadKeyDestructorEntry)
}

//go:nosplit
//go:norace
func threadentryPC() uintptr {
	return wasmCFuncIndex(threadentryEntry)
}

// The functions below are called from C. A //go:wasmexport wrapper gives
// each one its native signature and resumes it if it switches stacks.

//go:nosplit
//go:norace
//go:wasmexport x_cgo_init
func x_cgo_init(gp, setg, tlsg, tlsbase uintptr) {
	cgoInit((*g)(unsafe.Pointer(gp)), setg, tlsg, tlsbase)
}

//go:nosplit
//go:norace
//go:wasmexport x_cgo_threadentry
func x_cgo_threadentry(v uintptr) uintptr {
	threadentry(unsafe.Pointer(v))
	return 0
}

//go:linkname runtime_cgocallback runtime.cgocallback
func runtime_cgocallback(fn, frame, ctxt uintptr)

// pthreadKeyDestructor is called by libc when a C-created thread that called
// into Go exits. A nil fn tells cgocallback to drop the M bound to g.
//
//go:nosplit
//go:norace
//go:wasmexport x_cgo_pthread_key_destructor
func pthreadKeyDestructor(g uintptr) {
	runtime_cgocallback(0, g, 0)
}

//go:nosplit
//go:norace
//go:wasmexport _cgo_wait_runtime_init_done
func _cgo_wait_runtime_init_done() uintptr {
	return cgoWaitRuntimeInitDone()
}

//go:nosplit
//go:norace
//go:wasmexport _cgo_release_context
func _cgo_release_context(ctxt uintptr) {
	cgoReleaseContext(ctxt)
}

//go:linknamestd _cgoSbrk runtime.cgoSbrk
var _cgoSbrk = cgoSbrk

// cgoSbrk allocates n bytes aligned to align for the Go heap. libc owns
// memory.grow and the process break in a cgo program, so Go suballocates
// regions that libc's sbrk returns.
//
//go:nosplit
//go:norace
func cgoSbrk(n, align uintptr) unsafe.Pointer {
	if align == 0 || align&(align-1) != 0 || n > ^uintptr(0)-align {
		return nil
	}
	// musl's sbrk serializes memory.grow and returns the old break in one
	// operation. libc's malloc uses 4 KiB-aligned increments while Go
	// reserves at 64 KiB alignment, so reserve one complete alignment unit
	// of padding and select the aligned interior. Unlike align-1 padding,
	// an align-sized increment preserves libc's page-aligned process break.
	base := asmcgocall(uintptr(libc_sbrk), n+align, 0, 0, 0, 0, 0)
	if base == ^uintptr(0) {
		return nil
	}
	return unsafe.Pointer((base + align - 1) &^ (align - 1))
}

//go:linkname _cgo_libc_sbrk _cgo_libc_sbrk
var _cgo_libc_sbrk byte
var libc_sbrk = unsafe.Pointer(&_cgo_libc_sbrk)
