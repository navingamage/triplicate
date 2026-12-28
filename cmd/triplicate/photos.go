package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/navingamage/triplicate/internal/pdf"
)

// photo is one picture of one page, opened only when its turn comes.
type photo struct {
	name string
	open func() (image.Image, error)
}

var pictures = []string{".jpg", ".jpeg", ".png", ".heic", ".heif", ".pdf"}

// gather finds the pictures in what was asked for: files, folders, scanned
// PDFs, and patterns such as *.jpg that Windows leaves for the program to fill
// in.
func gather(args []string) ([]photo, error) {
	var names []string
	for _, a := range args {
		if st, err := os.Stat(a); err == nil && st.IsDir() {
			list, err := os.ReadDir(a)
			if err != nil {
				return nil, err
			}
			found := false
			for _, e := range list {
				if !strings.HasPrefix(e.Name(), ".") && slices.Contains(pictures, strings.ToLower(filepath.Ext(e.Name()))) {
					names = append(names, filepath.Join(a, e.Name()))
					found = true
				}
			}
			if !found {
				return nil, fmt.Errorf("there are no pictures in %s", a)
			}
		} else if err != nil && strings.ContainsAny(a, "*?[") {
			list, err := filepath.Glob(a)
			if err != nil || len(list) == 0 {
				return nil, fmt.Errorf("nothing matches %s", a)
			}
			names = append(names, list...)
		} else {
			names = append(names, a)
		}
	}
	var out []photo
	for _, name := range names {
		base := filepath.Base(name)
		if strings.ToLower(filepath.Ext(name)) != ".pdf" {
			out = append(out, photo{base, func() (image.Image, error) { return decode(name) }})
			continue
		}
		pages, err := scanned(name)
		if err != nil {
			out = append(out, photo{base, func() (image.Image, error) { return nil, err }})
			continue
		}
		for i, p := range pages {
			out = append(out, photo{fmt.Sprintf("%s picture %d", base, i+1), p.Decode})
		}
	}
	return out, nil
}

func scanned(name string) ([]pdf.Picture, error) {
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return pdf.Pictures(b)
}

func decode(name string) (image.Image, error) {
	if ext := strings.ToLower(filepath.Ext(name)); ext == ".heic" || ext == ".heif" {
		return heic(name)
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("this is not a JPEG or PNG picture: %w", err)
	}
	return img, nil
}

// heic converts an iPhone's own format with the tool every Mac has, or one
// that Linux and Windows may have.
func heic(name string) (image.Image, error) {
	dir, err := os.MkdirTemp("", "triplicate-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	full, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	to := filepath.Join(dir, "photo.jpg")
	for _, c := range [][]string{{"sips", "-s", "format", "jpeg", full, "--out", to}, {"heif-convert", full, to}, {"magick", full, to}} {
		tool, err := exec.LookPath(c[0])
		if err != nil {
			continue
		}
		if msg, err := exec.Command(tool, c[1:]...).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("converting from HEIC: %s", bytes.TrimSpace(msg))
		}
		return decode(to)
	}
	return nil, errors.New("HEIC pictures need a Mac, heif-convert or ImageMagick: set the phone to Settings, Camera, Formats, Most Compatible, or convert it to JPEG")
}
