package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-github/v93/github"
)

func TestPackageSelectors(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Errorf("missing authentication: %s", r.URL)
		}
		switch {
		case r.URL.Path == "/repos/o/r/releases":
			if r.URL.Query().Get("page") == "" {
				w.Header().Set("Link", fmt.Sprintf(`<%s/repos/o/r/releases?page=2>; rel="next"`, server.URL))
				fmt.Fprint(w, `[{"id":1,"tag_name":"postgres-18.5"},{"id":5,"tag_name":"postgis-pg18-3.6.3"}]`)
			} else {
				fmt.Fprint(w, `[{"id":2,"tag_name":"postgres-18.6"},{"id":4,"tag_name":"postgis-pg18-3.6.4"}]`)
			}
		case strings.HasSuffix(r.URL.Path, "/tags/postgres-18.6"):
			fmt.Fprint(w, `{"id":2,"tag_name":"postgres-18.6"}`)
		case strings.HasSuffix(r.URL.Path, "/tags/postgres-18.7"):
			fmt.Fprint(w, `{"id":3,"tag_name":"postgres-18.7"}`)
		case strings.HasSuffix(r.URL.Path, "/tags/postgis-pg18-3.6.4"):
			fmt.Fprint(w, `{"id":4,"tag_name":"postgis-pg18-3.6.4"}`)
		case strings.HasSuffix(r.URL.Path, "/tags/postgis-pg18-3.6.3"):
			fmt.Fprint(w, `{"id":5,"tag_name":"postgis-pg18-3.6.3"}`)
		case strings.HasSuffix(r.URL.Path, "/releases/1/assets"):
			fmt.Fprint(w, `[{"id":10,"name":"postgres-18.5-build2-linux-x64.tar.gz","state":"uploaded"}]`)
		case strings.HasSuffix(r.URL.Path, "/releases/2/assets"):
			if r.URL.Query().Get("page") == "" {
				w.Header().Set("Link", fmt.Sprintf(`<%s/repos/o/r/releases/2/assets?page=2>; rel="next"`, server.URL))
				fmt.Fprint(w, `[{"id":11,"name":"postgres-18.6-build2-linux-x64.tar.gz","state":"starter"}]`)
			} else {
				fmt.Fprint(w, `[{"id":12,"name":"postgres-18.6-build2-linux-x64.tar.gz","state":"uploaded"}]`)
			}
		case strings.HasSuffix(r.URL.Path, "/releases/3/assets"):
			fmt.Fprint(w, `[]`)
		case strings.HasSuffix(r.URL.Path, "/releases/4/assets"):
			fmt.Fprint(w, `[{"id":14,"name":"postgis-pg18-3.6.4-build1-windows-x64.zip","state":"uploaded"},{"id":15,"name":"postgis-pg18-3.6.4-build2-windows-x64.zip","state":"uploaded"}]`)
		case strings.HasSuffix(r.URL.Path, "/releases/5/assets"):
			fmt.Fprint(w, `[{"id":16,"name":"postgis-pg18-3.6.3-build1-windows-x64.zip","state":"uploaded"}]`)
		case strings.HasSuffix(r.URL.Path, "/releases/assets/12"):
			fmt.Fprint(w, "archive")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	url := server.URL + "/"
	client, err := github.NewClient(github.WithURLs(&url, &url), github.WithAuthToken("token"))
	if err != nil {
		t.Fatal(err)
	}
	s := packageSelector{client: client, owner: "o", repo: "r"}
	for _, version := range []string{"", "18.6"} {
		a, got, err := s.selectAsset(context.Background(), "postgres", "18", "linux-x64", version, 2)
		if err != nil || got != "18.6" || a.GetID() != 12 {
			t.Fatalf("version %q: asset=%v version=%s error=%v", version, a, got, err)
		}
		path := filepath.Join(t.TempDir(), "archive")
		if err := s.download(context.Background(), a, path); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "archive" {
			t.Fatalf("download: %q %v", data, err)
		}
	}
	_, _, err = s.selectAsset(context.Background(), "postgres", "18", "linux-x64", "18.7", 2)
	if err == nil || !strings.Contains(err.Error(), "18.7") {
		t.Fatalf("missing exact asset: %v", err)
	}
	a, _, err := s.selectAsset(context.Background(), "postgis-pg18", "", "windows-x64", "3.6.4", 1)
	if err != nil || a.GetID() != 14 {
		t.Fatalf("exact extension build: %v %v", a, err)
	}
	a, got, err := s.selectAsset(context.Background(), "postgis-pg18", "", "windows-x64", "", 0)
	if err != nil || got != "3.6.4" || a.GetID() != 15 {
		t.Fatalf("newest extension: %v %s %v", a, got, err)
	}
	a, _, err = s.selectAsset(context.Background(), "postgis-pg18", "", "windows-x64", "3.6.3", 1)
	if err != nil || a.GetID() != 16 {
		t.Fatalf("exact extension version: %v %v", a, err)
	}
	_, _, err = s.selectAsset(context.Background(), "postgis-pg18", "", "windows-x64", "3.6.4", 3)
	if err == nil {
		t.Fatal("missing exact extension accepted older builds")
	}
	_, _, err = s.selectAsset(context.Background(), "postgis-pg18", "", "linux-arm64", "", 0)
	if err == nil || !strings.Contains(err.Error(), "linux-arm64") {
		t.Fatalf("missing published extension: %v", err)
	}
	err = s.download(context.Background(), &github.ReleaseAsset{ID: github.Ptr(int64(999)), Name: github.Ptr("missing")}, filepath.Join(t.TempDir(), "out"))
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("failed download: %v", err)
	}
}

