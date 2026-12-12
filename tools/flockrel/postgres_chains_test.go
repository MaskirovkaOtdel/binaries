package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestPartitionPostgres(t *testing.T) {
	v := &versions{Packages: map[string]pkgConfig{"pgrouting": {Requires: []string{"postgis"}}}}
	server := build{Package: "postgres", Version: "18.6", Platform: "windows-x64", Build: 2}
	other := build{Package: "redis", Version: "8.0", Platform: "linux-x64", Build: 1}
	postgis := build{Package: "postgis-pg18", Version: "3.6.4", Platform: "windows-x64", Build: 1}
	route := build{Package: "pgrouting-pg18", Version: "4.0", Platform: "windows-x64", Build: 1}
	vector := build{Package: "pgvector-pg17", Version: "0.8", Platform: "linux-x64", Build: 1}
	builds, chains, err := partitionPostgres(v, []build{server, other}, []build{postgis, route, vector})
	if err != nil {
		t.Fatal(err)
	}
	if len(builds) != 1 || builds[0] != other || len(chains) != 2 {
		t.Fatalf("unexpected partition: %#v %#v", builds, chains)
	}
	if chains[0].Major != "17" || chains[0].Server != "" || chains[0].PostGIS != "" || chains[0].PGRouting != "[]" {
		t.Fatalf("unexpected independent chain: %#v", chains[0])
	}
	var got build
	if err := json.Unmarshal([]byte(chains[1].Server), &got); err != nil || got != server {
		t.Fatalf("server: %#v, %v", got, err)
	}
	if err := json.Unmarshal([]byte(chains[1].PostGIS), &got); err != nil || got != postgis {
		t.Fatalf("postgis: %#v, %v", got, err)
	}
	var routes []build
	if err := json.Unmarshal([]byte(chains[1].PGRouting), &routes); err != nil || len(routes) != 1 || routes[0] != route {
		t.Fatalf("routing: %#v, %v", routes, err)
	}
}

func TestPartitionPostgresFailuresAndLimits(t *testing.T) {
	server := build{Package: "postgres", Version: "18.6", Platform: "linux-x64"}
	postgis := build{Package: "postgis-pg18", Platform: "linux-x64"}
	for _, tc := range []struct {
		name               string
		v                  *versions
		builds, extensions []build
		want               string
	}{
		{"duplicate server", &versions{}, []build{server, server}, nil, "duplicate postgres"},
		{"duplicate postgis", &versions{}, nil, []build{postgis, postgis}, "duplicate postgis"},
		{"unsupported dependency", &versions{Packages: map[string]pkgConfig{"pgvector": {Requires: []string{"postgis"}}}}, nil, nil, "pgvector requires postgis"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := partitionPostgres(tc.v, tc.builds, tc.extensions)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	for _, count := range []int{0, 256, 257} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			var rows []build
			for i := 0; i < count; i++ {
				rows = append(rows, build{Package: "postgres", Version: fmt.Sprintf("%d.1", i), Platform: "linux-x64"})
			}
			_, chains, err := partitionPostgres(&versions{}, rows, nil)
			if count > 256 {
				if err == nil || !strings.Contains(err.Error(), "257") {
					t.Fatalf("expected limit error, got %v", err)
				}
			} else if err != nil || len(chains) != count {
				t.Fatalf("got %d chains, %v", len(chains), err)
			}
		})
	}
}

func TestPartitionPostgresRowsAndInnerLimits(t *testing.T) {
	for _, count := range []int{0, 256, 257} {
		for _, pkg := range []string{"pgvector-pg18", "pgrouting-pg18"} {
			t.Run(fmt.Sprintf("%s/%d", pkg, count), func(t *testing.T) {
				rows := make([]build, count)
				for i := range rows {
					rows[i] = build{Package: pkg, Version: fmt.Sprintf("1.%d", i), Platform: "linux-x64"}
				}
				_, chains, err := partitionPostgres(&versions{}, nil, rows)
				if count > 256 {
					if err == nil || !strings.Contains(err.Error(), "257") {
						t.Fatalf("expected 257 row error, got %v", err)
					}
					return
				}
				if err != nil || len(chains) != min(count, 1) {
					t.Fatalf("chains=%v error=%v", chains, err)
				}
				if count == 0 {
					return
				}
				raw := chains[0].Extensions
				if strings.HasPrefix(pkg, "pgrouting") {
					raw = chains[0].PGRouting
				}
				var got []build
				if err := json.Unmarshal([]byte(raw), &got); err != nil || len(got) != len(rows) {
					t.Fatalf("rows=%d error=%v", len(got), err)
				}
				for i := range rows {
					if rows[i] != got[i] {
						t.Fatalf("row %d: got %+v want %+v", i, got[i], rows[i])
					}
				}
			})
		}
	}
}
