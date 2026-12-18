package main

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/google/go-github/v93/github"
)

// packageSelector handles the two published PostgreSQL input selectors.
type packageSelector struct {
	client      *github.Client
	owner, repo string
}

func runPostgresPackage(args []string, server bool) error {
	if len(args) != 3 && len(args) != 5 {
		return fmt.Errorf("usage: flockrel postgres-package|pg-extension-package <major|package> <platform> <dir> [<version> <build>]")
	}
	token, owner, repo, err := publishCredentials()
	if err != nil {
		return err
	}
	client, err := github.NewClient(github.WithHTTPClient(httpClient), github.WithAuthToken(token))
	if err != nil {
		return err
	}
	s := packageSelector{client: client, owner: owner, repo: repo}
	pkg, major, platform, dir := args[0], "", args[1], args[2]
	if platformExt[platform] == "" {
		return fmt.Errorf("unknown platform %q", platform)
	}
	buildNumber := 0
	version := ""
	if server {
		major, pkg = pkg, "postgres"
		v, err := loadVersions("versions.json")
		if err != nil {
			return err
		}
		buildNumber = v.Packages["postgres"].Platforms[platform].Build
		if buildNumber < 1 {
			return fmt.Errorf("no PostgreSQL build configured for %s", platform)
		}
	}
	if len(args) == 5 {
		version = args[3]
		buildNumber, err = strconv.Atoi(args[4])
		if err != nil || buildNumber < 1 || version == "" {
			return fmt.Errorf("invalid exact version/build %q/%q", args[3], args[4])
		}
		if server && !regexp.MustCompile(`^`+regexp.QuoteMeta(major)+`\.[0-9]+$`).MatchString(version) {
			return fmt.Errorf("PostgreSQL version %q does not match major %q", version, major)
		}
	}
	asset, selectedVersion, err := s.selectAsset(context.Background(), pkg, major, platform, version, buildNumber)
	if err != nil {
		return err
	}
	if server {
		tmp, err := os.MkdirTemp("", "flockrel-postgres-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		path := filepath.Join(tmp, asset.GetName())
		if err := s.download(context.Background(), asset, path); err != nil {
			return err
		}
		if err := extractPostgres(path, dir, platformExt[platform]); err != nil {
			return err
		}
		fmt.Println(selectedVersion)
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, asset.GetName())
	if err := s.download(context.Background(), asset, path); err != nil {
		return err
	}
	fmt.Println(filepath.ToSlash(path))
	return nil
}

func extractPostgres(path, dir, ext string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if ext == "zip" {
		// In Go: a Windows runner has no unzip on the PATH a program gets.
		if err := extractZip(path, dir); err != nil {
			return fmt.Errorf("extract %s: %w", filepath.Base(path), err)
		}
		return nil
	}
	cmd := exec.Command("tar", "-C", dir, "-xzf", path)
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("extract %s: %w", filepath.Base(path), err)
	}
	return nil
}

// Ceilings for extractZip, the same values the main Flock repo's archive package enforces
// on the consumer side of these packages: an archive whose entry count or uncompressed
// total passes them is refused instead of filling the runner's disk.
const (
	maxZipEntries = 100_000
	maxZipBytes   = 4 << 30
)

func extractZip(path, dir string) error {
	return extractZipLimited(path, dir, maxZipEntries, maxZipBytes)
}