func TestPackageCredentialsRequired(t *testing.T) {
	for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_REPO", "GITHUB_REPOSITORY"} {
		t.Setenv(key, "")
	}
	if err := runPostgresPackage([]string{"18", "linux-x64", filepath.Join(t.TempDir(), "pg")}, true); err == nil {
		t.Fatal("missing credentials accepted")
	}
	t.Setenv("GITHUB_TOKEN", "fallback")
	t.Setenv("GITHUB_REPOSITORY", "fallback/repo")
	token, owner, repo, err := publishCredentials()
	if err != nil || token != "fallback" || owner != "fallback" || repo != "repo" {
		t.Fatalf("fallback credentials: %q %q %q %v", token, owner, repo, err)
	}
	t.Setenv("GH_TOKEN", "preferred")
	t.Setenv("GH_REPO", "preferred/repo")
	token, owner, _, err = publishCredentials()
	if err != nil || token != "preferred" || owner != "preferred" {
		t.Fatalf("preferred credentials: %q %q %v", token, owner, err)
	}
}

func TestExtractPostgresArchives(t *testing.T) {
	for _, ext := range []string{"zip", "tar.gz"} {
		t.Run(ext, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "package."+ext)
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if ext == "zip" {
				z := zip.NewWriter(f)
				h := &zip.FileHeader{Name: "bin/postgres", Method: zip.Deflate}
				h.SetMode(0o755)
				w, err := z.CreateHeader(h)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = w.Write([]byte("postgres"))
				if err := z.Close(); err != nil {
					t.Fatal(err)
				}
			} else {
				g := gzip.NewWriter(f)
				tw := tar.NewWriter(g)
				if err := tw.WriteHeader(&tar.Header{Name: "bin/postgres", Mode: 0o755, Size: 8}); err != nil {
					t.Fatal(err)
				}
				_, _ = tw.Write([]byte("postgres"))
				if err := tw.WriteHeader(&tar.Header{Name: "bin/alias", Typeflag: tar.TypeSymlink, Linkname: "postgres", Mode: 0o777}); err != nil {
					t.Fatal(err)
				}
				if err := tw.Close(); err != nil {
					t.Fatal(err)
				}
				if err := g.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "out")
			if err := extractPostgres(path, dir, ext); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(filepath.Join(dir, "bin/postgres"))
			if err != nil || info.Mode().Perm()&0o111 == 0 {
				t.Fatalf("executable: %v %v", info, err)
			}
			if ext == "tar.gz" {
				target, err := os.Readlink(filepath.Join(dir, "bin/alias"))
				if err != nil || target != "postgres" {
					t.Fatalf("link: %q %v", target, err)
				}
			}
		})
	}
}

func TestExtractZipLimits(t *testing.T) {
	writeZip := func(t *testing.T, files map[string]string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "package.zip")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		for name, body := range files {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		return path
	}

	t.Run("entry limit", func(t *testing.T) {
		path := writeZip(t, map[string]string{"a": "1", "b": "2", "c": "3"})
		if err := extractZipLimited(path, t.TempDir(), 2, 1<<20); err == nil {
			t.Fatal("expected an error over the entry limit")
		}
	})
	t.Run("byte limit counts across files", func(t *testing.T) {
		path := writeZip(t, map[string]string{"a": strings.Repeat("x", 30), "b": strings.Repeat("y", 30)})
		if err := extractZipLimited(path, t.TempDir(), 10, 50); err == nil {
			t.Fatal("expected an error over the byte limit")
		}
	})
	t.Run("exactly at the limit passes", func(t *testing.T) {
		path := writeZip(t, map[string]string{"a": strings.Repeat("x", 25), "b": strings.Repeat("y", 25)})
		dir := t.TempDir()
		if err := extractZipLimited(path, dir, 2, 50); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "b"))
		if err != nil || string(got) != strings.Repeat("y", 25) {
			t.Fatalf("content: %q %v", got, err)
		}
	})
}
