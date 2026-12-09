package glasses

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// VITURE's library, downloaded the first time glasses are used: a zip of VITURE's files exactly
// as their SDK has them (with their licence), one per kind of computer. A release of this repo
// holds them; clownsec.com mirrors it.
var Sources = []string{
	"https://github.com/brainphreak/clownsec-bigtop/releases/download/viture-v1/",
	"https://clownsec.com/bigtop/viture-v1/",
}

type pkg struct {
	File   string
	Size   int64
	SHA256 string
	Lib    string // the library to load, inside the zip
}

// VITURE XR Glasses SDK 2.4.3. (The SDK is also made for Windows and Linux: those packages come
// once they're tested with glasses.)
var pkgs = map[string]pkg{
	"darwin-arm64": {File: "viture-glasses-sdk-2.4.3-darwin-arm64.zip", Size: 10626544,
		SHA256: "b2c12227b328c4f931bcb9e7d58d2c55036b4927601c03f530809592a5c37f42", Lib: "libglasses.dylib"},
}

func pkgFor() *pkg {
	if p, ok := pkgs[platform()]; ok {
		return &p
	}
	return nil
}

func (m *Manager) installed() bool {
	p := pkgFor()
	return p != nil && exists(filepath.Join(m.Dir, platform(), p.Lib))
}

func (m *Manager) install() error {
	p := pkgFor()
	if p == nil {
		return errors.New("no VITURE library for " + platform())
	}
	if err := os.MkdirAll(m.Dir, 0o755); err != nil {
		return err
	}
	zp := filepath.Join(m.Dir, p.File)
	cl := &http.Client{Timeout: 10 * time.Minute}
	var err error
	for _, src := range Sources {
		if err = fetch(cl, src+p.File, zp, p); err == nil {
			break
		}
		log.Printf("glasses: %s%s: %v", src, p.File, err)
	}
	if err != nil {
		return fmt.Errorf("downloading VITURE's library: %w", err)
	}
	dir := filepath.Join(m.Dir, platform())
	os.RemoveAll(dir)
	if err := unzip(zp, dir); err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("unpacking VITURE's library: %w", err)
	}
	os.Remove(zp)
	log.Printf("glasses: VITURE's library installed (%s)", p.File)
	return nil
}

func fetch(cl *http.Client, url, to string, p *pkg) error {
	resp, err := cl.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	tmp := to + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, p.Size+1))
	f.Close()
	if err == nil && (n != p.Size || hex.EncodeToString(h.Sum(nil)) != p.SHA256) {
		err = errors.New("the download doesn't match its checksum")
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, to)
}

func unzip(zipPath, dir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range zr.File {
		name := filepath.Base(f.Name) // (flat: no folders, nothing outside dir)
		if f.FileInfo().IsDir() || name == "." || strings.HasPrefix(name, "..") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		rc.Close()
		out.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
