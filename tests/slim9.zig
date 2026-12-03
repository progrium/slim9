//! slim9's cases (`zig build test`): a slim tree from `zig build`, run in h9
//! and compared with the stock root it was built against. The build passes
//! the h9 (SLIM9_H9), the stock root (SLIM9_ROOT), the tree (SLIM9_TREE),
//! and its architecture (SLIM9_ARCH).

const std = @import("std");

const gpa = std.testing.allocator;
const io = std.testing.io;

const Env = struct {
    h9: []const u8,
    root: []const u8,
    tree: []const u8,
    arch: []const u8,
};

var env_map: ?std.process.Environ.Map = null;

/// The environment the build gave, or a skip without a tree or a root.
fn env() !Env {
    if (env_map == null) env_map = try std.testing.environ.createMap(std.heap.page_allocator);
    const m = &env_map.?;
    const e: Env = .{
        .h9 = m.get("SLIM9_H9") orelse "h9",
        .root = m.get("SLIM9_ROOT") orelse "",
        .tree = m.get("SLIM9_TREE") orelse "",
        .arch = m.get("SLIM9_ARCH") orelse "arm64",
    };
    if (e.root.len == 0) return error.SkipZigTest;
    var buf: [std.Io.Dir.max_path_bytes]u8 = undefined;
    std.Io.Dir.cwd().access(io, try std.fmt.bufPrint(&buf, "{s}/{s}/bin/slim9", .{ e.tree, e.arch }), .{}) catch {
        std.debug.print("no slim tree at {s}; run zig build\n", .{e.tree});
        return error.SkipZigTest;
    };
    return e;
}

const Result = struct {
    code: u8,
    out: []u8,
    err: []u8,

    fn deinit(r: Result) void {
        gpa.free(r.out);
        gpa.free(r.err);
    }
};

/// Runs `h9 --dir root --arch ARCH args...`, with a 60 s timeout.
fn runRoot(e: Env, root: []const u8, args: []const []const u8) !Result {
    var argv: std.ArrayList([]const u8) = .empty;
    defer argv.deinit(gpa);
    try argv.appendSlice(gpa, &.{ e.h9, "--dir", root, "--arch", e.arch });
    try argv.appendSlice(gpa, args);
    const timeout: std.Io.Timeout = .{ .duration = .{ .raw = .fromMilliseconds(60_000), .clock = .awake } };
    var child = try std.process.spawn(io, .{ .argv = argv.items, .stdin = .ignore, .stdout = .pipe, .stderr = .pipe });
    defer child.kill(io);
    var mr_buf: std.Io.File.MultiReader.Buffer(2) = undefined;
    var mr: std.Io.File.MultiReader = undefined;
    mr.init(gpa, io, mr_buf.toStreams(), &.{ child.stdout.?, child.stderr.? });
    defer mr.deinit();
    while (mr.fill(64, timeout)) |_| {} else |err| switch (err) {
        error.EndOfStream => {},
        else => |x| {
            std.debug.print("h9 ... {s}: {t}\n", .{ args[args.len - 1], x });
            return x;
        },
    }
    try mr.checkAnyError();
    const term = try child.wait(io);
    const out = try mr.toOwnedSlice(0);
    errdefer gpa.free(out);
    const err = try mr.toOwnedSlice(1);
    const code = switch (term) {
        .exited => |c| c,
        else => {
            std.debug.print("h9 {s}: {any}\n{s}", .{ args[0], term, err });
            gpa.free(out);
            gpa.free(err);
            return error.Crashed;
        },
    };
    return .{ .code = code, .out = out, .err = err };
}

/// Runs `args` in the slim tree.
fn run(e: Env, args: []const []const u8) !Result {
    return runRoot(e, e.tree, args);
}

/// Runs `args` in the slim tree and in the stock root, and checks that both
/// give the same output, errors, and exit code.
fn expectSameAsStock(e: Env, args: []const []const u8) !void {
    const stock = try runRoot(e, e.root, args);
    defer stock.deinit();
    const r = try run(e, args);
    defer r.deinit();
    errdefer std.debug.print("{s}\nstdout: {s}\nstderr: {s}\nstock stdout: {s}\nstock stderr: {s}\n", .{ args[args.len - 1], r.out, r.err, stock.out, stock.err });
    try std.testing.expectEqualStrings(stock.out, r.out);
    try std.testing.expectEqualStrings(stock.err, r.err);
    try std.testing.expectEqual(stock.code, r.code);
}

