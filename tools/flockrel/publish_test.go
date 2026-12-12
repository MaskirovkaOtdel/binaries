package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-github/v93/github"
)

func TestPublishTitle(t *testing.T) {
	for _, tc := range []struct {
		pkg, want string
	}{
		{"rust", "Rust"},
		{"go", "Go"},
		{"laravel-cli", "Laravel CLI"},
		{"unknown-package", "unknown-package"},
	} {
		t.Run(tc.pkg, func(t *testing.T) {
			if got := publishTitle(tc.pkg, tc.pkg); got != tc.want {
				t.Errorf("publishTitle(%q) = %q, want %q", tc.pkg, got, tc.want)
			}
		})
	}
}

func TestPublishReleaseCreationAndIncompleteSource(t *testing.T) {
	for _, incomplete := range []bool{false, true} {
		t.Run(fmt.Sprintf("incomplete=%t", incomplete), func(t *testing.T) {
			root := t.TempDir()
			config := `{"channels":{"patch_hours":1,"beta_after_days":1},"packages":{"redis":{"lines":["1"],"publish_source":true}}}`
			if err := os.WriteFile(filepath.Join(root, "versions.json"), []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			binary := filepath.Join(root, "binary")
			if err := os.WriteFile(binary, []byte("binary"), 0600); err != nil {
				t.Fatal(err)
			}
			uploads, polls, created := 0, 0, false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.Contains(r.URL.Path, "/tags/"):
					if incomplete {
						fmt.Fprint(w, `{"id":1}`)
					} else {
						http.NotFound(w, r)
					}
				case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/releases"):
					var request github.CreateReleaseRequest
					if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
						t.Error(err)
					}
					if request.TagName != "redis-1" || request.Name == nil || *request.Name != "Redis 1" ||
						request.MakeLatest == nil || *request.MakeLatest != "false" || request.Body == nil ||
						*request.Body != "Redis 1 for Flock. Packages are listed in the signed manifest." {
						t.Errorf("release request: %+v", request)
					}
					created = true
					fmt.Fprint(w, `{"id":1}`)
				case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/assets"):
					polls++
					state := "uploaded"
					if incomplete {
						state = "starter"
					}
					fmt.Fprintf(w, `[{"name":"redis-1-source.tar.gz","state":%q}]`, state)
				case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/assets"):
					uploads++
					fmt.Fprint(w, `{}`)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					http.Error(w, "unexpected", 500)
				}
			}))
			defer srv.Close()
			url := srv.URL + "/"
			client, err := github.NewClient(github.WithURLs(&url, &url))
			if err != nil {
				t.Fatal(err)
			}
			p := publisher{client: client, owner: "o", repo: "r", root: root, wait: func(time.Duration) {}}
			err = p.publish(context.Background(), []string{"redis", "1", binary})
			if incomplete {
				if err == nil || !strings.Contains(err.Error(), "redis-1-source.tar.gz") ||
					!strings.Contains(err.Error(), "redis-1") || uploads != 0 || polls != 61 {
					t.Fatalf("error=%v uploads=%d polls=%d", err, uploads, polls)
				}
			} else if err != nil || !created || uploads != 1 {
				t.Fatalf("error=%v created=%t uploads=%d", err, created, uploads)
			}
		})
	}
}

