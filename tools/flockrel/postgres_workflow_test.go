package main

import (
	"os"
	"strings"
	"testing"
)

func TestPostgresWorkflowGuards(t *testing.T) {
	data, err := os.ReadFile("../../.github/workflows/release-postgres.yml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"server:\n    if: inputs.server != ''", "uses: ./.github/workflows/build-service.yml",
		"server_version: ${{ inputs.server != '' && fromJSON(inputs.server)['version'] || '' }}",
		"server_build: ${{ inputs.server != '' && format('{0}', fromJSON(inputs.server)['build']) || '' }}",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	serverGuard := "((inputs.server == '' && needs.server.result == 'skipped') || (inputs.server != '' && needs.server.result == 'success'))"
	postgisGuard := "((inputs.postgis == '' && needs.postgis.result == 'skipped') || (inputs.postgis != '' && needs.postgis.result == 'success'))"
	for _, tc := range []struct {
		job, next string
		need      []string
	}{
		{"extensions", "postgis", []string{"needs: server", "always() && !cancelled()", "inputs.extensions != '[]'", serverGuard, "fromJSON(inputs.extensions)"}},
		{"postgis", "pgrouting", []string{"needs: server", "always() && !cancelled()", "inputs.postgis != ''", serverGuard}},
		{"pgrouting", "", []string{"needs: [server, postgis]", "always() && !cancelled()", "inputs.pgrouting != '[]'", serverGuard, postgisGuard, "fromJSON(inputs.pgrouting)", "postgis_version:", "postgis_build:"}},
	} {
		t.Run(tc.job, func(t *testing.T) {
			_, section, ok := strings.Cut(text, "\n  "+tc.job+":\n")
			if !ok {
				t.Fatal("missing job")
			}
			if tc.next != "" {
				section, _, _ = strings.Cut(section, "\n  "+tc.next+":\n")
			}
			for _, want := range tc.need {
				if !strings.Contains(section, want) {
					t.Errorf("missing %q", want)
				}
			}
			if tc.job == "pgrouting" && strings.Contains(section, "needs: [server, postgis, extensions]") {
				t.Error("routing waits on independent extensions")
			}
		})
	}
	for _, tc := range []struct {
		planned bool
		result  string
		want    bool
	}{
		{true, "success", true}, {true, "failure", false}, {true, "cancelled", false}, {true, "skipped", false},
		{false, "skipped", true}, {false, "success", false}, {false, "failure", false},
	} {
		got := !tc.planned && tc.result == "skipped" || tc.planned && tc.result == "success"
		if got != tc.want {
			t.Errorf("planned=%t result=%s: %t", tc.planned, tc.result, got)
		}
	}
}

func TestReleaseWorkflowReachability(t *testing.T) {
	data, err := os.ReadFile("../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"postgres:\n    needs: plan", "include: ${{ fromJSON(needs.plan.outputs.postgres_chains) }}",
		"uses: ./.github/workflows/release-postgres.yml",
		"needs: [plan, php-macos, php-linux, php-exts-windows, frankenphp-windows, builds, postgres, mirrors]",
		"if: always() && needs.plan.result == 'success'",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	_, chain, _ := strings.Cut(text, "\n  postgres:\n")
	chain, _, _ = strings.Cut(chain, "\n  mirrors:\n")
	if !strings.Contains(chain, "fail-fast: false") || strings.Contains(chain, "max-parallel:") {
		t.Error("PostgreSQL chains must continue independently without a parallel cap")
	}
	data, err = os.ReadFile("../../.github/workflows/build-pg-extension.yml")
	if err != nil {
		t.Fatal(err)
	}
	text = string(data)
	download := strings.Index(text, `pg_version="$("$RUNNER_TEMP/flockrel`)
	build := strings.Index(text, "\n      - name: Build\n")
	if download < 0 || build < 0 || download >= build || !strings.Contains(text, "needs: [build, test]") {
		t.Error("server download must precede build, and publication must depend on build and test")
	}
	if !strings.Contains(text, `archive="$("$flockrel" pg-extension-package "${args[@]}")"`) {
		t.Error("required input download must fail the clean test")
	}
	for _, want := range []string{
		`args+=("$SERVER_VERSION" "$SERVER_BUILD")`,
		`postgres-package "$major" "$PLATFORM" pg "$PG_VERSION" "$PG_BUILD"`,
		`args+=("$POSTGIS_VERSION" "$POSTGIS_BUILD")`,
		"pg_version: ${{ steps.postgres.outputs.version }}",
		"pg_build: ${{ steps.postgres.outputs.build }}",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing exact input wiring %q", want)
		}
	}
}

func TestPublishWorkflowWiring(t *testing.T) {
	for _, tc := range []struct {
		file, needs, condition, command string
	}{
		{"build-service.yml", "needs: [build, test]", "if: inputs.publish", `publish "$PKG" "$VERSION" "$ASSET" sources/*`},
		{"build-pg-extension.yml", "needs: [build, test]", "if: inputs.publish", `publish "$PKG" "$VERSION" "$ASSET"`},
		{"mirror.yml", "needs: [fetch, test]", "if: inputs.publish", `publish "$PKG" "$VERSION" "$ASSET" "$PKG-$VERSION.json"`},
		{"build-php-linux.yml", "needs: [build, portable]", "if: inputs.publish && needs.portable.outputs.ok == 'true'", `publish "$PKG" "$VERSION" "$ASSET"`},
		{"build-php-macos.yml", "needs: [build, portable]", "if: inputs.publish && needs.portable.outputs.ok == 'true'", `publish "$PKG" "$VERSION" "$ASSET"`},
		{"build-php-exts-windows.yml", "needs: [config, package]", "if: inputs.publish && needs.package.outputs.ok == 'true'", `publish php-exts "$MINOR" "$ASSET"`},
		{"build-frankenphp-windows.yml", "needs: [build, test]", "if: inputs.publish && needs.test.outputs.ok == 'true'", `publish frankenphp "$VERSION" "$ASSET"`},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile("../../.github/workflows/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			_, publish, ok := strings.Cut(string(data), "\n  publish:\n")
			if !ok {
				t.Fatal("missing publish job")
			}
			for _, want := range []string{
				tc.needs, tc.condition, "contents: write", "actions/checkout@v7",
				"actions/download-artifact@v8", "actions/setup-go@v7",
				"go-version-file: tools/flockrel/go.mod", `go -C tools/flockrel build -o "$RUNNER_TEMP/flockrel" .`, tc.command,
			} {
				if !strings.Contains(publish, want) {
					t.Errorf("missing %q", want)
				}
			}
		})
	}
}
