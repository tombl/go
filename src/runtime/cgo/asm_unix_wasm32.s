// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build goexperiment.runtimecgopurego && linux && wasm32

#include "go_asm.h"
#include "textflag.h"

// cgoCallTrampoline is called by runtime.asmcgocall or runtime.asmcgocall_no_g
// with the native signature int32(void*) and R0 pointing to a cgoCallFrame.
//
// WebAssembly checks the signature of an indirect call exactly, so the
// frame's fn is not a libc function but one of the _cgo_libc_* adapters
// below, which all share this signature. fn is the adapter's entry PC.
// runtime·wasmFuncEntry lists entry PCs in table order and is sorted, so
// find the adapter's table index by binary search.
TEXT ·cgoCallTrampoline(SB),NOSPLIT|NOFRAME,$0
	// R1 and R2 are the bounds of the search, R3 is its midpoint and
	// R4 is fn. Index 0 is nil.
	Get R0
	I32Load $cgoCallFrame_fn
	Set R4
	I32Const $1
	Set R1
	I32Const $runtime·wasmFuncCountData(SB)
	I32Load $0
	I32Const $1
	I32Add
	Set R2
	Block
	Loop
		Get R1
		Get R2
		I32GeU
		BrIf $1

		Get R1
		Get R2
		Get R1
		I32Sub
		I32Const $1
		I32ShrU
		I32Add
		Set R3

		I32Const $runtime·wasmFuncEntry(SB)
		Get R3
		I32Const $2
		I32Shl
		I32Add
		I32Load $0
		Get R4
		I32LtU
		If
			Get R3
			I32Const $1
			I32Add
			Set R1
		Else
			Get R3
			Set R2
		End
		Br $0
	End
	End

	I32Const $runtime·wasmFuncEntry(SB)
	Get R1
	I32Const $2
	I32Shl
	I32Add
	I32Load $0
	Get R4
	I32Ne
	If
		Unreachable
	End

	Get R0
	Get R1
	CallIndirect $0
	Return

// Each _cgo_libc_* adapter calls a libc function with the arguments in the
// cgoCallFrame at R0 and stores its result in the frame's r1.
#define ARG0 Get R0; I32Load $cgoCallFrame_a0
#define ARG1 Get R0; I32Load $cgoCallFrame_a1
#define ARG2 Get R0; I32Load $cgoCallFrame_a2
#define ARG3 Get R0; I32Load $cgoCallFrame_a3
#define LIBC0(name, fn) \
	TEXT name(SB),NOSPLIT|NOFRAME,$0; \
	Get R0; \
	Call fn(SB); \
	I32Store $cgoCallFrame_r1; \
	I32Const $0; \
	Return
#define LIBC(name, fn, args) \
	TEXT name(SB),NOSPLIT|NOFRAME,$0; \
	Get R0; \
	args; \
	Call fn(SB); \
	I32Store $cgoCallFrame_r1; \
	I32Const $0; \
	Return

LIBC0(_cgo_libc_errno_location, __errno_location)
LIBC0(_cgo_libc_clearenv, clearenv)
LIBC0(_cgo_libc_pthread_self, pthread_self)
LIBC(_cgo_libc_pthread_attr_destroy, pthread_attr_destroy, ARG0)
LIBC(_cgo_libc_pthread_attr_init, pthread_attr_init, ARG0)
LIBC(_cgo_libc_sbrk, sbrk, ARG0)
LIBC(_cgo_libc_setegid, setegid, ARG0)
LIBC(_cgo_libc_seteuid, seteuid, ARG0)
LIBC(_cgo_libc_setgid, setgid, ARG0)
LIBC(_cgo_libc_setuid, setuid, ARG0)
LIBC(_cgo_libc_sigfillset, sigfillset, ARG0)
LIBC(_cgo_libc_unsetenv, unsetenv, ARG0)
LIBC(_cgo_libc_pthread_attr_getstacksize, pthread_attr_getstacksize, ARG0; ARG1)
LIBC(_cgo_libc_pthread_attr_setdetachstate, pthread_attr_setdetachstate, ARG0; ARG1)
LIBC(_cgo_libc_pthread_attr_setstacksize, pthread_attr_setstacksize, ARG0; ARG1)
LIBC(_cgo_libc_pthread_getattr_np, pthread_getattr_np, ARG0; ARG1)
LIBC(_cgo_libc_pthread_key_create, pthread_key_create, ARG0; ARG1)
LIBC(_cgo_libc_pthread_setspecific, pthread_setspecific, ARG0; ARG1)
LIBC(_cgo_libc_setgroups, setgroups, ARG0; ARG1)
LIBC(_cgo_libc_setregid, setregid, ARG0; ARG1)
LIBC(_cgo_libc_setreuid, setreuid, ARG0; ARG1)
LIBC(_cgo_libc_pthread_attr_getstack, pthread_attr_getstack, ARG0; ARG1; ARG2)
LIBC(_cgo_libc_pthread_sigmask, pthread_sigmask, ARG0; ARG1; ARG2)
LIBC(_cgo_libc_setenv, setenv, ARG0; ARG1; ARG2)
LIBC(_cgo_libc_setresgid, setresgid, ARG0; ARG1; ARG2)
LIBC(_cgo_libc_setresuid, setresuid, ARG0; ARG1; ARG2)
LIBC(_cgo_libc_pthread_create, pthread_create, ARG0; ARG1; ARG2; ARG3)

// The runtime calls _cgo_init through the function table, and libc calls
// the thread entry and the key destructor. Record the entry PCs of their
// //go:wasmexport wrappers; see cgo_linux_wasm32.go.
GLOBL _cgo_init(SB), NOPTR, $4
DATA _cgo_init+0(SB)/4, $x_cgo_init(SB)
GLOBL ·threadentryEntry(SB), NOPTR, $4
DATA ·threadentryEntry+0(SB)/4, $x_cgo_threadentry(SB)
GLOBL ·pthreadKeyDestructorEntry(SB), NOPTR, $4
DATA ·pthreadKeyDestructorEntry+0(SB)/4, $x_cgo_pthread_key_destructor(SB)
