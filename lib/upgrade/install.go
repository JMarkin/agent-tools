package upgrade

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const dllName = "yara_x_capi.dll"

func install(exe, tool, archive string) (pending bool, err error) {
	if !filepath.IsAbs(exe) || !filepath.IsLocal(tool) || strings.ContainsAny(tool, `/\:`) || tool == "." {
		return false, errors.New("invalid installation path or tool")
	}
	bin := filepath.Dir(exe)
	skill, err := installedSkill(bin, tool)
	if err != nil {
		return false, err
	}
	stage, err := os.MkdirTemp(bin, ".upgrade-*")
	if err != nil {
		return false, err
	}
	// The helper owns pending upgrades. Keep an unrestored backup for manual recovery.
	defer func() {
		if !pending && !errors.Is(err, errRollback) {
			err = errors.Join(err, os.RemoveAll(stage))
		}
	}()
	if err := unpack(archive, stage, tool); err != nil {
		return false, err
	}
	return replaceFiles(stage, exe, skill)
}

func unpack(archive, stage, tool string) error {
	files := releaseFiles(tool, runtime.GOOS)
	var err error
	if runtime.GOOS == "windows" {
		err = files.unzip(archive, stage)
	} else {
		err = files.untar(archive, stage)
	}
	if err != nil {
		return fmt.Errorf("extract release: %w", err)
	}
	if len(files) != 0 {
		return errors.New("incomplete release archive")
	}
	return nil
}

var errRollback = errors.New("upgrade rollback failed")

func installedSkill(bin, tool string) (string, error) {
	if filepath.Base(bin) != "bin" {
		return "", nil
	}
	skill := filepath.Join(filepath.Dir(bin), "share", tool, "skills", tool, "SKILL.md")
	info, err := os.Lstat(skill)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(skill)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || resolved != skill {
		return "", errors.New("unsafe installed skill path")
	}
	return skill, nil
}

type entries map[string]string

func releaseFiles(tool, platform string) entries {
	files := entries{tool + "/share/" + tool + "/skills/" + tool + "/SKILL.md": "SKILL.md"}
	name := tool + "/bin/" + tool
	if platform == "windows" {
		name += ".exe"
		if tool == "jget" {
			files[tool+"/bin/"+dllName] = dllName
		}
	}
	files[name] = "program"
	return files
}

func (files entries) extract(stage, name string, size int64, src io.Reader) error {
	base, ok := files[name]
	if !ok {
		return errors.New("unexpected or duplicate release entry")
	}
	delete(files, name)
	limit := int64(512 << 20)
	mode := os.FileMode(0o644)
	if base == "SKILL.md" {
		limit = 1 << 20
	}
	if base == "program" {
		mode = 0o755
	}
	if size <= 0 || size > limit {
		return errors.New("invalid release entry size")
	}
	out, err := os.OpenFile(filepath.Join(stage, base), os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode) //nolint:gosec // Fixed staging names only.
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(src, size+1))
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	if n != size {
		return errors.New("release entry size mismatch")
	}
	return nil
}

func (files entries) untar(archive, stage string) error {
	f, err := os.Open(archive) //nolint:gosec // Caller verified this archive.
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	stream := &io.LimitedReader{R: gz, N: 516 << 20}
	if err := files.readTar(tar.NewReader(stream), stage); err != nil {
		return err
	}
	// Read through tar padding to check the gzip trailer.
	if _, err := io.Copy(io.Discard, stream); err != nil {
		return err
	}
	if stream.N == 0 {
		return errors.New("release exceeds size limit")
	}
	return nil
}

func (files entries) readTar(tr *tar.Reader, stage string) error {
	for range 32 {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeDir && h.Size == 0 {
			continue
		}
		if h.Typeflag != tar.TypeReg {
			return errors.New("non-regular release entry")
		}
		if err := files.extract(stage, h.Name, h.Size, tr); err != nil {
			return err
		}
	}
	return errors.New("too many release entries")
}

func (files entries) unzip(archive, stage string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	if len(z.File) > 32 {
		return errors.New("too many release entries")
	}
	for _, f := range z.File {
		if f.Mode().IsDir() && f.UncompressedSize64 == 0 {
			continue
		}
		if !f.Mode().IsRegular() {
			return errors.New("non-regular release entry")
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		err = files.extract(stage, f.Name, f.FileInfo().Size(), src)
		if err := errors.Join(err, src.Close()); err != nil {
			return err
		}
	}
	return nil
}