fn expectIn(haystack: []const u8, needle: []const u8) !void {
    if (std.mem.indexOf(u8, haystack, needle) == null) {
        std.debug.print("expected {s} in:\n{s}\n", .{ needle, haystack });
        return error.TestExpectedEqual;
    }
}

/// A scratch directory, the machine's cwd (/mnt/term/cwd) with --cwd.
const Scratch = struct {
    tmp: std.testing.TmpDir,
    path: []const u8,
    buf: [std.Io.Dir.max_path_bytes]u8 = undefined,

    fn init(s: *Scratch) !void {
        s.tmp = std.testing.tmpDir(.{});
        const n = try s.tmp.dir.realPath(io, &s.buf);
        s.path = s.buf[0..n];
    }
    fn deinit(s: *Scratch) void {
        s.tmp.cleanup();
    }
};

const exe: std.Io.Dir.CreateFileOptions = .{ .permissions = .executable_file };

test "slim9 runs a command through a hard link" {
    const e = try env();
    // The tree's commands are hard links to slim9, unless it was built
    // with -Dlinks=stub.
    var buf: [std.Io.Dir.max_path_bytes]u8 = undefined;
    const st = try std.Io.Dir.cwd().statFile(io, try std.fmt.bufPrint(&buf, "{s}/{s}/bin/ls", .{ e.tree, e.arch }), .{});
    if (st.nlink <= 2) return error.SkipZigTest;
    try expectSameAsStock(e, &.{ "/bin/ls", "-d", "/rc/lib", "/adm" });
    try expectSameAsStock(e, &.{ "--rc", "echo hello world | wc; echo a b | sed 's/a/x/'" });
}

test "slim9 runs a command through a #! stub" {
    const e = try env();
    var s: Scratch = undefined;
    try s.init();
    defer s.deinit();
    try s.tmp.dir.writeFile(io, .{ .sub_path = "ls", .data = "#!/bin/slim9 -!\n", .flags = exe });
    try s.tmp.dir.writeFile(io, .{ .sub_path = "nope", .data = "#!/bin/slim9 -!\n", .flags = exe });
    const r = try run(e, &.{ "--cwd", s.path, "/mnt/term/cwd/ls", "-d", "/rc/lib", "/adm" });
    defer r.deinit();
    try std.testing.expectEqualStrings("/adm\n/rc/lib\n", r.out);
    try std.testing.expectEqual(0, r.code);
    // By hard link, a first argument of -! that isn't followed by a stub is
    // the command's own: echo prints it.
    const echo = try run(e, &.{ "--cwd", s.path, "/bin/echo", "-!", "/mnt/term/cwd", "x" });
    defer echo.deinit();
    try std.testing.expectEqualStrings("-! /mnt/term/cwd x\n", echo.out);
    // A stub for a command slim9 doesn't have.
    const no = try run(e, &.{ "--cwd", s.path, "/mnt/term/cwd/nope" });
    defer no.deinit();
    try std.testing.expectEqual(1, no.code);
    try expectIn(no.err, "slim9: no command nope");
}

test "an rc script runs when /bin/rc is a stub" {
    const e = try env();
    var s: Scratch = undefined;
    try s.init();
    defer s.deinit();
    // A /bin of its own, bound before the tree's: a copy of slim9 and an rc
    // stub. Not a bind over the tree's /bin/rc, which is a hard link to
    // slim9: hard links share a qid, so that bind would cover every
    // command, slim9 included.
    try s.tmp.dir.createDirPath(io, "bin");
    var buf: [std.Io.Dir.max_path_bytes]u8 = undefined;
    try std.Io.Dir.cwd().copyFile(try std.fmt.bufPrint(&buf, "{s}/{s}/bin/slim9", .{ e.tree, e.arch }), s.tmp.dir, "bin/slim9", io, .{});
    try s.tmp.dir.writeFile(io, .{ .sub_path = "bin/rc", .data = "#!/bin/slim9 -!\n", .flags = exe });
    try s.tmp.dir.writeFile(io, .{ .sub_path = "greet", .data = "#!/bin/rc\necho $0 $*\n", .flags = exe });
    // The script's #! runs the stub, which runs slim9 with
    // greet -! /bin/rc /mnt/term/cwd/greet a b, and rc gets what it would
    // as the interpreter itself.
    const r = try run(e, &.{ "--cwd", s.path, "--rc", "bind -b /mnt/term/cwd/bin /bin && /mnt/term/cwd/greet a b" });
    defer r.deinit();
    errdefer std.debug.print("stderr: {s}\n", .{r.err});
    try std.testing.expectEqualStrings("/mnt/term/cwd/greet a b\n", r.out);
    try std.testing.expectEqual(0, r.code);
}

