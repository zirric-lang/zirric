// Package hostfs gives the files of the machine Zirric runs on as a billy filesystem rooted at a folder.
//
// It is go-billy's osfs everywhere but in the browser: there osfs keeps its own files in memory, out of reach of package os, while a browser host (cmd/zirric-wasm's memfs.js) gives package os the files of the project being edited. hostfs goes through package os on every system, so both see the same files.
package hostfs
