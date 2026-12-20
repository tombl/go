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

// func setg(gg *g). Go's TLS is the instance-local g global on wasm.
TEXT runtime·setg(SB), NOSPLIT, $0-4
	MOVW gg+0(FP), R0
	MOVD R0, g
	RET
