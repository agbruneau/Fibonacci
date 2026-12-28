//go:build js && wasm

package main

import (
	"fmt"
	"syscall/js"
)

func main() {
	global := js.Global()
	global.Set("verifyCertJSON", js.FuncOf(jsVerifyCertJSON))
	global.Set("compareCertsJSON", js.FuncOf(jsCompareCertsJSON))
	global.Set("newFrameVerifier", js.FuncOf(jsNewFrameVerifier))
	global.Set("verifyMerkleInclusionJSON", js.FuncOf(jsVerifyMerkleInclusionJSON))
	global.Set("__titancertWasmReady", true)
	select {}
}

func jsVerifyCertJSON(_ js.Value, args []js.Value) any {
	if len(args) < 1 || args[0].Type() != js.TypeString {
		return marshalResultJSON(certFailResult("verifyCertJSON requires (jsonStr, pubkeyHex?, requireEd25519?)"))
	}
	jsonStr := args[0].String()
	pubkeyHex := ""
	if len(args) >= 2 && args[1].Type() == js.TypeString {
		pubkeyHex = args[1].String()
	}
	requireEd25519 := false
	if len(args) >= 3 && args[2].Type() == js.TypeBoolean {
		requireEd25519 = args[2].Bool()
	}
	return marshalResultJSON(VerifyCertJSON(jsonStr, pubkeyHex, requireEd25519))
}

func jsCompareCertsJSON(_ js.Value, args []js.Value) any {
	if len(args) < 2 || args[0].Type() != js.TypeString || args[1].Type() != js.TypeString {
		return marshalResultJSON(CompareCertsResult{
			OK:     false,
			Status: statusVerificationFailed,
			Error:  "compareCertsJSON requires (leftJSON, rightJSON)",
		})
	}
	return marshalResultJSON(CompareCertsJSON(args[0].String(), args[1].String()))
}

func jsNewFrameVerifier(_ js.Value, args []js.Value) any {
	expectedKind := "auto"
	if len(args) >= 1 && args[0].Type() == js.TypeString {
		expectedKind = args[0].String()
	}
	var merkleChunkBytes uint64
	if len(args) >= 2 && args[1].Type() == js.TypeNumber {
		n := args[1].Int()
		if n < 0 {
			return jsFrameHandleError("merkleChunkBytes cannot be negative")
		}
		merkleChunkBytes = uint64(n)
	}
	expectedRootHex := ""
	if len(args) >= 3 && args[2].Type() == js.TypeString {
		expectedRootHex = args[2].String()
	}

	fv, err := NewFrameVerifier(expectedKind, merkleChunkBytes, expectedRootHex)
	if err != nil {
		return jsFrameHandleError(err.Error())
	}
	return buildJSFrameHandle(fv)
}

func jsFrameHandleError(msg string) map[string]any {
	return map[string]any{
		"ok":    false,
		"error": msg,
	}
}

func buildJSFrameHandle(fv *FrameVerifier) map[string]any {
	var (
		pushFn    js.Func
		finishFn  js.Func
		disposeFn js.Func
		disposed  bool
	)
	releaseAll := func() {
		if disposed {
			return
		}
		disposed = true
		pushFn.Release()
		finishFn.Release()
		disposeFn.Release()
	}

	pushFn = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 1 || args[0].Type() != js.TypeObject {
			return marshalResultJSON(map[string]any{"ok": false, "error": "pushChunk requires a Uint8Array"})
		}
		length := args[0].Get("byteLength").Int()
		if length < 0 {
			return marshalResultJSON(map[string]any{"ok": false, "error": "invalid chunk byteLength"})
		}
		buf := make([]byte, length)
		if length > 0 {
			js.CopyBytesToGo(buf, args[0])
		}
		if err := fv.PushChunk(buf); err != nil {
			return marshalResultJSON(map[string]any{"ok": false, "error": err.Error()})
		}
		return marshalResultJSON(map[string]any{"ok": true})
	})

	finishFn = js.FuncOf(func(_ js.Value, args []js.Value) any {
		primes := 0
		if len(args) >= 1 && args[0].Type() == js.TypeNumber {
			primes = args[0].Int()
		}
		res := fv.Finish(primes)
		return marshalResultJSON(res)
	})

	disposeFn = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		releaseAll()
		return nil
	})

	return map[string]any{
		"ok":        true,
		"pushChunk": pushFn,
		"finish":    finishFn,
		"dispose":   disposeFn,
	}
}

func jsVerifyMerkleInclusionJSON(_ js.Value, args []js.Value) any {
	if len(args) < 3 || args[0].Type() != js.TypeObject || args[1].Type() != js.TypeString || args[2].Type() != js.TypeString {
		return marshalResultJSON(MerkleInclusionResult{
			OK:    false,
			Error: "verifyMerkleInclusionJSON requires (chunkUint8Array, proofJSON, expectedRootHex)",
		})
	}
	length := args[0].Get("byteLength").Int()
	if length < 0 {
		return marshalResultJSON(MerkleInclusionResult{
			OK:    false,
			Error: fmt.Sprintf("invalid chunk byteLength %d", length),
		})
	}
	buf := make([]byte, length)
	if length > 0 {
		js.CopyBytesToGo(buf, args[0])
	}
	return marshalResultJSON(VerifyMerkleInclusionJSON(buf, args[1].String(), args[2].String()))
}
