package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestUnpack(t *testing.T) {
	for _, platform := range []string{"windows", "linux"} {
		r := release{version: "1.0.0", name: packageName("1.0.0", platform, "amd64")}
		prefix := strings.TrimSuffix(strings.TrimSuffix(r.name, ".zip"), ".tar.gz") + "/"
		files := map[string]string{"VERSION": "1.0.0\n", "frontend/dist/index.html": "web", "frontend/dist/assets/app.js": "script", "LICENSE": "license"}
		archive := filepath.Join(t.TempDir(), r.name)
		f, err := os.Create(archive)
		check(t, err)
		if platform == "windows" {
			files["frpc-go.exe"] = "bin"
			z := zip.NewWriter(f)
			for name, body := range files {
				entry, err := z.Create(prefix + name)
				check(t, err)
				_, err = entry.Write([]byte(body))
				check(t, err)
			}
			check(t, z.Close())
		} else {
			files["frpc-go"] = "bin"
			gz := gzip.NewWriter(f)
			tw := tar.NewWriter(gz)
			for name, body := range files {
				check(t, tw.WriteHeader(&tar.Header{Name: prefix + name, Mode: 0644, Size: int64(len(body))}))
				_, err = tw.Write([]byte(body))
				check(t, err)
			}
			check(t, tw.Close())
			check(t, gz.Close())
		}
		check(t, f.Close())
		check(t, unpack(archive, t.TempDir(), r))
		r.version = "2.0.0"
		if unpack(archive, t.TempDir(), r) == nil {
			t.Fatal("accepted mismatched VERSION")
		}
	}
}

func TestRejectUnexpectedFiles(t *testing.T) {
	for _, name := range []string{"../escape", "frontend/dist/../../data/evil", "data/file", `frontend/dist/..\evil`} {
		file := filepath.Join(t.TempDir(), "example.zip")
		f, err := os.Create(file)
		check(t, err)
		z := zip.NewWriter(f)
		_, err = z.Create("example/" + name)
		check(t, err)
		check(t, z.Close())
		check(t, f.Close())
		err = unpack(file, t.TempDir(), release{name: "example.zip"})
		if err == nil || !strings.Contains(err.Error(), "更新包文件路径") && !strings.Contains(err.Error(), "意外文件") && !strings.Contains(err.Error(), "insecure file path") {
			t.Fatalf("path %q: %v", name, err)
		}
	}
}

func TestSwapAndRollback(t *testing.T) {
	for _, complete := range []bool{false, true} {
		dir, stage, backup := t.TempDir(), t.TempDir(), t.TempDir()
		paths := []string{binaryName(), "frontend/dist/index.html", "VERSION"}
		for _, name := range paths {
			check(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0755))
			check(t, os.WriteFile(filepath.Join(dir, name), []byte("old"), 0644))
			if name == "VERSION" && !complete {
				continue
			}
			check(t, os.MkdirAll(filepath.Dir(filepath.Join(stage, name)), 0755))
			check(t, os.WriteFile(filepath.Join(stage, name), []byte("new"), 0644))
		}
		verify := func(folder, want string) {
			t.Helper()
			for _, name := range paths {
				b, err := os.ReadFile(filepath.Join(folder, name))
				check(t, err)
				if string(b) != want {
					t.Fatal(name, string(b))
				}
			}
		}
		undo, err := swap(dir, stage, backup)
		if complete {
			check(t, err)
			verify(dir, "new")
			verify(backup, "old")
			check(t, undo())
		} else if err == nil {
			t.Fatal("expected replacement failure")
		}
		verify(dir, "old")
	}
}
