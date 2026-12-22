package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func unpack(file, dest string, r release) error {
	ext := ".tar.gz"
	binary := "frpc-go"
	if strings.HasSuffix(r.name, ".zip") {
		ext = ".zip"
		binary += ".exe"
	}
	prefix := strings.TrimSuffix(r.name, ext) + "/"
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer root.Close()
	remaining := int64(384 << 20)
	count := 0
	hasJS := false
	// 仅写出发布脚本生成的程序、版本及前端资源，不解压到运行目录。
	save := func(name string, src io.Reader) error {
		count++
		rel, ok := strings.CutPrefix(name, prefix)
		if !ok || !fs.ValidPath(rel) || strings.ContainsAny(rel, `\:`) || count > 4096 {
			return errors.New("更新包文件路径或数量异常")
		}
		mode := fs.FileMode(0644)
		switch {
		case rel == binary:
			mode = 0755
		case rel == "VERSION":
		case strings.HasPrefix(rel, "frontend/dist/"):
			if err := root.MkdirAll(filepath.Dir(rel), 0755); err != nil {
				return err
			}
		case rel == "LICENSE", rel == "README.md", rel == "README.en.md", rel == "CHANGELOG.md":
			return nil
		default:
			return fmt.Errorf("更新包包含意外文件 %q", rel)
		}
		out, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, io.LimitReader(src, remaining+1))
		closeErr := out.Close()
		if err != nil {
			return err
		}
		remaining -= n
		if remaining < 0 {
			return errors.New("解压后超过大小限制")
		}
		if n > 0 && strings.HasPrefix(rel, "frontend/dist/assets/") && strings.HasSuffix(rel, ".js") {
			hasJS = true
		}
		return closeErr
	}
	if ext == ".zip" {
		err = readZip(file, save)
	} else {
		err = readTar(file, save)
	}
	if err != nil {
		return err
	}
	if !hasJS {
		return errors.New("更新包缺少网页脚本")
	}
	for _, name := range []string{binary, "frontend/dist/index.html", "VERSION"} {
		info, err := root.Stat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || (name == "VERSION" && info.Size() > 128) {
			return fmt.Errorf("更新包文件无效: %s", name)
		}
	}
	version, err := root.ReadFile("VERSION")
	if err != nil || strings.TrimSpace(string(version)) != r.version {
		return errors.New("更新包版本与 GitHub 标签不符")
	}
	return nil
}

func readZip(file string, save func(string, io.Reader) error) error {
	archive, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer archive.Close()
	for _, entry := range archive.File {
		if !entry.Mode().IsRegular() {
			return errors.New("更新包只允许普通文件")
		}
		src, err := entry.Open()
		if err != nil {
			return err
		}
		err = save(entry.Name, src)
		src.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func readTar(file string, save func(string, io.Reader) error) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg {
			return errors.New("更新包只允许普通文件")
		}
		if err := save(header.Name, reader); err != nil {
			return err
		}
	}
}
