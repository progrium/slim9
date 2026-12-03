//! slim9's build (README.md). slim9 is built inside h9, by 9front's own
//! compilers, against a stock 9front root, so the build needs an h9 and a
//! root, and makes no host binaries but its own tools.
//!
//!     zig build          slim9 and a slim root around it, in zig-out/slim-<release>-<arch>
//!     zig build test     the cases in tests/slim9.zig, over that tree and the stock root

const std = @import("std");

pub fn build(b: *std.Build) void {
    const pins = b.root.root_dir.handle.readFileAlloc(b.graph.io, "pins", b.allocator, .limited(1 << 16)) catch "";
    const release = pin(pins, "RELEASE");

    const h9 = b.option([]const u8, "h9", "The h9 to build and test with (default h9, from PATH)") orelse "h9";
    const root = b.option([]const u8, "root", "The stock 9front root tree to build against and compare with (default $H9ROOT)") orelse
        (b.graph.environ_map.get("H9ROOT") orelse "");
    const sys_src = b.option([]const u8, "sys-src", "A 9front checkout's sys/src, for a root that has no /sys/src") orelse "";
    const arch = b.option([]const u8, "arch", "The architecture to build slim9 for: arm64, amd64 or 386 (default the host's)") orelse
        switch (b.graph.host.result.cpu.arch) {
            .x86_64 => "amd64",
            .x86 => "386",
            else => "arm64",
        };
    const links = b.option([]const u8, "links", "How the tree names its commands: hard (hard links to slim9, the default), stub (#!/bin/slim9 -! files), or copy (no slim9: the same commands' binaries copied from the root, in slim-copy-*)") orelse "hard";
    const tree_opt = b.option([]const u8, "tree", "With zig build test: an already built tree to test, instead of building one");

    // The tree, named as hyper9's built-in root looks for it
    // (-Dbuiltin-root=<this repo>/zig-out).
    const copy = std.mem.eql(u8, links, "copy");
    const out = b.option([]const u8, "out", "The directory to make the tree in (default zig-out)") orelse pathFromRoot(b, "zig-out");
    const tree = b.pathJoin(&.{ out, b.fmt("slim{s}-{s}-{s}", .{ if (copy) "-copy" else "", release, arch }) });

    const slim = b.addExecutable(.{
        .name = "slim",
        .root_module = b.createModule(.{ .root_source_file = b.path("tools/slim.zig"), .target = b.graph.host }),
    });
    const run_slim = b.addRunArtifact(slim);
    run_slim.has_side_effects = true;
    run_slim.stdio = .inherit;
    run_slim.setCwd(b.path("."));
    run_slim.addArgs(&.{
        h9,
        if (root.len > 0) root else "-",
        pathFromRoot(b, "src"),
        if (sys_src.len > 0) sys_src else "-",
        arch,
        links,
        pathFromRoot(b, b.fmt(".zig-cache/slim9/{s}", .{arch})),
        tree,
    });
    b.getInstallStep().dependOn(&run_slim.step);

    // The cases, run with the tree and the stock root they compare it to.
    const tests = b.addTest(.{
        .root_module = b.createModule(.{ .root_source_file = b.path("tests/slim9.zig"), .target = b.graph.host }),
    });
    const run_tests = b.addRunArtifact(tests);
    run_tests.has_side_effects = true;
    run_tests.setEnvironmentVariable("SLIM9_H9", h9);
    run_tests.setEnvironmentVariable("SLIM9_ROOT", root);
    run_tests.setEnvironmentVariable("SLIM9_ARCH", arch);
    run_tests.setEnvironmentVariable("SLIM9_TREE", tree_opt orelse tree);
    if (tree_opt == null) run_tests.step.dependOn(&run_slim.step);
    b.step("test", "Test the slim tree against the stock root (builds it first, unless -Dtree)").dependOn(&run_tests.step);
}

/// The value of `name=` in the pins file, up to a space or #.
fn pin(pins: []const u8, comptime name: []const u8) []const u8 {
    var lines = std.mem.splitScalar(u8, pins, '\n');
    while (lines.next()) |line| {
        if (!std.mem.startsWith(u8, line, name ++ "=")) continue;
        var toks = std.mem.tokenizeAny(u8, line[name.len + 1 ..], " \t#");
        return toks.next() orelse "unknown";
    }
    return "unknown";
}

/// `sub`, under the repository's root.
fn pathFromRoot(b: *std.Build, sub: []const u8) []const u8 {
    return b.pathJoin(&.{ b.root.root_dir.path orelse ".", b.root.sub_path, sub });
}
