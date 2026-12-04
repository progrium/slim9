# slim9

slim9 is [9front](https://9front.org)'s own commands as one statically linked
multi-call binary, in the spirit of busybox, and a slim root tree around it.
The 44 commands basic operation needs (rc, the file and text tools, `tar` and
`gzip`, and the namespace tools) come to about 800 KB, against about 3.5 MB
as separate binaries, each with its own copy of libc.

The commands are 9front's sources, unmodified, compiled by 9front's own
compilers inside [h9](https://github.com/progrium/hyper9). Generated `-D`
flags rename each command's globals so they can share one link, and slim9
picks the command from the name it runs as. h9's built-in root is a slim9
tree.

```sh
$ h9 --dir zig-out/slim-11952-amd64 --rc 'slim9 | wc -l'
44
$ h9 --dir zig-out/slim-11952-amd64 slim9 echo hello
hello
```

## Images

Each push to main publishes the trees for 386, amd64, and arm64 as one
multi-platform image, `ghcr.io/progrium/slim9`, for platforms `plan9/386`,
`plan9/amd64`, and `plan9/arm64`, tagged with the 9front release (`:11952`),
`:latest`, and `:sha-<commit>`. Each is one layer, the tree as `zig build`
makes it, with Plan 9 owners and permission bits and the commands as hard
links, so [h9reg](https://github.com/progrium/h9reg) can serve it:

```sh
h9 --url ws://reg.example/ghcr.io/progrium/slim9 rc
```

[The publish workflow](.github/workflows/publish.yml) downloads the h9
release in [pins](pins) and checks it against the pinned sha256, pulls each
architecture's stock root from
[mkroot-9front](https://github.com/progrium/mkroot-9front)'s image, and runs
`zig build test` for each architecture before
[cmd/image](cmd/image/main.go) pushes the image.

## Building

slim9 builds inside h9, so it needs an h9 (a
[release](https://github.com/progrium/hyper9/releases), or a hyper9
checkout's `zig build`), a stock 9front root tree for the architecture, and
Zig 0.17 (and Go, for [cmd/image](cmd/image/main.go)):

```sh
zig build -Dh9=path/to/h9 -Droot=path/to/root
zig build test -Dh9=path/to/h9 -Droot=path/to/root
```

`zig build` makes `zig-out/slim-<release>-<arch>`, named for the release in
[pins](pins), which is the name hyper9's `-Dbuiltin-root` looks for. It takes
about 30 seconds on h9's emulator. A stock root for any architecture comes
from mkroot-9front's image:

```sh
go run ./cmd/image pull ghcr.io/progrium/mkroot-9front:11952 arm64 roots/arm64
zig build -Darch=arm64 -Droot=roots/arm64
```

The options:

- `-Droot`: the stock root to build against, with the target's `/$objtype/lib`
  (default `$H9ROOT`).
- `-Dsys-src`: a 9front checkout's `sys/src`, if the root has no `/sys/src`.
- `-Darch`: `arm64`, `amd64`, or `386` (default the host's).
- `-Dlinks`: `hard` (hard links to `slim9`, the default), `stub` (`#!/bin/slim9 -!`
  files, for trees without hard links), or `copy` (nothing built: the same
  commands copied from the root into `slim-copy-*`, to measure slim9 against).
- `-Dh9`: the h9 to build and test with (default `h9`, from `PATH`).

`zig build test` builds the tree and runs [tests/slim9.zig](tests/slim9.zig):
links, stubs, scripts, and every command over the corpus in
[tests/corpus.rc](tests/corpus.rc), compared with the stock root.
`-Dtree=DIR` tests a tree that's already built.

## The tree

```text
<arch>/bin/slim9
<arch>/bin/<cmd>      hard links to slim9, or #!/bin/slim9 -! stubs
rc/lib/rcmain
rc/bin/lc
adm/timezone/local
bin dev env fd mnt/term/cwd n net proc srv tmp rc/bin    mount points
```

slim9 chooses the command:

- by name, the last element of `argv[0]`, for hard links;
- by stub, when `argv[1]` is `-!` and `argv[2]` is a file starting
  `#!/bin/slim9 -!`, from the stub's own name, so stubs nest as interpreters;
- by interpreter, when the name isn't a command and a `#!` script in the
  arguments names one, for `#!/bin/rc` scripts when `/bin/rc` is a hard link;
- as `slim9 CMD ARGS`;
- and `slim9` alone lists its commands.

## The set

[src/slim](src/slim) lists the commands, one per line: a name and its
directory under `/sys/src/cmd` (`.` for a single-file command). To add one,
add a line. The build refuses a command it can't box: one that overrides a
function libc or libbio uses, initialises one of their globals, takes `-!`
as a flag, or is a thread program.

- **Shell and files:** `rc`, `echo`, `cat`, `ls`, `cp`, `mv`, `rm`,
  `mkdir`, `pwd`, `test`, `date`, `sleep`, `touch`, `chmod`, `du`,
  `basename`, `read`, and `walk`.
- **Text:** `wc`, `sort`, `uniq`, `tr`, `sed`, `awk`, `grep`, `cmp`,
  `diff`, `tail`, `tee`, `xargs`, and `mc`.
- **Archives:** `tar`, `gzip`, `gunzip`, and `unzip`.
- **Namespace, processes, and serving:** `bind`, `mount`, `unmount`, `ns`,
  `ps`, `srv`, `srvfs`, `exportfs`, and `ramfs`.

## Design

slim9 began in hyper9 as `9box`. Its design, measurements, and open issues
are in hyper9's
[multicall proposal](https://github.com/progrium/hyper9/blob/main/design/epoch-0/multicall.md),
and the built-in root that embeds it in
[builtin-root](https://github.com/progrium/hyper9/blob/main/design/epoch-0/builtin-root.md).
This repository keeps that history.

## License

MIT, as [LICENSE](LICENSE) says. The commands slim9 builds are 9front's,
under 9front's MIT license.