func extractZipLimited(path, dir string, maxEntries int, maxBytes int64) error {
	r, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer r.Close()
	if len(r.File) > maxEntries {
		return fmt.Errorf("%d entries, over the %d-entry limit", len(r.File), maxEntries)
	}
	var total int64
	for _, f := range r.File {
		if !filepath.IsLocal(f.Name) {
			return fmt.Errorf("unsafe path %q", f.Name)
		}
		target := filepath.Join(dir, f.Name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if !f.Mode().IsRegular() {
			return fmt.Errorf("unsupported entry %q", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		n, err := extractZipFile(f, target, maxBytes-total)
		total += n
		if err != nil {
			return err
		}
	}
	return nil
}

// extractZipFile copies one entry, reading at most remaining+1 bytes so an entry that
// pushes the archive's uncompressed total past the limit is refused, while an entry
// landing exactly on the limit still passes.
func extractZipFile(f *zip.File, target string, remaining int64) (int64, error) {
	src, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode().Perm()|0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(dst, io.LimitReader(src, remaining+1))
	if err != nil {
		dst.Close()
		return n, err
	}
	if err := dst.Close(); err != nil {
		return n, err
	}
	if n > remaining {
		return n, fmt.Errorf("entry %q pushes the archive past the uncompressed size limit", f.Name)
	}
	return n, nil
}

func (s packageSelector) selectAsset(ctx context.Context, pkg, major, platform, version string, buildNumber int) (*github.ReleaseAsset, string, error) {
	selector := fmt.Sprintf("%s version=%s build=%d platform=%s", pkg, version, buildNumber, platform)
	var releases []*github.RepositoryRelease
	if version != "" {
		r, _, err := s.client.Repositories.GetReleaseByTag(ctx, s.owner, s.repo, pkg+"-"+version)
		if err != nil {
			return nil, "", fmt.Errorf("select %s: %w", selector, err)
		}
		releases = append(releases, r)
	} else {
		opts := &github.ListOptions{PerPage: 100}
		for len(releases) < 300 {
			batch, resp, err := s.client.Repositories.ListReleases(ctx, s.owner, s.repo, opts)
			if err != nil {
				return nil, "", fmt.Errorf("select %s: %w", selector, err)
			}
			releases = append(releases, batch...)
			if resp.NextPage == 0 {
				break
			}
			opts.Page = resp.NextPage
		}
		if len(releases) > 300 {
			releases = releases[:300]
		}
	}
	releases = slices.DeleteFunc(releases, func(r *github.RepositoryRelease) bool {
		ver, ok := strings.CutPrefix(r.GetTagName(), pkg+"-")
		if r.GetDraft() || !ok || ver == "" || ver[0] < '0' || ver[0] > '9' {
			return true
		}
		return major != "" && !regexp.MustCompile(`^`+regexp.QuoteMeta(major)+`\.[0-9]+$`).MatchString(ver)
	})
	sort.SliceStable(releases, func(i, j int) bool {
		return cmpVersion(strings.TrimPrefix(releases[i].GetTagName(), pkg+"-"), strings.TrimPrefix(releases[j].GetTagName(), pkg+"-")) > 0
	})
	for _, r := range releases {
		ver := strings.TrimPrefix(r.GetTagName(), pkg+"-")
		opts := &github.ListOptions{PerPage: 100}
		var best *github.ReleaseAsset
		bestBuild := 0
		for {
			assets, resp, err := s.client.Repositories.ListReleaseAssets(ctx, s.owner, s.repo, r.GetID(), opts)
			if err != nil {
				return nil, "", fmt.Errorf("select %s: %w", selector, err)
			}
			for _, a := range assets {
				n, pl, ok := parseAsset(r.GetTagName(), a.GetName())
				if !ok || a.GetState() != "uploaded" || pl != platform || !strings.HasSuffix(a.GetName(), "."+platformExt[platform]) ||
					buildNumber > 0 && n != buildNumber {
					continue
				}
				if n > bestBuild {
					best, bestBuild = a, n
				}
			}
			if resp.NextPage == 0 {
				break
			}
			opts.Page = resp.NextPage
		}
		if best != nil {
			return best, ver, nil
		}
	}
	return nil, "", fmt.Errorf("no uploaded asset for %s major=%s", selector, major)
}

func (s packageSelector) download(ctx context.Context, asset *github.ReleaseAsset, path string) error {
	body, _, err := s.client.Repositories.DownloadReleaseAsset(ctx, s.owner, s.repo, asset.GetID(), httpClient)
	if err != nil {
		return fmt.Errorf("download %s: %w", asset.GetName(), err)
	}
	defer body.Close()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, body)
	closeErr := f.Close()
	if copyErr != nil {
		return fmt.Errorf("download %s: %w", asset.GetName(), copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("download %s: %w", asset.GetName(), closeErr)
	}
	return nil
}
