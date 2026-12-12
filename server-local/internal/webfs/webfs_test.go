package webfs

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func writeZip(t *testing.T, entries map[string]struct {
	data   string
	method uint16
}) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "app.apk")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, e := range entries {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: e.method})
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, e.data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

type entry = struct {
	data   string
	method uint16
}

func TestZipServesStoredAndDeflated(t *testing.T) {
	big := strings.Repeat("0123456789", 1000)
	p := writeZip(t, map[string]entry{
		"classes.dex":                    {"dex", zip.Deflate},
		"assets/client/index.html":       {"<html>", zip.Deflate},
		"assets/client/p3553/stuff.rho":  {big, zip.Store},
		"assets/client/assets/app.js":    {"js", zip.Deflate},
		"assets/client/../escape.txt":    {"x", zip.Store},
		"assets/clientX/not-in-root.txt": {"x", zip.Store},
	})
	z, err := OpenZip(p, "assets/client/")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if z.Len() != 3 {
		t.Fatalf("Len %d, want 3", z.Len())
	}
	if err := fstest.TestFS(z, "index.html", "p3553/stuff.rho", "assets/app.js"); err != nil {
		t.Fatal(err)
	}
	for _, missing := range []string{"classes.dex", "../escape.txt", "not-in-root.txt", "nope"} {
		if _, err := z.Open(missing); err == nil {
			t.Fatalf("%s should not open", missing)
		}
	}

	srv := httptest.NewServer(http.FileServerFS(NoListing(z)))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/p3553/stuff.rho", nil)
	req.Header.Set("Range", "bytes=10-19")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || string(got) != "0123456789" {
		t.Fatalf("range: %d %q", res.StatusCode, got)
	}
	res, err = http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	got, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(got) != "<html>" {
		t.Fatalf("index: %d %q", res.StatusCode, got)
	}
	res, _ = http.Get(srv.URL + "/p3553/")
	got, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if bytes.Contains(got, []byte("stuff.rho")) {
		t.Fatal("directory listing leaked entries")
	}
}

func TestLayeredPrefersFirstSource(t *testing.T) {
	top := fstest.MapFS{"index.html": {Data: []byte("companion")}}
	bottom := fstest.MapFS{"index.html": {Data: []byte("apk")}, "only-apk.js": {Data: []byte("a")}}
	l := Layered(top, bottom)
	b, err := fs.ReadFile(l, "index.html")
	if err != nil || string(b) != "companion" {
		t.Fatalf("%q %v", b, err)
	}
	if b, err := fs.ReadFile(l, "only-apk.js"); err != nil || string(b) != "a" {
		t.Fatalf("fallthrough %q %v", b, err)
	}
	if _, err := l.Open("missing"); !errorsIsNotExist(err) {
		t.Fatalf("missing: %v", err)
	}
}

func errorsIsNotExist(err error) bool { return err != nil && os.IsNotExist(err) }

func TestRejectsArchiveWithoutPrefix(t *testing.T) {
	p := writeZip(t, map[string]entry{"classes.dex": {"dex", zip.Deflate}})
	if _, err := OpenZip(p, "assets/client/"); err == nil {
		t.Fatal("expected an error for an APK without the client")
	}
}
