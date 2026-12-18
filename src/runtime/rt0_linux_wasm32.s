// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

#include "go_asm.h"
#include "funcdata.h"
#include "textflag.h"

TEXT _rt0_wasm32_linux(SB),NOSPLIT,$0
	MOVD $runtime·wasmStack+(m0Stack__size-16)(SB), SP

	// argc and argv are zero; sysargs fetches them from the kernel.
	Get SP
	I64Const $0
	I64Store $0

	I32Const $0 // entry PC_B
	Call runtime·rt0_go(SB)
	Drop
	Call wasm_pc_f_loop(SB)

	Return

// __main_argc_argv_envp is the native wasm32 entry point expected by musl's
// crt startup. musl has already initialized libc, TLS, and constructors before
// reaching this adapter.
TEXT __main_argc_argv_envp(SB),NOSPLIT,$0
	MOVD $runtime·wasmStack+(m0Stack__size-16)(SB), SP

	// rt0_go passes argc and argv to runtime·args.
	Get SP
	Get R0
	I32Store $0
	Get SP
	Get R1
	I32Store $4

	I32Const $0 // entry PC_B
	Call runtime·rt0_go(SB)
	Drop
	Call wasm_pc_f_loop(SB)

	// The Go scheduler does not return, but musl's main hook has an int result.
	I32Const $0
	Return

// wasmMstart is called by the kernel's callback-based clone syscall. Each
// worker has its own WebAssembly globals, so initialize SP and g from mp
// before entering the ordinary Go M startup path.
TEXT runtime·wasmMstart(SB),NOSPLIT,$0
	Get R0
	I64ExtendI32U
	Set R1
	MOVW m_g0(R1), R2
	MOVW (g_stack+stack_hi)(R2), R3
	Get R3
	I32WrapI64
	I32Const $16
	I32Sub
	Set SP
	Get R2
	Set g

	I32Const $0
	Call runtime·mstart(SB)
	Drop
	Call wasm_pc_f_loop(SB)
	Return

// wasmSigtramp is called synchronously by the kernel while a syscall import is
// suspended. The instance globals still contain the interrupted M's SP and g.
// Its WebAssembly parameters are R0 (the registered handler) and R1 (signal).
TEXT runtime·wasmSigtramp(SB),NOSPLIT,$0
	Get SP
	I64ExtendI32U
	Set R2
	Get g
	Set R3

	MOVW g_m(R3), R4
	MOVW m_gsignal(R4), R5
	MOVW (g_stack+stack_hi)(R5), R6
	Get R6
	I32WrapI64
	I32Const $32
	I32Sub
	Set SP
	Get R5
	Set g

	Get SP
	I64Const $0 // top-level return PC
	I64Store $0
	Get SP
	Get R1
	I32Store $8

	I32Const $0
	Call runtime·wasmSignalHandler(SB)
	Drop

	Get R2
	I32WrapI64
	Set SP
	Get R3
	Set g
	Return

