# Guidance for coding agents

- Read [README.md](README.md) first: what slim9 is, how it builds, and the set.
- slim9 builds inside h9 from [hyper9](https://github.com/progrium/hyper9) (the publish workflow uses the release in `pins`), so `zig build` and `zig build test` need `-Dh9` and `-Droot` (or `h9` on `PATH` and `$H9ROOT`). Use the Zig version in build.zig.zon.
- `src/` is Plan 9 code: the dispatcher (`slim9.c`), the mkfile, and rc scripts that run inside h9. Keep it in 9front's style, and keep 9front's own sources unmodified: a command that needs a change to box doesn't go in the set.
- `tools/slim.zig` drives the build on the host and assembles the tree. The tree's name, `slim-<release>-<arch>`, is what hyper9's built-in root looks for, so keep it.
- Add a case to `tests/slim9.zig`, or a line to `tests/corpus.rc`, for a change in behaviour, and run `zig build test`.
- Use the Oxford comma in prose.
