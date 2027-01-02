// memfs.js: an in-memory file system for Go programs built with
// GOOS=js GOARCH=wasm. Go's syscall package calls Node's fs API in its
// callback style (globalThis.fs) and asks globalThis.process for the
// working directory; wasm_exec.js only provides stand-ins that fail, so
// load this file first and install what it makes:
//
//	const { fs, process } = MemFS.create({ stdout, stderr });
//	globalThis.fs = fs; globalThis.process = process;
//
// Standard input is fed with fs.stdin.push(bytes) and ended with
// fs.stdin.end(). Every change to a file or folder is reported to
// onChange, so a copy in another worker can follow with fs.apply(change);
// fs.snapshot() and fs.load() move a whole tree.
(function (global) {
	"use strict";

	const S_IFMT = 0o170000, S_IFDIR = 0o040000, S_IFREG = 0o100000;
	const constants = {
		O_RDONLY: 0, O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_EXCL: 128,
		O_TRUNC: 512, O_APPEND: 1024, O_DIRECTORY: 65536,
	};

	function fail(code, path) {
		const err = new Error(code + (path ? ": " + path : ""));
		err.code = code;
		return err;
	}

	function create(options = {}) {
		const stdout = options.stdout || ((b) => console.log(new TextDecoder().decode(b)));
		const stderr = options.stderr || ((b) => console.error(new TextDecoder().decode(b)));
		const onChange = options.onChange || (() => {});
		let nextIno = 1;
		const now = () => Math.floor(Date.now());
		const newNode = (mode, data) => ({ mode, data: data || new Uint8Array(0), size: data ? data.length : 0, mtime: now(), ino: nextIno++, children: (mode & S_IFMT) === S_IFDIR ? new Set() : null });
		// Every file and folder by its absolute, clean path.
		const nodes = new Map([["/", newNode(S_IFDIR | 0o755)]]);
		// /dev/null: reads end at once, writes go nowhere.
		const devNull = { mode: 0o020666, data: new Uint8Array(0), size: 0, mtime: now(), ino: nextIno++, children: null, null: true };
		nodes.set("/dev", newNode(S_IFDIR | 0o755));
		nodes.get("/").children.add("dev");
		nodes.set("/dev/null", devNull);
		nodes.get("/dev").children.add("null");
		let cwd = "/";

		function clean(path) {
			const parts = [];
			for (const part of path.split("/")) {
				if (part === "" || part === ".") continue;
				if (part === "..") parts.pop();
				else parts.push(part);
			}
			return "/" + parts.join("/");
		}
		const resolve = (path) => clean(path.startsWith("/") ? path : cwd + "/" + path);
		const parentOf = (path) => clean(path + "/..");
		const baseOf = (path) => path.slice(path.lastIndexOf("/") + 1);
		const isDir = (node) => (node.mode & S_IFMT) === S_IFDIR;

		function lookup(path) {
			const node = nodes.get(path);
			if (!node) throw fail("ENOENT", path);
			return node;
		}
		function parentDir(path) {
			const parent = nodes.get(parentOf(path));
			if (!parent) throw fail("ENOENT", path);
			if (!isDir(parent)) throw fail("ENOTDIR", path);
			return parent;
		}
		function add(path, node) {
			parentDir(path).children.add(baseOf(path));
			nodes.set(path, node);
		}
		function remove(path) {
			const parent = nodes.get(parentOf(path));
			if (parent) parent.children.delete(baseOf(path));
			for (const key of [...nodes.keys()]) {
				if (key === path || key.startsWith(path + "/")) nodes.delete(key);
			}
		}
		function mkdirAll(path) {
			if (nodes.has(path)) return;
			mkdirAll(parentOf(path));
			add(path, newNode(S_IFDIR | 0o755));
		}
		function contents(node) {
			return node.data.subarray(0, node.size);
		}
		function writeAt(node, bytes, pos) {
			const end = pos + bytes.length;
			if (end > node.data.length) {
				const grown = new Uint8Array(Math.max(end, node.data.length * 2, 64));
				grown.set(contents(node));
				node.data = grown;
			}
			node.data.set(bytes, pos);
			node.size = Math.max(node.size, end);
			node.mtime = now();
		}
		function statOf(node) {
			return {
				dev: 1, ino: node.ino, mode: node.mode, nlink: 1, uid: 1000, gid: 1000, rdev: 0,
				size: isDir(node) ? 4096 : node.size, blksize: 4096, blocks: Math.ceil(node.size / 512),
				atimeMs: node.mtime, mtimeMs: node.mtime, ctimeMs: node.mtime,
				isDirectory: () => isDir(node), isFile: () => !isDir(node),
			};
		}

		// Standard input: chunks pushed from outside, read in order.
		const stdin = {
			chunks: [], waiting: [], ended: false,
			push(bytes) { this.chunks.push(bytes); this.flush(); },
			end() { this.ended = true; this.flush(); },
			flush() {
				while (this.waiting.length && (this.chunks.length || this.ended)) {
					const { buffer, offset, length, callback } = this.waiting.shift();
					if (!this.chunks.length) { callback(null, 0); continue; }
					const chunk = this.chunks[0];
					const n = Math.min(length, chunk.length);
					buffer.set(chunk.subarray(0, n), offset);
					if (n === chunk.length) this.chunks.shift();
					else this.chunks[0] = chunk.subarray(n);
					callback(null, n);
				}
			},
		};

		// Open files by descriptor; 0, 1 and 2 are standard input and output.
		const fds = new Map();
		let nextFd = 3;
		// Files written since they were opened, reported when closed.
		const dirty = new Set();

		function report(change) {
			try { onChange(change); } catch (e) { console.error(e); }
		}

		// Each call either returns a value for the callback or throws the
		// error to give it, as Node's fs does asynchronously.
		function callback(fn) {
			return (...args) => {
				const done = args.pop();
				let result;
				try {
					result = fn(...args);
				} catch (err) {
					if (!err.code) console.error(err);
					done(err.code ? err : fail("EIO"));
					return;
				}
				if (result instanceof Promise) return;
				done(null, result);
			};
		}

		const fs = {
			constants,
			stdin,
			writeSync(fd, buf) {
				if (fd === 1) { stdout(buf.slice()); return buf.length; }
				if (fd === 2) { stderr(buf.slice()); return buf.length; }
				const f = fds.get(fd);
				if (!f) throw fail("EBADF");
				writeAt(f.node, buf, f.pos);
				f.pos += buf.length;
				dirty.add(f.path);
				return buf.length;
			},
			open: callback((path, flags, mode) => {
				path = resolve(path);
				let node = nodes.get(path);
				if (node && (flags & constants.O_CREAT) && (flags & constants.O_EXCL)) throw fail("EEXIST", path);
				if (!node) {
					if (!(flags & constants.O_CREAT)) throw fail("ENOENT", path);
					node = newNode(S_IFREG | (mode & 0o777));
					add(path, node);
					dirty.add(path);
				}
				if ((flags & constants.O_DIRECTORY) && !isDir(node)) throw fail("ENOTDIR", path);
				if (isDir(node) && (flags & 3) !== 0) throw fail("EISDIR", path);
				if ((flags & constants.O_TRUNC) && !isDir(node) && !node.null) {
					node.size = 0;
					node.mtime = now();
					dirty.add(path);
				}
				const fd = nextFd++;
				fds.set(fd, { path, node, flags, pos: 0 });
				return fd;
			}),
			close: callback((fd) => {
				const f = fds.get(fd);
				if (!f) {
					if (fd <= 2) return;
					throw fail("EBADF");
				}
				fds.delete(fd);
				const stillOpen = [...fds.values()].some((o) => o.path === f.path);
				if (dirty.has(f.path) && !stillOpen && nodes.get(f.path) === f.node) {
					dirty.delete(f.path);
					report({ op: "write", path: f.path, mode: f.node.mode, data: contents(f.node).slice() });
				}
			}),
			read(fd, buffer, offset, length, position, done) {
				if (fd === 0) {
					stdin.waiting.push({ buffer, offset, length, callback: done });
					stdin.flush();
					return;
				}
				const f = fds.get(fd);
				if (!f) return done(fail("EBADF"));
				if (isDir(f.node)) return done(fail("EISDIR", f.path));
				if (f.node.null) return done(null, 0);
				const pos = position === null || position === undefined ? f.pos : position;
				const data = contents(f.node);
				const n = Math.max(0, Math.min(length, data.length - pos));
				buffer.set(data.subarray(pos, pos + n), offset);
				if (position === null || position === undefined) f.pos += n;
				done(null, n);
			},
			write(fd, buffer, offset, length, position, done) {
				const bytes = buffer.subarray(offset, offset + length);
				if (fd === 1 || fd === 2) {
					(fd === 1 ? stdout : stderr)(bytes.slice());
					return done(null, length);
				}
				const f = fds.get(fd);
				if (!f) return done(fail("EBADF"));
				if (f.node.null) return done(null, length);
				const append = (f.flags & constants.O_APPEND) !== 0;
				const pos = append ? f.node.size : position === null || position === undefined ? f.pos : position;
				writeAt(f.node, bytes, pos);
				if (position === null || position === undefined) f.pos = pos + length;
				dirty.add(f.path);
				done(null, length);
			},
			fstat: callback((fd) => {
				if (fd <= 2) return statOf({ mode: 0o020620, size: 0, mtime: now(), ino: fd });
				const f = fds.get(fd);
				if (!f) throw fail("EBADF");
				return statOf(f.node);
			}),
			stat: callback((path) => statOf(lookup(resolve(path)))),
			lstat: callback((path) => statOf(lookup(resolve(path)))),
			readdir: callback((path) => {
				const node = lookup(resolve(path));
				if (!isDir(node)) throw fail("ENOTDIR", path);
				return [...node.children].sort();
			}),
			mkdir: callback((path, perm) => {
				path = resolve(path);
				if (nodes.has(path)) throw fail("EEXIST", path);
				add(path, newNode(S_IFDIR | (perm & 0o777)));
				report({ op: "mkdir", path });
			}),
			rmdir: callback((path) => {
				path = resolve(path);
				const node = lookup(path);
				if (!isDir(node)) throw fail("ENOTDIR", path);
				if (node.children.size) throw fail("ENOTEMPTY", path);
				if (path === "/") throw fail("EBUSY", path);
				remove(path);
				report({ op: "remove", path });
			}),
			unlink: callback((path) => {
				path = resolve(path);
				if (isDir(lookup(path))) throw fail("EISDIR", path);
				remove(path);
				report({ op: "remove", path });
			}),
			rename: callback((from, to) => {
				from = resolve(from);
				to = resolve(to);
				const node = lookup(from);
				if (from === to) return;
				if (to.startsWith(from + "/")) throw fail("EINVAL", to);
				const target = nodes.get(to);
				if (target && isDir(target) && target.children.size) throw fail("ENOTEMPTY", to);
				parentDir(to);
				const moved = [...nodes.entries()].filter(([key]) => key.startsWith(from + "/"));
				if (target) remove(to);
				remove(from);
				add(to, node);
				for (const [key, child] of moved) nodes.set(to + key.slice(from.length), child);
				report({ op: "rename", path: from, to });
			}),
			chmod: callback((path, mode) => {
				const node = lookup(resolve(path));
				node.mode = (node.mode & S_IFMT) | (mode & 0o7777);
			}),
			fchmod: callback((fd, mode) => {
				const f = fds.get(fd);
				if (!f) throw fail("EBADF");
				f.node.mode = (f.node.mode & S_IFMT) | (mode & 0o7777);
			}),
			chown: callback(() => {}),
			fchown: callback(() => {}),
			lchown: callback(() => {}),
			utimes: callback((path, atime, mtime) => {
				lookup(resolve(path)).mtime = Math.floor(mtime * 1000);
			}),
			truncate: callback((path, length) => {
				const node = lookup(resolve(path));
				node.size = Math.min(node.size, length);
				if (length > node.size) writeAt(node, new Uint8Array(length - node.size), node.size);
				report({ op: "write", path: resolve(path), mode: node.mode, data: contents(node).slice() });
			}),
			ftruncate: callback((fd, length) => {
				const f = fds.get(fd);
				if (!f) throw fail("EBADF");
				f.node.size = Math.min(f.node.size, length);
				if (length > f.node.size) writeAt(f.node, new Uint8Array(length - f.node.size), f.node.size);
				dirty.add(f.path);
			}),
			fsync: callback(() => {}),
			readlink: callback((path) => { lookup(resolve(path)); throw fail("EINVAL", path); }),
			symlink: callback(() => { throw fail("ENOSYS"); }),
			link: callback(() => { throw fail("ENOSYS"); }),

			// Not Node's: what keeps copies of the tree in step.
			apply(change) {
				const path = clean(change.path);
				switch (change.op) {
				case "write": {
					mkdirAll(parentOf(path));
					let node = nodes.get(path);
					if (!node || isDir(node)) {
						if (node) remove(path);
						node = newNode(change.mode || S_IFREG | 0o644);
						add(path, node);
					}
					node.size = 0;
					writeAt(node, change.data, 0);
					break;
				}
				case "mkdir":
					mkdirAll(path);
					break;
				case "remove":
					remove(path);
					break;
				case "rename": {
					const node = nodes.get(path);
					if (!node) break;
					const to = clean(change.to);
					const moved = [...nodes.entries()].filter(([key]) => key.startsWith(path + "/"));
					remove(to);
					remove(path);
					mkdirAll(parentOf(to));
					add(to, node);
					for (const [key, child] of moved) nodes.set(to + key.slice(path.length), child);
					break;
				}
				}
			},
			// The folders and files under root, as fs.load takes them.
			snapshot(root = "/") {
				root = clean(root);
				const dirs = [], files = [];
				for (const [path, node] of nodes) {
					if (path !== root && !path.startsWith(root === "/" ? "/" : root + "/")) continue;
					if (node.null || path === "/dev") continue;
					if (isDir(node)) dirs.push(path);
					else files.push({ path, mode: node.mode, data: contents(node).slice() });
				}
				return { dirs, files };
			},
			load({ dirs = [], files = [] }) {
				for (const dir of dirs) mkdirAll(clean(dir));
				for (const file of files) fs.apply({ op: "write", path: file.path, mode: file.mode, data: file.data });
			},
		};

		const process = {
			pid: 1, ppid: 0,
			getuid: () => 1000, getgid: () => 1000, geteuid: () => 1000, getegid: () => 1000,
			getgroups: () => [], umask: () => 0o022,
			cwd: () => cwd,
			chdir(path) {
				path = resolve(path);
				const node = nodes.get(path);
				if (!node) throw fail("ENOENT", path);
				if (!isDir(node)) throw fail("ENOTDIR", path);
				cwd = path;
			},
		};
		return { fs, process };
	}

	global.MemFS = { create };
})(globalThis);
