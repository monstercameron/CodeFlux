//go:build !js || !wasm

package main

// The runnable client is the js/wasm build. This sentinel keeps repository-wide
// native package discovery and tests deterministic.
func main() {}
