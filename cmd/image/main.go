// Command image moves slim9's trees in and out of container images, for
// the publish workflow (.github/workflows/publish.yml):
//
//	go run ./cmd/image pull REF ARCH DIR
//	go run ./cmd/image push [--push REF]... [--oci DIR] TREE...
//
// pull unpacks the plan9/ARCH image of REF, such as
// ghcr.io/progrium/mkroot-9front:11952, into DIR: the stock root that
// zig build builds slim9 against.
//
// push makes one multi-platform image of the trees zig build made, each a
// directory named slim-RELEASE-ARCH, as one layer for platform plan9/ARCH,
// and pushes it to each REF (or, with --oci, writes it as an OCI layout).
// As in mkroot-9front's images, owners are Plan 9 names with zero ids and
// modes are Plan 9 permission bits, and the commands' hard links stay
// hard links, so h9reg serves slim9's bytes once.
package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
)

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(s string) error { *l = append(*l, s); return nil }

const usage = "usage: image pull REF ARCH DIR\n       image push [--push REF]... [--oci DIR] TREE..."

func main() {
	log.SetFlags(0)
	log.SetPrefix("image: ")
	if len(os.Args) < 2 {
		log.Fatal(usage)
	}
	switch os.Args[1] {
	case "pull":
		if len(os.Args) != 5 {
			log.Fatal(usage)
		}
		if err := pull(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			log.Fatal(err)
		}
	case "push":
		fl := flag.NewFlagSet("push", flag.ExitOnError)
		var refs listFlag
		fl.Var(&refs, "push", "reference to push the image to; repeatable")
		oci := fl.String("oci", "", "directory to write the image to as an OCI layout")
		fl.Parse(os.Args[2:])
		if fl.NArg() == 0 {
			log.Fatal(usage)
		}
		if err := push(fl.Args(), refs, *oci); err != nil {
			log.Fatal(err)
		}
	default:
		log.Fatal(usage)
	}
}

// pull unpacks the plan9/arch image of ref into dir.
func pull(ref, arch, dir string) error {
	r, err := name.ParseReference(ref)
	if err != nil {
		return err
	}
	img, err := remote.Image(r, remote.WithPlatform(v1.Platform{OS: "plan9", Architecture: arch}), remote.WithAuthFromKeychain(authn.DefaultKeychain))
	if err != nil {
		return fmt.Errorf("%s: %w", ref, err)
	}
	// The layers in order, each over the last. mkroot-9front's images are
	// one layer, so whiteouts aren't handled. (mutate.Extract would, but
	// it ends its tar before reporting a failed download, so a failure
	// reads as an empty image.)
	layers, err := img.Layers()
	if err != nil {
		return err
	}
	n := 0
	for _, l := range layers {
		rc, err := l.Uncompressed()
		if err != nil {
			return err
		}
		k, err := untar(rc, dir)
		rc.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", ref, err)
		}
		n += k
	}
	if n == 0 {
		return fmt.Errorf("%s (plan9/%s): no files", ref, arch)
	}
	log.Printf("%s (plan9/%s): %d entries into %s", ref, arch, n, dir)
	return nil
}

// untar writes a flattened image's tar into dir. Directories get their
// modes last, since a Plan 9 tree has directories its owner can't write.
func untar(r io.Reader, dir string) (int, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	type dirMode struct {
		path string
		mode fs.FileMode
	}
	var dirs []dirMode
	tr := tar.NewReader(r)
	n := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return n, err
		}
		clean := filepath.Clean("/" + hdr.Name)
		if clean == "/" {
			continue
		}
		p := filepath.Join(dir, clean)
		mode := fs.FileMode(hdr.Mode) & fs.ModePerm
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return n, err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				return n, err
			}
			dirs = append(dirs, dirMode{p, mode})
		case tar.TypeReg:
			f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o200)
			if err != nil {
				return n, err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return n, fmt.Errorf("%s: %w", hdr.Name, err)
			}
			if err := f.Close(); err != nil {
				return n, err
			}
			if err := os.Chmod(p, mode); err != nil {
				return n, err
			}
		case tar.TypeSymlink:
			os.Remove(p)
			if err := os.Symlink(hdr.Linkname, p); err != nil {
				return n, err
			}
		case tar.TypeLink:
			os.Remove(p)
			if err := os.Link(filepath.Join(dir, filepath.Clean("/"+hdr.Linkname)), p); err != nil {
				return n, err
			}
		default:
			continue
		}
		os.Chtimes(p, hdr.ModTime, hdr.ModTime)
		n++
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chmod(dirs[i].path, dirs[i].mode); err != nil {
			return n, err
		}
	}
	return n, nil
}

