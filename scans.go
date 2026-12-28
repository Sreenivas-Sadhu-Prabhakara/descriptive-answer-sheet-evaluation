package main

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg" // registers the decoders image.DecodeConfig needs
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/descriptive-answer-sheet-evaluation/internal/marking"
)

const (
	maxPageBytes   = 20 << 20  // one scanned page
	maxUploadBytes = 400 << 20 // one request of pages
	maxPages       = 500
)

// receivePages streams a multipart upload: the form fields, then the page
// images in the order the browser sent them. Each image is checked to be a
// real JPEG or PNG and its pixel size read, then written to its own file
// beside the data file. Nothing is added to the register here.
func (s *Server) receivePages(w http.ResponseWriter, r *http.Request, bookletID string, already int) (map[string]string, []marking.Page, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, nil, fmt.Errorf("send the pages as a file upload: %w", err)
	}
	fields := map[string]string{}
	pages := []marking.Page{}
	fail := func(err error) (map[string]string, []marking.Page, error) {
		s.discard(bookletID, pages)
		return nil, nil, err
	}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(fmt.Errorf("the upload was cut off or too large (at most %d MiB at once): %w", maxUploadBytes>>20, err))
		}
		if part.FileName() == "" {
			v, _ := io.ReadAll(io.LimitReader(part, 200))
			fields[part.FormName()] = strings.TrimSpace(string(v))
			continue
		}
		if part.FormName() != "page" {
			continue
		}
		if already+len(pages) >= maxPages {
			return fail(fmt.Errorf("a booklet is limited to %d pages", maxPages))
		}
		raw, err := io.ReadAll(io.LimitReader(part, maxPageBytes+1))
		if err != nil {
			return fail(fmt.Errorf("could not read page %d: %w", len(pages)+1, err))
		}
		n := len(pages) + 1
		if len(raw) > maxPageBytes {
			return fail(fmt.Errorf("page %d is larger than %d MiB: scan at a lower resolution", n, maxPageBytes>>20))
		}
		ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png"}[http.DetectContentType(raw)]
		if ext == "" {
			return fail(fmt.Errorf("page %d is not a JPEG or PNG image (PDF scans must be saved as one image per page first)", n))
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 {
			return fail(fmt.Errorf("page %d could not be read as an image: it may be damaged", n))
		}
		rel := filepath.ToSlash(filepath.Join(bookletID, fmt.Sprintf("%03d%s", already+n, ext)))
		if err := s.writeScan(rel, raw); err != nil {
			return fail(err)
		}
		pages = append(pages, marking.Page{File: rel, Width: cfg.Width, Height: cfg.Height})
	}
	if len(pages) == 0 {
		return nil, nil, fmt.Errorf("no page images were sent")
	}
	return fields, pages, nil
}

// writeScan writes one image atomically, readable by the owner only.
func (s *Server) writeScan(rel string, raw []byte) error {
	path := filepath.Join(s.store.ScansDir(), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("could not create the scans folder: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".page-*")
	if err != nil {
		return fmt.Errorf("could not write a page image: %w", err)
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write a page image: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// discard removes images written for an upload the register refused.
func (s *Server) discard(_ string, pages []marking.Page) {
	for _, p := range pages {
		os.Remove(filepath.Join(s.store.ScansDir(), filepath.FromSlash(p.File)))
	}
}

// scanPath finds the file of one booklet page, only through the register.
func (s *Server) scanPath(bookletID string, page int) (string, bool) {
	var rel string
	s.store.Read(func(reg *marking.Register) {
		if b, ok := reg.Booklet(bookletID); ok && page >= 1 && page <= len(b.Pages) {
			rel = b.Pages[page-1].File
		}
	})
	if rel == "" || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", false
	}
	return filepath.Join(s.store.ScansDir(), filepath.FromSlash(rel)), true
}

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	page, err := strconv.Atoi(r.PathValue("page"))
	path, ok := s.scanPath(r.PathValue("booklet"), page)
	if err != nil || !ok {
		http.Error(w, "no such page", http.StatusNotFound)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "the image file for this page is missing from the scans folder", http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, "the image file could not be read", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(path)))
	http.ServeContent(w, r, "", info.ModTime(), f)
}