func TestPublishSharedAssets(t *testing.T) {
	for _, tc := range []struct {
		name, initial string
		completion    bool
		uploadError   bool
		listError     bool
		binaryError   bool
		wantError     string
		wantShared    int
		wantBinary    int
	}{
		{name: "uploaded", initial: "uploaded", wantBinary: 1},
		{name: "concurrent completion", initial: "starter", completion: true, wantBinary: 1},
		{name: "incomplete timeout", initial: "starter", wantError: "sidecar", wantBinary: 0},
		{name: "upload race", uploadError: true, completion: true, wantShared: 1, wantBinary: 1},
		{name: "upload timeout", uploadError: true, wantError: "sidecar", wantShared: 1},
		{name: "list error", listError: true, wantError: "500"},
		{name: "binary collision", initial: "uploaded", binaryError: true, wantBinary: 1, wantError: "422"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			versions := []byte(`{"channels":{"patch_hours":1,"beta_after_days":1},"packages":{}}`)
			if err := os.WriteFile(filepath.Join(root, "versions.json"), versions, 0600); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"binary", "sidecar"} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); err != nil {
					t.Fatal(err)
				}
			}
			lists, shared, binary := 0, 0, 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.Contains(r.URL.Path, "/tags/"):
					fmt.Fprint(w, `{"id":1}`)
				case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/assets"):
					lists++
					if tc.listError {
						http.Error(w, "error", 500)
						return
					}
					state := tc.initial
					if tc.completion && lists > 1 {
						state = "uploaded"
					}
					if state == "" {
						fmt.Fprint(w, `[]`)
					} else {
						fmt.Fprintf(w, `[{"name":"sidecar","state":%q}]`, state)
					}
				case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/assets"):
					if r.URL.Query().Get("name") == "sidecar" {
						shared++
						if tc.uploadError {
							http.Error(w, "collision", 422)
							return
						}
					} else {
						binary++
						if tc.binaryError {
							http.Error(w, "collision", 422)
							return
						}
					}
					fmt.Fprint(w, `{}`)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					http.Error(w, "unexpected", 500)
				}
			}))
			defer srv.Close()
			url := srv.URL + "/"
			client, err := github.NewClient(github.WithURLs(&url, &url))
			if err != nil {
				t.Fatal(err)
			}
			p := publisher{client: client, owner: "o", repo: "r", root: root, wait: func(time.Duration) {}}
			err = p.publish(context.Background(), []string{"node", "1", filepath.Join(root, "binary"), filepath.Join(root, "sidecar"), filepath.Join(root, "missing")})
			if (tc.wantError == "" && err != nil) || (tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError))) {
				t.Fatalf("error = %v, want %q", err, tc.wantError)
			}
			if shared != tc.wantShared || binary != tc.wantBinary {
				t.Fatalf("uploads shared=%d binary=%d; want %d, %d", shared, binary, tc.wantShared, tc.wantBinary)
			}
		})
	}
}

func TestSmokeExtensionDamagedArchives(t *testing.T) {
	for _, required := range []bool{false, true} {
		t.Run(fmt.Sprintf("required=%t", required), func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, "pg", "bin"), 0755); err != nil {
				t.Fatal(err)
			}
			for name, content := range map[string]string{
				"pg_config": "#!/bin/sh\necho " + root + "\n",
				"initdb":    "#!/bin/sh\ntouch " + filepath.Join(root, "initdb-called") + "\n",
			} {
				if err := os.WriteFile(filepath.Join(root, "pg", "bin", name), []byte(content), 0755); err != nil {
					t.Fatal(err)
				}
			}
			bad := filepath.Join(root, "bad.tar.gz")
			if err := os.WriteFile(bad, []byte("broken"), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"../../scripts/smoke-pg-extension.sh", "pgvector", filepath.Join(root, "pg"), bad}
			if required {
				good := filepath.Join(root, "good.tar.gz")
				f, err := os.Create(good)
				if err != nil {
					t.Fatal(err)
				}
				gz := gzip.NewWriter(f)
				tw := tar.NewWriter(gz)
				if err := tw.Close(); err != nil {
					t.Fatal(err)
				}
				if err := gz.Close(); err != nil {
					t.Fatal(err)
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
				args[3] = good
				args = append(args, bad)
			}
			out, err := exec.Command("bash", args...).CombinedOutput()
			if err == nil || !strings.Contains(string(out), bad) {
				t.Fatalf("error=%v output=%s", err, out)
			}
			if _, err := os.Stat(filepath.Join(root, "initdb-called")); !os.IsNotExist(err) {
				t.Fatal("initdb ran after extraction failed")
			}
		})
	}
}