test "an rc script runs when /bin/rc is a hard link" {
    const e = try env();
    var s: Scratch = undefined;
    try s.init();
    defer s.deinit();
    try s.tmp.dir.writeFile(io, .{ .sub_path = "greet", .data = "#!/bin/rc\necho $0 $*\n", .flags = exe });
    try s.tmp.dir.writeFile(io, .{ .sub_path = "strict", .data = "#!/bin/rc -e\necho strict $*\n", .flags = exe });
    // exec of greet runs slim9 as greet /mnt/term/cwd/greet a b, a name
    // that isn't a command, so slim9 runs the #! line's rc.
    const r = try run(e, &.{ "--cwd", s.path, "--rc", "/mnt/term/cwd/greet a b; /mnt/term/cwd/strict c" });
    defer r.deinit();
    errdefer std.debug.print("stderr: {s}\n", .{r.err});
    try std.testing.expectEqualStrings("/mnt/term/cwd/greet a b\nstrict c\n", r.out);
    try std.testing.expectEqual(0, r.code);
}

test "lc columnates a directory in the slim tree" {
    const e = try env();
    const r = try run(e, &.{ "--rc", "lc /rc" });
    defer r.deinit();
    errdefer std.debug.print("stderr: {s}\n", .{r.err});
    try std.testing.expectEqualStrings("bin/ lib/\n", r.out);
    try std.testing.expectEqual(0, r.code);
}

test "slim9 CMD ARGS and an unknown command" {
    const e = try env();
    const r = try run(e, &.{ "/bin/slim9", "echo", "a", "b" });
    defer r.deinit();
    try std.testing.expectEqualStrings("a b\n", r.out);
    const list = try run(e, &.{"/bin/slim9"});
    defer list.deinit();
    try std.testing.expectEqual(0, list.code);
    try expectIn(list.out, "\nls\n");
    try expectIn(list.out, "\nramfs\n");
    const no = try run(e, &.{ "/bin/slim9", "nope", "x" });
    defer no.deinit();
    try std.testing.expectEqual(1, no.code);
    try expectIn(no.err, "slim9: no command nope");
}

test "ramfs runs from slim9" {
    const e = try env();
    const r = try run(e, &.{ "--rc", "ramfs -m /n && echo inram >/n/f && ls /n && cat /n/f" });
    defer r.deinit();
    try std.testing.expectEqualStrings("/n/f\ninram\n", r.out);
    try std.testing.expectEqual(0, r.code);
}

test "argv0 is the command's own name" {
    const e = try env();
    // Usage lines print argv0, which ARGBEGIN sets from the command's argv;
    // rc initialises argv0, which mustn't leak into the others.
    for ([_][]const u8{ "ls", "cat", "tee", "sort", "srvfs", "ramfs", "grep", "rc" }) |c| {
        var buf: [64]u8 = undefined;
        try expectSameAsStock(e, &.{ "--rc", try std.fmt.bufPrint(&buf, "{s} -Z </dev/null >[2=1] | sed 1q", .{c}) });
    }
}

test "each command matches its stock binary on the corpus" {
    const e = try env();
    const list = try run(e, &.{"/bin/slim9"});
    defer list.deinit();
    try std.testing.expectEqual(0, list.code);
    var s: Scratch = undefined;
    try s.init();
    defer s.deinit();
    try s.tmp.dir.writeFile(io, .{ .sub_path = "corpus.rc", .data = @embedFile("corpus.rc") });
    var args: std.ArrayList([]const u8) = .empty;
    defer args.deinit(gpa);
    try args.appendSlice(gpa, &.{ "--cwd", s.path, "rc", "/mnt/term/cwd/corpus.rc" });
    var it = std.mem.tokenizeScalar(u8, list.out, '\n');
    while (it.next()) |c| try args.append(gpa, c);
    try expectSameAsStock(e, args.items);
}
