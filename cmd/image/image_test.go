package main

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/v1/layout"
)

// tree makes a small slim tree: slim9, two hard links to it, a stub, and
// a read-only directory.
func tree(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "slim-11952-amd64")
	bin := filepath.Join(dir, "amd64", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "slim9"), []byte("box"), 0o775); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"ls", "rc"} {
		if err := os.Link(filepath.Join(bin, "slim9"), filepath.Join(bin, c)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "cat"), []byte("#!/bin/slim9 -!\n"), 0o775); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(bin, "cat"), 0o775); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "rc", "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rc", "lib", "rcmain"), []byte("# rcmain\n"), 0o664); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "rc", "lib"), 0o555); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTarRoundTrip(t *testing.T) {
	src := tree(t)
	var buf bytes.Buffer
	n, err := writeTar(src, &buf, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if n != 9 {
		t.Errorf("%d entries, want 9", n)
	}
	dst := filepath.Join(t.TempDir(), "out")
	if _, err := untar(&buf, dst); err != nil {
		t.Fatal(err)
	}
	box, err := os.Stat(filepath.Join(dst, "amd64/bin/slim9"))
	if err != nil {
		t.Fatal(err)
	}
	if n := box.Sys().(*syscall.Stat_t).Nlink; n != 3 {
		t.Errorf("slim9 has %d links, want 3", n)
	}
	ls, err := os.Stat(filepath.Join(dst, "amd64/bin/ls"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(box, ls) {
		t.Error("ls isn't a hard link to slim9")
	}
	if got, _ := os.ReadFile(filepath.Join(dst, "amd64/bin/cat")); string(got) != "#!/bin/slim9 -!\n" {
		t.Errorf("cat is %q", got)
	}
	if st, _ := os.Stat(filepath.Join(dst, "amd64/bin/cat")); st.Mode().Perm() != 0o775 {
		t.Errorf("cat's mode is %v", st.Mode().Perm())
	}
	if st, _ := os.Stat(filepath.Join(dst, "rc/lib")); st.Mode().Perm() != 0o555 {
		t.Errorf("rc/lib's mode is %v", st.Mode().Perm())
	}
	os.Chmod(filepath.Join(dst, "rc/lib"), 0o755)
	os.Chmod(filepath.Join(src, "rc/lib"), 0o755)
}

func TestPushOCI(t *testing.T) {
	src := tree(t)
	defer os.Chmod(filepath.Join(src, "rc/lib"), 0o755)
	oci := filepath.Join(t.TempDir(), "oci")
	if err := push([]string{src}, nil, oci); err != nil {
		t.Fatal(err)
	}
	p, err := layout.FromPath(oci)
	if err != nil {
		t.Fatal(err)
	}
	outer, err := p.ImageIndex()
	if err != nil {
		t.Fatal(err)
	}
	om, err := outer.IndexManifest()
	if err != nil {
		t.Fatal(err)
	}
	idx, err := outer.ImageIndex(om.Manifests[0].Digest)
	if err != nil {
		t.Fatal(err)
	}
	m, err := idx.IndexManifest()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Manifests) != 1 || m.Manifests[0].Platform == nil || m.Manifests[0].Platform.OS != "plan9" || m.Manifests[0].Platform.Architecture != "amd64" {
		t.Fatalf("manifests: %+v", m.Manifests)
	}
	img, err := idx.Image(m.Manifests[0].Digest)
	if err != nil {
		t.Fatal(err)
	}
	cf, err := img.ConfigFile()
	if err != nil {
		t.Fatal(err)
	}
	if cf.OS != "plan9" || cf.Architecture != "amd64" || cf.Config.Labels["org.opencontainers.image.version"] != "11952" {
		t.Errorf("config: %+v", cf)
	}
}

func TestTreeName(t *testing.T) {
	if r, a, err := treeName("slim-11952-arm64"); err != nil || r != "11952" || a != "arm64" {
		t.Errorf("slim-11952-arm64: %s %s %v", r, a, err)
	}
	for _, bad := range []string{"slim-copy-11952-amd64", "slim-11952-mips", "root"} {
		if _, _, err := treeName(bad); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}