func TestPublishSourceAndCreationRace(t *testing.T) {
	for _, pkg := range []string{"redis", "postgis-pg18"} {
		t.Run(pkg, func(t *testing.T) {
			root := t.TempDir()
			config := pkg
			if pkg == "postgis-pg18" {
				config = "postgis"
			}
			data := `{"channels":{"patch_hours":1,"beta_after_days":1},"packages":{"` + config +
				`":{"lines":["1"],"publish_source":true,"postgres":["18"],"env":{"TEST_SOURCE":"present"}}}}`
			if err := os.WriteFile(filepath.Join(root, "versions.json"), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(root, "packages", config)
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			script := `if [ "` + config + `" = postgis ]; then test "$TEST_SOURCE" = present || exit 1; fi
if [ "` + config + `" = postgis ]; then mkdir -p "$2/.git"; printf source > "$2/file"; else printf source > "$2"; fi
`
			if err := os.WriteFile(filepath.Join(dir, "source.sh"), []byte(script), 0600); err != nil {
				t.Fatal(err)
			}
			binary := filepath.Join(root, "binary")
			if err := os.WriteFile(binary, []byte("binary"), 0600); err != nil {
				t.Fatal(err)
			}
			views, uploads := 0, []string{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.Contains(r.URL.Path, "/tags/"):
					views++
					if views == 1 {
						http.NotFound(w, r)
					} else {
						fmt.Fprint(w, `{"id":1}`)
					}
				case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/releases"):
					http.Error(w, "already exists", 422)
				case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/assets"):
					fmt.Fprint(w, `[]`)
				case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/assets"):
					name := r.URL.Query().Get("name")
					uploads = append(uploads, name)
					if pkg == "postgis-pg18" && strings.Contains(name, "-source.") {
						gz, err := gzip.NewReader(r.Body)
						if err != nil {
							t.Error(err)
							return
						}
						tr := tar.NewReader(gz)
						var found bool
						for {
							h, err := tr.Next()
							if err != nil {
								break
							}
							if strings.Contains(h.Name, ".git") {
								t.Error("archive includes .git")
							}
							if h.Name == "src/file" {
								found = true
							}
						}
						if !found {
							t.Error("archive missing src/file")
						}
					}
					fmt.Fprint(w, `{}`)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					http.Error(w, "unexpected", 500)
				}
			}))
			defer srv.Close()
			url := srv.URL + "/"
			client, err := github.NewClient(github.WithURLs(&url, &url))
			if err != nil {
				t.Fatal(err)
			}
			p := publisher{client: client, owner: "o", repo: "r", root: root, wait: func(time.Duration) {}}
			if err := p.publish(context.Background(), []string{pkg, "1", binary}); err != nil {
				t.Fatal(err)
			}
			if views != 2 || len(uploads) != 2 || uploads[0] != pkg+"-1-source.tar.gz" || uploads[1] != "binary" {
				t.Fatalf("views=%d uploads=%v", views, uploads)
			}
		})
	}
}

func TestAssetPagination(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "" {
			w.Header().Set("Link", "<"+srv.URL+r.URL.Path+"?page=2>; rel=\"next\"")
			fmt.Fprint(w, `[{"name":"first","state":"starter"}]`)
		} else {
			fmt.Fprint(w, `[{"name":"second","state":"uploaded"}]`)
		}
	}))
	defer srv.Close()
	url := srv.URL + "/"
	client, err := github.NewClient(github.WithURLs(&url, &url))
	if err != nil {
		t.Fatal(err)
	}
	p := publisher{client: client, owner: "o", repo: "r"}
	states, err := p.assetStates(context.Background(), 1)
	if err != nil || states["first"] != "starter" || states["second"] != "uploaded" {
		t.Fatalf("states=%v error=%v", states, err)
	}
}

func TestPublishCredentialsRequired(t *testing.T) {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_REPO", "GITHUB_REPOSITORY"} {
		t.Setenv(name, "")
	}
	if err := runPublish([]string{"node", "1", "binary"}); err == nil {
		t.Fatal("missing credentials accepted")
	}
	t.Setenv("GITHUB_TOKEN", "fallback")
	t.Setenv("GITHUB_REPOSITORY", "fallback/repo")
	token, owner, repo, err := publishCredentials()
	if err != nil || token != "fallback" || owner != "fallback" || repo != "repo" {
		t.Fatalf("fallback: %q %q %q %v", token, owner, repo, err)
	}
	t.Setenv("GH_TOKEN", "preferred")
	t.Setenv("GH_REPO", "preferred/repo")
	token, owner, repo, err = publishCredentials()
	if err != nil || token != "preferred" || owner != "preferred" || repo != "repo" {
		t.Fatalf("preferred: %q %q %q %v", token, owner, repo, err)
	}
}