// push makes one image of trees, a platform each, and pushes or writes it.
func push(trees []string, refs []string, oci string) error {
	created := time.Now().UTC().Truncate(time.Second)
	if s := os.Getenv("SOURCE_DATE_EPOCH"); s != "" {
		t, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return fmt.Errorf("SOURCE_DATE_EPOCH: %w", err)
		}
		created = time.Unix(t, 0).UTC()
	}
	idx := v1.ImageIndex(empty.Index)
	release := ""
	for _, tree := range trees {
		rel, arch, err := treeName(filepath.Base(filepath.Clean(tree)))
		if err != nil {
			return err
		}
		if release != "" && rel != release {
			return fmt.Errorf("%s is release %s, and the others %s", tree, rel, release)
		}
		release = rel
		img, err := image(tree, rel, arch, created)
		if err != nil {
			return fmt.Errorf("%s: %w", tree, err)
		}
		idx = mutate.AppendManifests(idx, mutate.IndexAddendum{
			Add:        img,
			Descriptor: v1.Descriptor{Platform: &v1.Platform{OS: "plan9", Architecture: arch}},
		})
	}
	d, err := idx.Digest()
	if err != nil {
		return err
	}
	log.Printf("slim9 for 9front %s: %s", release, d)
	if oci != "" {
		p, err := layout.Write(oci, empty.Index)
		if err != nil {
			return err
		}
		if err := p.AppendIndex(idx); err != nil {
			return err
		}
		log.Printf("wrote %s", oci)
	}
	for _, ref := range refs {
		tag, err := name.ParseReference(ref)
		if err != nil {
			return err
		}
		if err := remote.WriteIndex(tag, idx, remote.WithAuthFromKeychain(authn.DefaultKeychain)); err != nil {
			return fmt.Errorf("push %s: %w", ref, err)
		}
		log.Printf("pushed %s", ref)
	}
	return nil
}

// treeName splits slim-RELEASE-ARCH.
func treeName(base string) (release, arch string, err error) {
	f := strings.Split(base, "-")
	if len(f) != 3 || f[0] != "slim" {
		return "", "", fmt.Errorf("%s: not a tree zig build makes (slim-RELEASE-ARCH)", base)
	}
	switch f[2] {
	case "386", "amd64", "arm64":
	default:
		return "", "", fmt.Errorf("%s: unknown architecture %s", base, f[2])
	}
	return f[1], f[2], nil
}

// image makes the one-layer image of tree for plan9/arch.
func image(tree, release, arch string, created time.Time) (v1.Image, error) {
	tmp, err := os.CreateTemp("", "slim9-*.tar")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	n, err := writeTar(tree, tmp, created)
	if err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	log.Printf("%s: %d entries", tree, n)
	// The layer is read into memory, as the temporary file goes: a tree
	// is about a megabyte.
	data, err := os.ReadFile(tmp.Name())
	if err != nil {
		return nil, err
	}
	layer, err := tarball.LayerFromOpener(func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil })
	if err != nil {
		return nil, err
	}
	img, err := mutate.AppendLayers(empty.Image, layer)
	if err != nil {
		return nil, err
	}
	return mutate.ConfigFile(img, &v1.ConfigFile{
		OS:           "plan9",
		Architecture: arch,
		Created:      v1.Time{Time: created},
		Config: v1.Config{
			Cmd: []string{"/bin/rc"},
			Labels: map[string]string{
				"org.opencontainers.image.source":  "https://github.com/progrium/slim9",
				"org.opencontainers.image.version": release,
				"org.opencontainers.image.title":   "slim9 for 9front " + release,
			},
		},
	})
}

// writeTar writes tree as a tar, in lexical order, with every entry owned
// by sys and dated created. A file with the same inode as an earlier one
// is a hard link to it.
func writeTar(tree string, w io.Writer, created time.Time) (int, error) {
	bw := bufio.NewWriterSize(w, 1<<20)
	tw := tar.NewWriter(bw)
	type ino struct{ dev, ino uint64 }
	seen := map[ino]string{}
	n := 0
	err := filepath.WalkDir(tree, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(tree, p)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		fi, err := de.Info()
		if err != nil {
			return err
		}
		hdr := &tar.Header{
			Name:    rel,
			Mode:    int64(fi.Mode().Perm()),
			Uname:   "sys",
			Gname:   "sys",
			ModTime: created,
			Format:  tar.FormatPAX,
		}
		var src *os.File
		switch {
		case fi.IsDir():
			hdr.Typeflag = tar.TypeDir
			hdr.Name += "/"
		case fi.Mode().IsRegular():
			if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink > 1 {
				k := ino{uint64(st.Dev), uint64(st.Ino)}
				if first, ok := seen[k]; ok {
					hdr.Typeflag = tar.TypeLink
					hdr.Linkname = first
					break
				}
				seen[k] = rel
			}
			hdr.Typeflag = tar.TypeReg
			hdr.Size = fi.Size()
			if src, err = os.Open(p); err != nil {
				return err
			}
			defer src.Close()
		default:
			return fmt.Errorf("%s: not a file or directory", p)
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if src != nil {
			if _, err := io.Copy(tw, src); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
		}
		n++
		return nil
	})
	if err != nil {
		return n, err
	}
	if err := tw.Close(); err != nil {
		return n, err
	}
	return n, bw.Flush()
}
