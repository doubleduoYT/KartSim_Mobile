// Package webfs serves the locally built client from a directory, from a
// prefix inside a zip archive (the app's own APK), or from several such
// sources layered in order. Zip entries stored without compression are read
// in place through their byte range, so a multi-gigabyte APK payload is never
// extracted or copied on the device.
package webfs

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// MaxInflated caps compressed entries, which must be inflated into memory to
// be seekable. Large payloads should be stored uncompressed.
const MaxInflated = 64 << 20

// Layered returns an fs.FS that answers from the first source holding a name.
func Layered(sources ...fs.FS) fs.FS { return layered(sources) }

type layered []fs.FS

func (l layered) Open(name string) (fs.File, error) {
	var firstErr error
	for _, src := range l {
		f, err := src.Open(name)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, fs.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// Zip is a read-only fs.FS over the entries under one prefix of a zip file.
type Zip struct {
	file    *os.File
	entries map[string]*zip.File
	dirs    map[string]bool
}

// OpenZip opens archive and exposes the entries under prefix (e.g.
// "assets/client/") as the root of the returned file system.
func OpenZip(archive, prefix string) (*Zip, error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	zr, err := zip.NewReader(f, info.Size())
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("webfs: %s: %w", archive, err)
	}
	z := &Zip{file: f, entries: map[string]*zip.File{}, dirs: map[string]bool{".": true}}
	prefix = strings.TrimSuffix(prefix, "/")
	for _, e := range zr.File {
		name := e.Name
		if prefix != "" {
			if !strings.HasPrefix(name, prefix+"/") {
				continue
			}
			name = name[len(prefix)+1:]
		}
		if strings.HasSuffix(name, "/") || !fs.ValidPath(name) {
			continue
		}
		z.entries[name] = e
		for d := path.Dir(name); d != "."; d = path.Dir(d) {
			z.dirs[d] = true
		}
	}
	if len(z.entries) == 0 {
		f.Close()
		return nil, fmt.Errorf("webfs: %s has no entries under %q", archive, prefix)
	}
	return z, nil
}

// Len reports the number of files exposed.
func (z *Zip) Len() int { return len(z.entries) }

// Close releases the archive.
func (z *Zip) Close() error { return z.file.Close() }

// Open implements fs.FS.
func (z *Zip) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if e, ok := z.entries[name]; ok {
		r, err := z.reader(e)
		if err != nil {
			return nil, &fs.PathError{Op: "open", Path: name, Err: err}
		}
		return &file{ReadSeeker: r, info: info{name: path.Base(name), size: int64(e.UncompressedSize64), mod: e.Modified}}, nil
	}
	if z.dirs[name] {
		return &dir{info: info{name: path.Base(name), dir: true}, entries: z.list(name)}, nil
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

func (z *Zip) list(dirName string) []fs.DirEntry {
	var out []fs.DirEntry
	child := func(n string) bool { return n != "." && path.Dir(n) == dirName }
	for n := range z.dirs {
		if child(n) {
			out = append(out, fs.FileInfoToDirEntry(info{name: path.Base(n), dir: true}))
		}
	}
	for n, e := range z.entries {
		if child(n) {
			out = append(out, fs.FileInfoToDirEntry(info{name: path.Base(n), size: int64(e.UncompressedSize64), mod: e.Modified}))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

func (z *Zip) reader(e *zip.File) (io.ReadSeeker, error) {
	if e.Method == zip.Store {
		off, err := e.DataOffset()
		if err != nil {
			return nil, err
		}
		if e.CompressedSize64 != e.UncompressedSize64 {
			return nil, errors.New("stored entry size mismatch")
		}
		return io.NewSectionReader(z.file, off, int64(e.UncompressedSize64)), nil
	}
	if e.UncompressedSize64 > MaxInflated {
		return nil, fmt.Errorf("compressed entry larger than %d bytes; store it uncompressed", MaxInflated)
	}
	rc, err := e.Open() // verifies the CRC at EOF
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, MaxInflated+1))
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data), nil
}

type info struct {
	name string
	size int64
	mod  time.Time
	dir  bool
}

func (i info) Name() string       { return i.name }
func (i info) Size() int64        { return i.size }
func (i info) ModTime() time.Time { return i.mod }
func (i info) IsDir() bool        { return i.dir }
func (i info) Sys() any           { return nil }
func (i info) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0o555
	}
	return 0o444
}

type file struct {
	io.ReadSeeker
	info info
}

func (f *file) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *file) Close() error               { return nil }

type dir struct {
	info    info
	entries []fs.DirEntry
}

func (d *dir) Stat() (fs.FileInfo, error) { return d.info, nil }
func (d *dir) Read([]byte) (int, error)   { return 0, errors.New("is a directory") }
func (d *dir) Close() error               { return nil }
func (d *dir) ReadDir(n int) ([]fs.DirEntry, error) {
	if n <= 0 {
		out := d.entries
		d.entries = nil
		return out, nil
	}
	if len(d.entries) == 0 {
		return nil, io.EOF
	}
	n = min(n, len(d.entries))
	out := d.entries[:n]
	d.entries = d.entries[n:]
	return out, nil
}
func (d *dir) Seek(int64, int) (int64, error) { return 0, nil }

// NoListing hides directory listings: a directory opens (so index.html still
// resolves) but reads as empty, and the file server lists nothing.
func NoListing(fsys fs.FS) fs.FS { return noListing{fsys} }

type noListing struct{ fs.FS }

func (n noListing) Open(name string) (fs.File, error) {
	f, err := n.FS.Open(name)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err == nil && st.IsDir() {
		f.Close()
		return &dir{info: info{name: st.Name(), mod: st.ModTime(), dir: true}}, nil
	}
	return f, nil
}