// func asmcgocall(fn, arg unsafe.Pointer) int32
// fn is a C function, called with the native signature int32(void*) through
// its table index. C runs on m.g0, as on the register architectures. This
// keeps C frames off movable goroutine stacks and leaves curg.sched as the
// return point for a C-to-Go callback. The saved stack depth, rather than
// the absolute SP, stays valid if a callback grows curg's stack.
TEXT ·asmcgocall(SB), NOSPLIT, $8-12
	MOVW fn+0(FP), R0
	MOVW R0, 0(SP)
	CALLNORESUME runtime·wasmCFuncIndex(SB)
	MOVW 4(SP), R0
	MOVW arg+4(FP), R1

	MOVW g_m(g), R2
	MOVW m_g0(R2), R3
	Get g
	Get R3
	I64Eq
	If
		// Already on a system stack (for example while creating an M).
		Get R1
		I32WrapI64
		Get R0
		I32WrapI64
		CallIndirect $0 // native int32(void*)
		I64ExtendI32S
		Set R7
	Else
		MOVD g, R4

		// Make curg.sched describe the suspended Go call. The PC is a
		// traceback sentinel; execution resumes through this function's
		// live Wasm activation after the native call returns.
		MOVW $runtime·systemstack_switch(SB), g_sched+gobuf_pc(R4)
		I32Const $runtime·wasmSystemstackSwitchF(SB)
		I32Load $0
		I64ExtendI32U
		Set R6
		MOVW R6, g_sched+gobuf_lr(R4)
		// As in systemstack, sched.sp addresses the return slot of this
		// frame, so traceback sees systemstack_switch called from our caller.
		Get SP
		I32Const $8 // frame size
		I32Add
		I64ExtendI32U
		Set R6
		MOVW R6, g_sched+gobuf_sp(R4)

		// Preserve the location within curg rather than its absolute SP.
		MOVW g_stack+stack_hi(R4), R5
		Get R5
		Get SP
		I64ExtendI32U
		I64Sub
		Set R5

		// Switch to g0 and leave a small save area.
		MOVW g_sched+gobuf_sp(R3), R6
		Get R6
		I32WrapI64
		I32Const $16
		I32Sub
		Set SP
		MOVW R4, 0(SP)
		MOVW R5, 4(SP)
		MOVD R3, g

		Get R1
		I32WrapI64
		Get R0
		I32WrapI64
		CallIndirect $0 // native int32(void*)
		I64ExtendI32S
		Set R7

		// A callback may have moved curg's stack. Recover SP from the
		// saved depth, then restore the instance-local g register.
		MOVW 0(SP), R4
		MOVW 4(SP), R5
		MOVW g_stack+stack_hi(R4), R6
		Get R6
		Get R5
		I64Sub
		I32WrapI64
		Set SP
		MOVD R4, g
	End

	MOVW R7, ret+8(FP)
	RET

// Called from native cgo wrappers. This follows the C ABI directly rather
// than Go's continuation ABI; its wasm result is the current goroutine stack
// high address.
TEXT _cgo_topofstack(SB), NOSPLIT|NOFRAME, $0
	Get g
	I32WrapI64
	I32Load $g_m
	I32Load $m_curg
	I32Load $(g_stack+stack_hi)
	Return

// void crosscall1(void (*fn)(void), void (*setg)(void*), void *g)
// R0, R1, and R2 are the three native wasm parameters. setg has the common
// cgo wrapper type at index 1; fn is a Go continuation function at index 0.
TEXT crosscall1(SB), NOSPLIT|NOFRAME, $0
	Get R2
	Get R1
	CallIndirect $1
	// fn (mstart) returns normally when a cgo M exits, so that the pthread
	// library can free its stack. As in a wasmexport wrapper, push a return
	// address naming crosscall1 so that this normal return can be told apart
	// from the continuations after a stack switch.
	Get SP
	I32Const $8
	I32Sub
	Set SP
	Get SP
	I32Const $crosscall1(SB)
	I32Store $0
	Get SP
	I32Const $runtime·wasmCrosscall1F(SB)
	I32Load $0
	I32Store $4
	I32Const $0
	Get R0
	CallIndirect $0
	// A Go continuation returns 1 when a stack switch unwinds the native
	// WebAssembly call stack. Resume from the PC saved on the linear Go stack
	// until fn returns normally to crosscall1.
	If
		I32Const $crosscall1(SB)
		Call wasm_pc_f_loop_export(SB)
	End
	Return

// void setg_gcc(void *g). Each pthread is a separate WebAssembly instance,
// so assigning the instance-local g global is the TLS operation Go needs.
TEXT runtime·wasmSetgGCC(SB), NOSPLIT|NOFRAME, $0
	Get R0
	I64ExtendI32U
	Set g
	Return

// func setg(gg *g). Go's TLS is the instance-local g global on wasm.
TEXT runtime·setg(SB), NOSPLIT, $0-4
	MOVW gg+0(FP), R0
	MOVD R0, g
	RET

