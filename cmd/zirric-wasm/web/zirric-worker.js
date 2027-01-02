// zirric-worker.js runs one zirric command in a web worker, as a process
// would run: `zirric lsp`, `zirric dap`, `zirric run main.zirr`.
//
// The first message starts it:
//
//	{ type: "start", module: WebAssembly.Module (or url: "zirric.wasm"),
//	  argv: ["zirric", "run", "main.zirr"], env: { HOME: "/home" },
//	  cwd: "/project", files: fs.snapshot() of memfs.js }
//
// After it: { type: "stdin", data: Uint8Array }, { type: "stdin-end" },
// and { type: "fs", change } to follow changes made elsewhere.
// The worker answers { type: "stdout" | "stderr", data: Uint8Array },
// { type: "fs", change } for its own changes, and { type: "exit", code }.
importScripts("memfs.js");

const post = (msg, transfer) => postMessage(msg, transfer || []);
const { fs, process } = MemFS.create({
	stdout: (data) => post({ type: "stdout", data }, [data.buffer]),
	stderr: (data) => post({ type: "stderr", data }, [data.buffer]),
	onChange: (change) => {
		if (!applying) post({ type: "fs", change });
	},
});
globalThis.fs = fs;
globalThis.process = process;
importScripts("wasm_exec.js");

// Changes from elsewhere are not reported back.
let applying = false;
let started = false;
const early = [];

onmessage = async (event) => {
	const msg = event.data;
	if (msg.type !== "start") {
		if (!started) early.push(msg);
		else handle(msg);
		return;
	}
	started = true;
	try {
		applying = true;
		fs.load(msg.files || {});
		applying = false;
		process.chdir(msg.cwd || "/");
		for (const queued of early.splice(0)) handle(queued);
		const module = msg.module || (await WebAssembly.compileStreaming(fetch(msg.url || "zirric.wasm")));
		const go = new Go();
		go.argv = msg.argv || ["zirric"];
		go.env = msg.env || {};
		let exited = false;
		go.exit = (code) => {
			exited = true;
			post({ type: "exit", code });
		};
		const instance = await WebAssembly.instantiate(module, go.importObject);
		await go.run(instance);
		if (!exited) post({ type: "exit", code: 0 });
	} catch (err) {
		const text = new TextEncoder().encode(String(err && err.stack || err) + "\n");
		post({ type: "stderr", data: text }, [text.buffer]);
		post({ type: "exit", code: 1 });
	}
};

function handle(msg) {
	switch (msg.type) {
	case "stdin":
		fs.stdin.push(msg.data);
		break;
	case "stdin-end":
		fs.stdin.end();
		break;
	case "fs":
		applying = true;
		try { fs.apply(msg.change); } finally { applying = false; }
		break;
	}
}