// func wasmCgoInit(fn, gp, setg uintptr)
// fn and setg are table indices.
TEXT runtime·wasmCgoInit(SB), NOSPLIT, $0-12
	I32Load gp+4(FP)
	I32Load setg+8(FP)
	I32Const $0
	I32Const $0
	I32Load fn+0(FP)
	CallIndirect $2 // native void(void*, void (*)(void*), void**, void**)
	RET

// func cgocallback(fn, frame, ctxt uintptr)
//
// Entry is on m.g0 through the native crosscall2 wasm export. Move onto
// m.curg for cgocallbackg, preserving both goroutines' scheduler state. The
// ordinary Go CALL below is deliberately used after the manual stack switch:
// its continuation machinery lets exitsyscall or the callback itself schedule
// and later resume at the matching PC on the linear Go stack.
TEXT runtime·cgocallback(SB), NOSPLIT, $16-12
	NO_LOCAL_POINTERS

	// A nil function is the pthread-key destructor path. Restore the g saved
	// by cgoBindM, return the borrowed M to the extra list, and leave g nil.
	MOVW fn+0(FP), R0
	Get R0
	I64Eqz
	If
		MOVW frame+4(FP), R1
		MOVD R1, g
		CALLNORESUME runtime·dropm(SB)
		RET
	End

	// A callback from a C-created pthread enters a fresh Wasm instance whose
	// g global is zero. Borrow and bind an extra M before dereferencing g. Both
	// this assembly entry and the wasmexport wrapper are nosplit, so they can
	// safely execute on the native pthread stack until needAndBindM installs
	// accurate temporary g0 bounds.
	Get g
	I64Eqz
	If
		CALLNORESUME runtime·needAndBindM(SB)
	End

	MOVW g_m(g), R0
	MOVW m_g0(R0), R1
	MOVW m_curg(R0), R2

	// Save the previous g0 scheduler SP where unwindm expects it. Keep this
	// word below the active frame: 0(SP)..12(SP) is the outgoing argument
	// area for cgocallbackg.
	MOVW g_sched+gobuf_sp(R1), R3
	Get SP
	I32Const $8
	I32Sub
	I64ExtendI32U
	Set R7
	MOVW R3, 0(R7)
	MOVW R7, g_sched+gobuf_sp(R1)

	// Open a frame below curg.sched.sp whose return slot (the 8 bytes at
	// 16(SP), logical PC then PC_F handle) holds curg.sched, so that a
	// traceback of curg continues into the Go code that made the cgo call.
	// The slot also preserves curg.sched while the callback owns curg.
	// Capture the incoming arguments before changing SP: FP-relative wasm
	// operands are derived from the live linear stack pointer.
	MOVW fn+0(FP), R4
	MOVW frame+4(FP), R5
	MOVW ctxt+8(FP), R6
	MOVW g_sched+gobuf_sp(R2), R3
	Get R3
	I32WrapI64
	I32Const $24
	I32Sub
	Set SP
	MOVW g_sched+gobuf_pc(R2), R7
	MOVW R7, 16(SP)
	MOVW g_sched+gobuf_lr(R2), R7
	MOVW R7, 20(SP)
	MOVW R4, 0(SP)
	MOVW R5, 4(SP)
	MOVW R6, 8(SP)
	MOVD R2, g

	CALL runtime·cgocallbackg(SB)

	// Restore curg.sched before returning to the suspended C activation.
	MOVW 16(SP), R0
	MOVW R0, g_sched+gobuf_pc(g)
	MOVW 20(SP), R0
	MOVW R0, g_sched+gobuf_lr(g)
	Get SP
	I32Const $24
	I32Add
	I64ExtendI32U
	Set R0
	MOVW R0, g_sched+gobuf_sp(g)

	// Return to g0 and restore the scheduler SP saved at callback entry.
	MOVW g_m(g), R0
	MOVW m_g0(R0), R1
	MOVD R1, g
	MOVW g_sched+gobuf_sp(R1), R2
	MOVW 0(R2), R3
	MOVW R3, g_sched+gobuf_sp(g)
	Get R2
	I32WrapI64
	I32Const $8
	I32Add
	Set SP
	RET
